#!/usr/bin/env python3
"""Deploy the fixed Exchange peer collectors through GitLab CI and pinned SSH."""
import argparse
import base64
import datetime
import hashlib
import io
import ipaddress
import json
import os
from pathlib import Path, PurePosixPath
import re
import shlex
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request

HOSTS = tuple(f"ex{i}.monmailpro.lu" for i in range(1, 6))
FILES = ("Test-ExchangePeers.ps1", "Vigil-CollectorCommon.ps1",
         "Push-VigilMetrics.ps1", "Install-ExchangePeerTask.ps1")
MAX_ARCHIVE = 32 * 1024 * 1024
MAX_FILE = 1024 * 1024
PROJECT = 30


class DeployError(Exception):
    """Only static, safe messages from this exception reach CI logs."""


def validate_ref(ref):
    if not re.fullmatch(r"[0-9a-fA-F]{40}", ref or ""):
        raise DeployError("EXCHANGE_SCRIPTS_REF must be a full 40-digit commit SHA")
    return ref.lower()


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise DeployError("GitLab API redirect refused")


class GitLab:
    def __init__(self, base, token):
        parsed = urllib.parse.urlsplit(base)
        if (parsed.scheme != "https" or not parsed.hostname or parsed.username
                or parsed.password or parsed.query or parsed.fragment
                or parsed.path.rstrip("/") != "/api/v4"):
            raise DeployError("CI_API_V4_URL must be an HTTPS GitLab API URL")
        if not token or any(c in token for c in "\r\n"):
            raise DeployError("CI_JOB_TOKEN is required")
        self.base = base.rstrip("/") + f"/projects/{PROJECT}"
        self.token = token
        self.opener = urllib.request.build_opener(NoRedirect())

    def get(self, endpoint, limit=MAX_ARCHIVE):
        req = urllib.request.Request(self.base + endpoint, headers={"JOB-TOKEN": self.token})
        try:
            with self.opener.open(req, timeout=20) as response:
                data = response.read(limit + 1)
        except (urllib.error.URLError, OSError, ValueError):
            raise DeployError("GitLab source request failed; verify job-token permissions") from None
        if len(data) > limit:
            raise DeployError("GitLab source response exceeded size limit")
        return data

    def commit(self, ref):
        try:
            value = json.loads(self.get("/repository/commits/" + ref, 1024 * 1024))
            commit_id = validate_ref(value["id"])
            parents = [validate_ref(p) for p in value["parent_ids"]]
            if ref != "main" and commit_id != ref:
                raise DeployError("GitLab returned a different source commit")
            return commit_id, parents
        except (KeyError, TypeError, ValueError):
            raise DeployError("Invalid GitLab commit response") from None

    def require_main_ancestor(self, ref):
        # Walk the actual graph: works without compare semantics or newer refs API.
        # No merge request state or branch name supplied by a caller is trusted.
        head, parents = self.commit("main")
        pending = [(head, parents)]
        seen = set()
        while pending:
            current, known_parents = pending.pop()
            if current == ref:
                return head
            if current in seen:
                continue
            seen.add(current)
            if len(seen) > 500:
                raise DeployError("Main ancestry proof exceeded 500 commits; use a recent merged SHA")
            if len(seen) % 20 == 0:
                print(f"Source ancestry: checked {len(seen)} commits", flush=True)
            if known_parents is None:
                _, known_parents = self.commit(current)
            pending.extend((parent, None) for parent in known_parents if parent not in seen)
        raise DeployError("Requested scripts SHA is not reachable from project 30 main")

    def files(self, ref, names=FILES):
        archive = self.get("/repository/archive.tar.gz?" + urllib.parse.urlencode({"sha": ref}))
        return extract_files(archive, names)


def extract_files(archive, names=FILES):
    """Read four regular root files in memory; never extract arbitrary archive paths."""
    selected = {}
    try:
        with tarfile.open(fileobj=io.BytesIO(archive), mode="r:gz") as tar:
            for member in tar:
                path = PurePosixPath(member.name)
                if path.is_absolute() or ".." in path.parts or "\\" in member.name:
                    raise DeployError("Unsafe source archive path")
                if len(path.parts) != 2 or path.parts[1] not in names:
                    continue
                name = path.parts[1]
                if name in selected or not member.isfile() or not 0 < member.size <= MAX_FILE:
                    raise DeployError("Invalid or duplicate allowlisted script in source archive")
                stream = tar.extractfile(member)
                content = stream.read(MAX_FILE + 1)
                if len(content) != member.size:
                    raise DeployError("Incomplete source script")
                selected[name] = content
    except (tarfile.TarError, OSError, EOFError):
        raise DeployError("Invalid source archive") from None
    if set(selected) != set(names):
        raise DeployError("Source archive does not contain all four root collector scripts")
    return selected


