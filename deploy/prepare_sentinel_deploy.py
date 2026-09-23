#!/usr/bin/env python3
"""Prepare private Ansible inputs; never print inventory, tokens or key material.

SENTINEL_SSH_VIA_VIGIL=true requires pinned SENTINEL_SSH_KNOWN_HOSTS
(literal or GitLab file variable) for each target address and DEPLOY_HOST.
Absent/false preserves direct access, including legacy key discovery only when
no pinned known-hosts input was supplied. SSH always uses strict verification.
"""
import argparse
import ipaddress
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys


class PreparationError(Exception):
    pass


def host(value):
    if not isinstance(value, str) or not value or len(value) > 253:
        raise PreparationError("Invalid SSH host")
    try:
        return str(ipaddress.ip_address(value))
    except ValueError:
        if not re.fullmatch(r"[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?", value):
            raise PreparationError("Invalid SSH host") from None
        if any(not label or len(label) > 63 or label.startswith("-") or label.endswith("-") for label in value.split(".")):
            raise PreparationError("Invalid SSH host") from None
        return value


def user(value):
    if not isinstance(value, str) or not re.fullmatch(r"[A-Za-z_][A-Za-z0-9_.-]*", value):
        raise PreparationError("Invalid SSH user")
    return value


def read_material(value):
    if not isinstance(value, str) or not value:
        raise PreparationError("Required SSH material is missing")
    # A GitLab file variable contains a path; ordinary variables contain text.
    if "\n" not in value:
        try:
            source = Path(value)
            if source.is_file():
                if source.stat().st_size > 1 << 20:
                    raise PreparationError("SSH material exceeds size limit")
                value = source.read_text()
        except OSError:
            pass
    if not value.strip() or len(value.encode()) > 1 << 20:
        raise PreparationError("SSH material is empty or exceeds size limit")
    return value.rstrip("\n") + "\n"


def private_write(path, content):
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, "w") as stream:
        os.fchmod(stream.fileno(), 0o600)
        stream.write(content)


def command(argv, timeout):
    try:
        return subprocess.run(argv, capture_output=True, text=True, timeout=timeout, check=False)
    except (OSError, subprocess.TimeoutExpired):
        # Remote output and command arguments must never reach a CI exception.
        raise PreparationError("SSH preparation command failed or timed out") from None


def ssh_options(key, known):
    return ["-F", "/dev/null", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10",
            "-o", "ConnectionAttempts=1", "-o", "ServerAliveInterval=10",
            "-o", "ServerAliveCountMax=2", "-o", "IdentitiesOnly=yes",
            "-o", "StrictHostKeyChecking=yes", "-o", 'UserKnownHostsFile="' + str(known).replace("\\", "\\\\").replace('"', '\\"') + '"',
            "-o", "GlobalKnownHostsFile=/dev/null", "-i", str(key)]


def prepare(env, output_dir):
    try:
        data = json.loads(env.get("SENTINEL_DATA", ""))
    except (ValueError, TypeError):
        raise PreparationError("SENTINEL_DATA must be a JSON array") from None
    if not isinstance(data, list) or not data or len(data) > 100:
        raise PreparationError("SENTINEL_DATA must contain between 1 and 100 sentinels")
    records, names = [], set()
    for item in data:
        if not isinstance(item, dict):
            raise PreparationError("Invalid sentinel deployment record")
        name = item.get("name")
        if not isinstance(name, str) or not re.fullmatch(r"[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}", name) or name in names:
            raise PreparationError("Invalid or duplicate sentinel name")
        names.add(name)
        arch, token = item.get("arch"), item.get("token")
        if arch not in ("amd64", "arm64") or not isinstance(token, str):
            raise PreparationError("Invalid sentinel architecture or deployment token")
        records.append({"name": name, "host": host(item.get("host")), "user": user(item.get("user")), "arch": arch, "token": token})
    via = env.get("SENTINEL_SSH_VIA_VIGIL", "")
    if via not in ("", "false", "true"):
        raise PreparationError("SENTINEL_SSH_VIA_VIGIL must be true or false")
    via = via == "true"
    pinned = env.get("SENTINEL_SSH_KNOWN_HOSTS", "")
    if via and not pinned:
        raise PreparationError("Vigil SSH routing requires SENTINEL_SSH_KNOWN_HOSTS")
    jump_host = host(env.get("DEPLOY_HOST")) if via else None
    jump_user = user(env.get("DEPLOY_USER")) if via else None
    key_text = read_material(env.get("SSH_PRIVATE_KEY"))
    known_text = read_material(pinned) if pinned else ""
    destination = Path(output_dir).absolute()
    # Only a fresh private directory is accepted; do not follow a pre-existing
    # symlink or overwrite another job's secret files.
    destination.mkdir(mode=0o700)
    key, known = destination / "id_ed25519", destination / "known_hosts"
    created = []
    try:
        created.append(key)
        private_write(key, key_text)
        targets = sorted({record["host"] for record in records})
        if not pinned:
            for target in targets:
                scanned = command(["ssh-keyscan", "-H", "-T", "10", target], 15)
                if scanned.returncode != 0 or not scanned.stdout.strip() or len(scanned.stdout) > 1 << 20:
                    raise PreparationError("Direct sentinel SSH host-key discovery failed")
                known_text += scanned.stdout
        created.append(known)
        private_write(known, known_text)
        for address in targets + ([jump_host] if via else []):
            found = command(["ssh-keygen", "-F", address, "-f", str(known)], 10)
            if found.returncode != 0:
                raise PreparationError("Pinned SSH host key is missing for a required address")
        inventory = {"all": {"children": {"sentinels": {"hosts": {}}}}}
        for record in records:
            options = ssh_options(key, known) + ["-o", "HostKeyAlias=" + record["host"]]
            if via:
                target = record["host"]
                if ":" in target:
                    target = "[" + target + "]"
                proxy = ["ssh", "-a", "-T"] + ssh_options(key, known) + [
                    "-o", "HostKeyAlias=" + jump_host,
                    "-W", target + ":22", jump_user + "@" + jump_host]
                options += ["-o", "ProxyCommand=" + shlex.join(proxy)]
            inventory["all"]["children"]["sentinels"]["hosts"][record["name"]] = {
                "ansible_host": record["host"], "ansible_user": record["user"],
                "ansible_ssh_private_key_file": str(key),
                "ansible_ssh_common_args": shlex.join(options),
                "sentinel_arch": record["arch"], "sentinel_token": record["token"],
            }
        output = destination / "inventory.json"
        created.append(output)
        private_write(output, json.dumps(inventory))
        return len(records)
    except Exception:
        for path in created:
            path.unlink(missing_ok=True)
        destination.rmdir()
        raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output-dir", default=".sentinel-deploy")
    args = parser.parse_args()
    try:
        count = prepare(os.environ, args.output_dir)
    except PreparationError as exc:
        print("ERROR: " + str(exc), file=sys.stderr)
        return 1
    except Exception:
        print("ERROR: sentinel SSH preparation failed; details suppressed", file=sys.stderr)
        return 1
    print(f"Private sentinel inventory prepared for {count} host(s)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
