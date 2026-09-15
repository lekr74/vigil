#!/usr/bin/env python3
"""Deploy only the DBx collectors using pinned GitLab CI sources and SSH."""
import argparse
import base64
import hashlib
import os
import re
from pathlib import Path
import sys
import tempfile
import time

from deploy_exchange_peers import (DeployError, GitLab, HOSTS, PROJECT, PREFLIGHT,
    materialize, parse_timestamp, remote, ssh_route, validate_ref)

FILES = ("Monitor-ExchangeDatabases.ps1", "Vigil-CollectorCommon.ps1",
         "Push-VigilMetrics.ps1", "Install-ExchangeDatabaseTask.ps1")

APPLY = r"""param($d)
$ErrorActionPreference='Stop'
$dir='C:\ProgramData\Vigil\database-collectors\'+$d.sha
$allowed=@('Monitor-ExchangeDatabases.ps1','Vigil-CollectorCommon.ps1','Push-VigilMetrics.ps1','Install-ExchangeDatabaseTask.ps1')
if($d.sha -notmatch '^[a-f0-9]{40}$'){throw 'Invalid release'}
if(@($d.files).Count -ne 4){throw 'Invalid manifest'}
foreach($parent in @('C:\ProgramData\Vigil','C:\ProgramData\Vigil\database-collectors')){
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
Protect-CollectorPath 'C:\ProgramData\Vigil\database-collectors' $true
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
$result=& (Join-Path $dir 'Install-ExchangeDatabaseTask.ps1') -ScriptsDir $dir -VigilHost $d.host -DagName $d.dag | ConvertFrom-Json
$result | Add-Member -NotePropertyName DeploymentStartedAt -NotePropertyValue $started
$result | ConvertTo-Json -Compress
"""

VERIFY = r"""param($d)
$ErrorActionPreference='Stop'
$dir='C:\ProgramData\Vigil\database-collectors\'+$d.sha
$result=& (Join-Path $dir 'Install-ExchangeDatabaseTask.ps1') -Verify | ConvertFrom-Json
$task=Get-ScheduledTask -TaskName 'Vigil-ExchangeDatabases' -TaskPath '\' -ErrorAction Stop
if($task.Principal.UserId -notin @('SYSTEM','NT AUTHORITY\SYSTEM','S-1-5-18')){throw 'Task is not SYSTEM'}
if(@($task.Triggers).Count -ne 1 -or $task.Triggers[0].Repetition.Interval -ne 'PT1M'){throw 'Task interval differs'}
if(@($task.Actions).Count -ne 1 -or $task.Actions[0].WorkingDirectory -ne $dir -or $task.Actions[0].Arguments -notlike ('*'+$dir+'\Monitor-ExchangeDatabases.ps1*')){throw 'Task action differs'}
if($task.Actions[0].Arguments -notlike ('*-DagName "'+$d.dag+'"*')){throw 'Task DAG differs'}
if([Xml.XmlConvert]::ToTimeSpan($task.Settings.ExecutionTimeLimit).TotalSeconds -ne 120){throw 'Task timeout differs'}
if([string]$task.Settings.MultipleInstances -notin @('IgnoreNew','2')){throw 'Task overlap policy differs'}
$info=Get-ScheduledTaskInfo -TaskName 'Vigil-ExchangeDatabases' -TaskPath '\'
$result.LastRunTime=$info.LastRunTime.ToUniversalTime().ToString('o')
$result | ConvertTo-Json -Compress
"""

def run(apply, env):
    ref = validate_ref(env.get("EXCHANGE_DATABASE_SCRIPTS_REF"))
    dag = env.get("EXCHANGE_DATABASE_DAG_NAME", "")
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,63}", dag):
        raise DeployError("EXCHANGE_DATABASE_DAG_NAME must be an explicit valid DAG name")
    user = env.get("EXCHANGE_SSH_USER", "")
    route = ssh_route(env)
    api = GitLab(env.get("CI_API_V4_URL", ""), env.get("CI_JOB_TOKEN", ""))
    if apply and (env.get("CI_COMMIT_BRANCH") != env.get("CI_DEFAULT_BRANCH")
                  or not env.get("CI_DEFAULT_BRANCH") or env.get("DEPLOY_EXCHANGE_DATABASES") != "true"):
        raise DeployError("Apply requires the default-branch CI job with DEPLOY_EXCHANGE_DATABASES=true")
    if apply:
        api.require_main_ancestor(ref)
    files = api.files(ref, FILES)
    records = [{"name": name, "sha256": hashlib.sha256(files[name]).hexdigest(),
                "content": base64.b64encode(files[name]).decode()} for name in FILES]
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
            print(f"{host}: installing pinned database collector", flush=True)
            api.require_main_ancestor(ref)
            data = {"host": host, "sha": ref, "dag": dag, "files": records}
            installed = remote(host, user, key, known, APPLY, data, route=route)
            if (installed.get("Status") not in ("installed", "updated")
                    or installed.get("TaskName") != "Vigil-ExchangeDatabases"
                    or installed.get("Hostname") != host
                    or installed.get("ScriptPath") != r"C:\ProgramData\Vigil\database-collectors" + "\\" + ref + r"\Monitor-ExchangeDatabases.ps1"
                    or installed.get("IntervalSeconds") != 60
                    or installed.get("DagName") != dag or installed.get("ExecutionTimeLimitSeconds") != 120):
                raise DeployError("Exchange installer status rejected")
            installed_at[host] = parse_timestamp(installed.get("DeploymentStartedAt"))
        for host in HOSTS:
            deadline = time.monotonic() + 240
            while True:
                print(f"{host}: verifying scheduled execution", flush=True)
                checked = remote(host, user, key, known, VERIFY, {"sha": ref, "dag": dag}, route=route)
                if checked.get("Status") != "present" or checked.get("TaskState") not in ("Ready", "Running"):
                    raise DeployError("Exchange scheduled task verification failed")
                recent = parse_timestamp(checked.get("LastRunTime")) >= installed_at[host]
                if recent and checked.get("TaskState") == "Ready":
                    if checked.get("LastTaskResult") != 0:
                        raise DeployError("Exchange scheduled execution returned an error")
                    print(f"{host}: SYSTEM task, interval 60s, fresh execution succeeded", flush=True)
                    break
                if time.monotonic() >= deadline:
                    raise DeployError("No successful fresh Exchange scheduled execution within 240 seconds")
                time.sleep(10)
    print("Database collectors installed on five hosts; verify fresh metrics in Vigil", flush=True)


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