# The command line carries only this small bootstrap; all code/data travel in one
# JSON stdin line. ReadLine avoids the SSH/Windows EOF deadlock from ReadToEnd.
BOOTSTRAP = r"""$ErrorActionPreference='Stop';try{$p=[Console]::In.ReadLine()|ConvertFrom-Json;& ([ScriptBlock]::Create([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($p.code)))) $p.data}catch{[Console]::Error.WriteLine('Exchange remote operation failed');exit 1}"""

PREFLIGHT = r"""param($d)
$ErrorActionPreference='Stop'
if($PSVersionTable.PSVersion -lt [version]'5.1'){throw 'PowerShell version'}
$id=[Security.Principal.WindowsIdentity]::GetCurrent()
if(-not ([Security.Principal.WindowsPrincipal]$id).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)){throw 'Administrator required'}
foreach($name in @('New-ScheduledTask','Register-ScheduledTask','Get-ScheduledTask','Stop-ScheduledTask','Unregister-ScheduledTask','Get-ScheduledTaskInfo')){if(-not(Get-Command $name -ErrorAction SilentlyContinue)){throw 'ScheduledTasks unavailable'}}
$config='C:\Scripts-GL\vigil-config.ps1'
if(-not(Test-Path -LiteralPath $config -PathType Leaf)){throw 'Local config missing'}
if((Get-Item -LiteralPath $config).Length -eq 0){throw 'Local config empty'}
if(-not(Test-Path -LiteralPath "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe" -PathType Leaf)){throw 'PowerShell executable missing'}
if($env:COMPUTERNAME.ToLowerInvariant() -ne $d.host.Split('.')[0]){throw 'Unexpected computer identity'}
@{Status='ready';Hostname=$d.host}|ConvertTo-Json -Compress
"""

APPLY = r"""param($d)
$ErrorActionPreference='Stop'
$dir='C:\ProgramData\Vigil\collectors\'+$d.sha
$allowed=@('Test-ExchangePeers.ps1','Vigil-CollectorCommon.ps1','Push-VigilMetrics.ps1','Install-ExchangePeerTask.ps1')
if($d.sha -notmatch '^[a-f0-9]{40}$'){throw 'Invalid release'}
if(@($d.files).Count -ne 4){throw 'Invalid manifest'}
foreach($parent in @('C:\ProgramData\Vigil','C:\ProgramData\Vigil\collectors')){
 if(Test-Path -LiteralPath $parent){
  $entry=Get-Item -LiteralPath $parent -Force
  if(-not $entry.PSIsContainer -or ($entry.Attributes -band [IO.FileAttributes]::ReparsePoint)){throw 'Collector ancestor is not a directory or is a link'}
 }else{New-Item -ItemType Directory -Path $parent|Out-Null}
}
if(Test-Path -LiteralPath $dir){
 if(-not (Get-Item -LiteralPath $dir).PSIsContainer -or ((Get-Item -LiteralPath $dir).Attributes -band [IO.FileAttributes]::ReparsePoint)){throw 'Release directory is a link'}
 foreach($item in Get-ChildItem -LiteralPath $dir -Force){if($item.Name -notin $allowed -or $item.PSIsContainer){throw 'Unexpected release content'}}
}else{New-Item -ItemType Directory -Path $dir -Force|Out-Null}
function Protect-CollectorPath([string]$Path,[bool]$IsDirectory){
 $acl=if($IsDirectory){[Security.AccessControl.DirectorySecurity]::new()}else{[Security.AccessControl.FileSecurity]::new()}
 $acl.SetAccessRuleProtection($true,$false)
 $admins=[Security.Principal.SecurityIdentifier]::new('S-1-5-32-544')
 $acl.SetOwner($admins)
 foreach($sid in @('S-1-5-18','S-1-5-32-544')){
  $identity=[Security.Principal.SecurityIdentifier]::new($sid)
  $inheritance=if($IsDirectory){[Security.AccessControl.InheritanceFlags]'ContainerInherit,ObjectInherit'}else{[Security.AccessControl.InheritanceFlags]::None}
  $rule=[Security.AccessControl.FileSystemAccessRule]::new($identity,[Security.AccessControl.FileSystemRights]::FullControl,$inheritance,[Security.AccessControl.PropagationFlags]::None,[Security.AccessControl.AccessControlType]::Allow)
  $acl.AddAccessRule($rule)
 }
 Set-Acl -LiteralPath $Path -AclObject $acl
}
Protect-CollectorPath 'C:\ProgramData\Vigil' $true
Protect-CollectorPath 'C:\ProgramData\Vigil\collectors' $true
Protect-CollectorPath $dir $true
$seen=@{}
foreach($f in $d.files){
 if($f.name -notin $allowed -or $seen.ContainsKey($f.name)){throw 'Invalid script name'}
 $seen[$f.name]=$true
 $bytes=[Convert]::FromBase64String($f.content)
 $hash=[Security.Cryptography.SHA256]::Create()
 try{$actual=([BitConverter]::ToString($hash.ComputeHash($bytes))).Replace('-','').ToLowerInvariant()}finally{$hash.Dispose()}
 if($actual -ne $f.sha256){throw 'Script integrity failure'}
 $path=Join-Path $dir $f.name
 if(Test-Path -LiteralPath $path){
  if((Get-Item -LiteralPath $path).Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'Script is a link'}
  if((Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant() -ne $f.sha256){throw 'Immutable release differs'}
 }else{
  $stream=[IO.File]::Open($path,[IO.FileMode]::CreateNew,[IO.FileAccess]::Write)
  try{$stream.Write($bytes,0,$bytes.Length)}finally{$stream.Dispose()}
 }
 Protect-CollectorPath $path $false
}
$started=(Get-Date).ToUniversalTime().ToString('o')
$result=& (Join-Path $dir 'Install-ExchangePeerTask.ps1') -PeerHosts ([string[]]$d.peers) -ScriptsDir $dir -VigilHost $d.host | ConvertFrom-Json
$result | Add-Member -NotePropertyName DeploymentStartedAt -NotePropertyValue $started
$result | ConvertTo-Json -Compress
"""

VERIFY = r"""param($d)
$ErrorActionPreference='Stop'
$dir='C:\ProgramData\Vigil\collectors\'+$d.sha
$result=& (Join-Path $dir 'Install-ExchangePeerTask.ps1') -Verify | ConvertFrom-Json
$task=Get-ScheduledTask -TaskName 'Vigil-ExchangePeers' -TaskPath '\' -ErrorAction Stop
if($task.Principal.UserId -notin @('SYSTEM','NT AUTHORITY\SYSTEM','S-1-5-18')){throw 'Task is not SYSTEM'}
if(@($task.Triggers).Count -ne 1 -or $task.Triggers[0].Repetition.Interval -ne 'PT1M'){throw 'Task interval differs'}
if(@($task.Actions).Count -ne 1 -or $task.Actions[0].WorkingDirectory -ne $dir -or $task.Actions[0].Arguments -notlike ('*'+$dir+'\Test-ExchangePeers.ps1*')){throw 'Task action differs'}
$info=Get-ScheduledTaskInfo -TaskName 'Vigil-ExchangePeers' -TaskPath '\'
$result.LastRunTime=$info.LastRunTime.ToUniversalTime().ToString('o')
$result | ConvertTo-Json -Compress
"""


def payload(code, data):
    value = {"code": base64.b64encode(code.encode()).decode(), "data": data}
    return (json.dumps(value, ensure_ascii=True, separators=(",", ":")) + "\n").encode()


def manifest(files):
    if set(files) != set(FILES):
        raise DeployError("Collector manifest must contain exactly the four allowlisted scripts")
    return [{"name": name, "sha256": hashlib.sha256(files[name]).hexdigest(),
             "content": base64.b64encode(files[name]).decode()} for name in FILES]


def private_ipv4(value):
    if not isinstance(value, str):
        raise DeployError("Exchange SSH route requires private IPv4 addresses")
    try:
        address = ipaddress.IPv4Address(value)
    except (ipaddress.AddressValueError, TypeError):
        raise DeployError("Exchange SSH route requires private IPv4 addresses") from None
    if not any(address in ipaddress.IPv4Network(network) for network in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")):
        raise DeployError("Exchange SSH route requires private IPv4 addresses")
    return str(address)


def ssh_route(env):
    enabled = env.get("EXCHANGE_SSH_VIA_VIGIL", "")
    if enabled in ("", "false"):
        return None
    if enabled != "true":
        raise DeployError("EXCHANGE_SSH_VIA_VIGIL must be true or false")
    jump_host = private_ipv4(env.get("DEPLOY_HOST", ""))
    jump_user = env.get("DEPLOY_USER", "")
    if not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.\\-]*", jump_user):
        raise DeployError("Invalid Exchange SSH jump user")

    def unique_object(pairs):
        result = {}
        for key, value in pairs:
            if key in result:
                raise DeployError("Duplicate Exchange SSH target mapping")
            result[key] = value
        return result

    try:
        targets = json.loads(env.get("EXCHANGE_SSH_TARGETS", ""), object_pairs_hook=unique_object)
    except (TypeError, ValueError):
        raise DeployError("EXCHANGE_SSH_TARGETS must be a JSON map of the five Exchange hosts") from None
    if not isinstance(targets, dict) or set(targets) != set(HOSTS):
        raise DeployError("EXCHANGE_SSH_TARGETS must map exactly the five Exchange hosts")
    return {"jump_host": jump_host, "jump_user": jump_user,
            "targets": {host: private_ipv4(targets[host]) for host in HOSTS}}


def ssh_base(key, known_hosts):
    return ["ssh", "-4", "-a", "-F", "/dev/null", "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10",
            "-o", "ConnectionAttempts=1", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=2",
            "-o", "IdentitiesOnly=yes", "-o", "StrictHostKeyChecking=yes",
            "-o", "UserKnownHostsFile=" + str(known_hosts), "-o", "GlobalKnownHostsFile=/dev/null",
            "-i", str(key)]


def ssh_command(host, user, key, known_hosts, route=None):
    if host not in HOSTS or not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.\\-]*", user or ""):
        raise DeployError("Invalid Exchange SSH host or user")
    encoded = base64.b64encode(BOOTSTRAP.encode("utf-16-le")).decode()
    command = ssh_base(key, known_hosts)
    if route is not None:
        proxy = ssh_base(key, known_hosts) + ["-o", "HostKeyAlias=vigil.support123.fr",
                 "-W", route["targets"][host] + ":22", route["jump_user"] + "@" + route["jump_host"]]
        command += ["-o", "HostKeyAlias=" + host, "-o", "ProxyCommand=" + shlex.join(proxy)]
    return command + [user + "@" + host,
            "powershell.exe -NoLogo -NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand " + encoded]


def ssh_failure_category(stderr):
    """Classify known diagnostics; never return any substring of remote output."""
    message = stderr.decode("utf-8", errors="replace").lower()
    if "remote host identification has changed" in message or "host key has changed" in message:
        return "host-key-mismatch"
    if "host key is known for" in message and "strict checking" in message:
        return "host-key-missing"
    if "host key verification failed" in message:
        return "host-key-verification"
    if ("invalid format" in message or "error in libcrypto" in message) and "key" in message:
        return "key-invalid-format"
    if (("identity file" in message and "not accessible" in message)
            or ("load key" in message and "no such file or directory" in message)):
        return "key-missing"
    if any(marker in message for marker in ("bad configuration option", "unsupported option",
                                           "unknown option", "illegal option", "invalid option")):
        return "bad-option"
    if any(marker in message for marker in ("could not resolve hostname", "name or service not known",
                                           "temporary failure in name resolution")):
        return "dns"
    if any(marker in message for marker in ("connection timed out", "operation timed out", "connect timeout")):
        return "timeout"
    if "connection refused" in message:
        return "connection-refused"
    if any(marker in message for marker in ("network is unreachable", "no route to host", "host is down")):
        return "network-unreachable"
    if any(marker in message for marker in ("permission denied (", "authentication failed",
                                           "no supported authentication methods", "no more authentication methods")):
        return "authentication-refused"
    if "exchange remote operation failed" in message or "clixml" in message:
        return "powershell-remote-error"
    if "powershell.exe" in message and "not recognized" in message:
        return "powershell-unavailable"
    return "unclassified"


def remote(host, user, key, known_hosts, code, data, route=None):
    try:
        done = subprocess.run(ssh_command(host, user, key, known_hosts, route=route), input=payload(code, data),
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=55, check=False)
    except subprocess.TimeoutExpired:
        raise DeployError("Exchange SSH operation failed [timeout]") from None
    except FileNotFoundError:
        raise DeployError("Exchange SSH operation failed [ssh-client-missing]") from None
    except OSError:
        raise DeployError("Exchange SSH operation failed [local-process-error]") from None
    if done.returncode:
        # PowerShell and SSH output can contain paths, configuration, or secrets.
        raise DeployError("Exchange SSH operation failed [" + ssh_failure_category(done.stderr) + "]")
    try:
        result = json.loads(done.stdout.decode("utf-8-sig").strip())
        if not isinstance(result, dict):
            raise ValueError()
        return result
    except (UnicodeError, ValueError):
        raise DeployError("Exchange host did not return one JSON status object") from None


def materialize(value, target):
    if not value:
        raise DeployError("SSH_PRIVATE_KEY and EXCHANGE_SSH_KNOWN_HOSTS are required")
    # Supports GitLab file variables or literal content, without echoing either.
    is_file = "\n" not in value and len(value) < 4096 and Path(value).is_file()
    content = Path(value).read_bytes() if is_file else value.encode()
    target.write_bytes(content.rstrip(b"\r\n") + b"\n")
    target.chmod(0o600)


def parse_timestamp(value):
    try:
        parsed = datetime.datetime.fromisoformat(value.replace("Z", "+00:00"))
        if parsed.tzinfo is None:
            raise ValueError()
        return parsed
    except (AttributeError, TypeError, ValueError):
        raise DeployError("Invalid Exchange task timestamp") from None


def run(apply, env):
    ref = validate_ref(env.get("EXCHANGE_SCRIPTS_REF"))
    user = env.get("EXCHANGE_SSH_USER", "")
    route = ssh_route(env)
    api = GitLab(env.get("CI_API_V4_URL", ""), env.get("CI_JOB_TOKEN", ""))
    if apply and (env.get("CI_COMMIT_BRANCH") != env.get("CI_DEFAULT_BRANCH")
                  or not env.get("CI_DEFAULT_BRANCH") or env.get("DEPLOY_EXCHANGE_PEERS") != "true"):
        raise DeployError("Apply requires the default-branch CI job with DEPLOY_EXCHANGE_PEERS=true")
    if apply:
        api.require_main_ancestor(ref)
    files = api.files(ref)
    records = manifest(files)
    print(f"Source pinned: project {PROJECT}, SHA {ref}, four collector scripts", flush=True)
    with tempfile.TemporaryDirectory(prefix="vigil-exchange-") as temporary:
        base = Path(temporary)
        key, known = base / "id", base / "known_hosts"
        materialize(env.get("SSH_PRIVATE_KEY", ""), key)
        materialize(env.get("EXCHANGE_SSH_KNOWN_HOSTS", ""), known)
        # Finish all read-only checks before changing any of the five hosts.
        for host in HOSTS:
            print(f"{host}: preflight", flush=True)
            ready = remote(host, user, key, known, PREFLIGHT, {"host": host}, route=route)
            if ready.get("Status") != "ready" or ready.get("Hostname") != host:
                raise DeployError("Exchange preflight result rejected")
        if not apply:
            print("Preflight passed on five hosts; no files or tasks changed", flush=True)
            return
        installed_at = {}
        for host in HOSTS:
            print(f"{host}: installing pinned peer collector", flush=True)
            api.require_main_ancestor(ref)
            data = {"host": host, "sha": ref, "peers": HOSTS, "files": records}
            installed = remote(host, user, key, known, APPLY, data, route=route)
            if (installed.get("Status") not in ("installed", "updated")
                    or installed.get("TaskName") != "Vigil-ExchangePeers"
                    or installed.get("Hostname") != host
                    or installed.get("ScriptPath") != r"C:\ProgramData\Vigil\collectors" + "\\" + ref + r"\Test-ExchangePeers.ps1"
                    or installed.get("PeerCount") != 4 or installed.get("IntervalSeconds") != 60):
                raise DeployError("Exchange installer status rejected")
            installed_at[host] = parse_timestamp(installed.get("DeploymentStartedAt"))
        for host in HOSTS:
            deadline = time.monotonic() + 150
            while True:
                print(f"{host}: verifying scheduled execution", flush=True)
                checked = remote(host, user, key, known, VERIFY, {"sha": ref}, route=route)
                if checked.get("Status") != "present" or checked.get("TaskState") not in ("Ready", "Running"):
                    raise DeployError("Exchange scheduled task verification failed")
                recent = parse_timestamp(checked.get("LastRunTime")) >= installed_at[host]
                if recent and checked.get("TaskState") == "Ready":
                    if checked.get("LastTaskResult") != 0:
                        raise DeployError("Exchange scheduled execution returned an error")
                    print(f"{host}: SYSTEM task, interval 60s, fresh execution succeeded", flush=True)
                    break
                if time.monotonic() >= deadline:
                    raise DeployError("No successful fresh Exchange scheduled execution within 150 seconds")
                time.sleep(10)
    print("Peer collectors installed on five hosts; verify fresh metrics in Vigil", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--preflight", action="store_true", help="read-only source and Windows checks")
    mode.add_argument("--apply", action="store_true", help="install after all preflights succeed")
    args = parser.parse_args()
    try:
        run(args.apply, os.environ)
        return 0
    except DeployError as exc:
        print("ERROR: " + str(exc), file=sys.stderr)
        return 1
    except Exception:
        print("ERROR: Exchange deployment failed; detailed output suppressed", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
