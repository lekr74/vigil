import base64
import hashlib
import io
import json
from pathlib import Path
import subprocess
import shlex
import tarfile
import tempfile
import unittest
from unittest.mock import patch

import deploy_exchange_peers as deploy

SHA = "a" * 40
HEAD = "b" * 40


def archive(entries=None):
    output = io.BytesIO()
    with tarfile.open(fileobj=output, mode="w:gz") as tar:
        for name, content, kind in entries or [("root/" + f, f.encode(), tarfile.REGTYPE) for f in deploy.FILES]:
            member = tarfile.TarInfo(name)
            member.size = len(content) if kind == tarfile.REGTYPE else 0
            member.type = kind
            member.linkname = "outside"
            tar.addfile(member, io.BytesIO(content) if member.size else None)
    return output.getvalue()


class SourceTests(unittest.TestCase):
    def test_sha_pinning(self):
        self.assertEqual(deploy.validate_ref(SHA.upper()), SHA)
        for value in ("main", "abc123", "a" * 39, "g" * 40, "a" * 40 + ";whoami", None):
            with self.subTest(value=value), self.assertRaises(deploy.DeployError):
                deploy.validate_ref(value)

    def test_ancestry_walk_and_unmerged_rejection(self):
        api = deploy.GitLab("https://gitlab.example.invalid/api/v4", "test-token")
        commits = {"main": (HEAD, [SHA]), SHA: (SHA, [])}
        with patch.object(api, "commit", side_effect=lambda ref: commits[ref]):
            self.assertEqual(api.require_main_ancestor(SHA), HEAD)
            with self.assertRaises(deploy.DeployError):
                api.require_main_ancestor("c" * 40)

    def test_allowlist_and_integrity(self):
        entries = [("root/" + f, f.encode(), tarfile.REGTYPE) for f in deploy.FILES]
        entries += [("root/vigil-config.ps1", b"private-token-must-stay-out", tarfile.REGTYPE)]
        files = deploy.extract_files(archive(entries))
        self.assertEqual(set(files), set(deploy.FILES))
        records = deploy.manifest(files)
        encoded = deploy.payload(deploy.APPLY, {"files": records})
        self.assertNotIn(b"private-token", encoded)
        for record in records:
            decoded = base64.b64decode(record["content"])
            self.assertEqual(record["sha256"], hashlib.sha256(decoded).hexdigest())

    def test_rejects_missing_duplicate_links_and_traversal(self):
        regular = [("root/" + f, f.encode(), tarfile.REGTYPE) for f in deploy.FILES]
        cases = [regular[:-1], regular + [regular[0]],
                 [(regular[0][0], b"", tarfile.SYMTYPE)] + regular[1:],
                 regular + [("root/../outside", b"bad", tarfile.REGTYPE)]]
        for entries in cases:
            with self.subTest(entries=entries), self.assertRaises(deploy.DeployError):
                deploy.extract_files(archive(entries))

    def test_gitlab_token_only_header_and_no_redirect(self):
        api = deploy.GitLab("https://gitlab.example.invalid/api/v4", "private-job-token")
        with patch.object(api.opener, "open") as mocked:
            mocked.return_value.__enter__.return_value.read.return_value = b"{}"
            api.get("/repository/commits/main")
            request = mocked.call_args.args[0]
            self.assertNotIn("private-job-token", request.full_url)
            self.assertEqual(request.get_header("Job-token"), "private-job-token")
        with self.assertRaises(deploy.DeployError):
            deploy.NoRedirect().redirect_request(None, None, 302, "", {}, "https://elsewhere.invalid")


class TransportTests(unittest.TestCase):
    def test_stdin_line_and_short_encoded_bootstrap(self):
        data = {"host": deploy.HOSTS[0], "files": [{"content": "line1\nline2 ' $() ;"}]}
        encoded = deploy.payload(deploy.APPLY, data)
        self.assertEqual(encoded.count(b"\n"), 1)
        self.assertEqual(json.loads(encoded)["data"], data)
        command = deploy.ssh_command(deploy.HOSTS[0], "administrator", "/tmp/key", "/tmp/known")
        self.assertIn("StrictHostKeyChecking=yes", command)
        self.assertNotIn("line1", " ".join(command))
        self.assertLess(len(command[-1]), 2000)
        bootstrap = base64.b64decode(command[-1].split()[-1]).decode("utf-16-le")
        self.assertIn("ReadLine()", bootstrap)
        self.assertNotIn("ReadToEnd", bootstrap)
        for host, user in (("unapproved.invalid", "administrator"), (deploy.HOSTS[0], "-oProxyCommand=bad")):
            with self.assertRaises(deploy.DeployError):
                deploy.ssh_command(host, user, "/tmp/key", "/tmp/known")

    def test_remote_uses_stdin_without_shell_and_suppresses_errors(self):
        with patch.object(deploy.subprocess, "run") as mocked:
            mocked.return_value = subprocess.CompletedProcess([], 0, b'{"Status":"ready"}', b"")
            self.assertEqual(deploy.remote(deploy.HOSTS[0], "administrator", "/key", "/known", "code", {}), {"Status": "ready"})
            self.assertNotIn("shell", mocked.call_args.kwargs)
            self.assertIn("input", mocked.call_args.kwargs)
            mocked.return_value = subprocess.CompletedProcess([], 1, b"private-value", b"private-value")
            with self.assertRaises(deploy.DeployError) as caught:
                deploy.remote(deploy.HOSTS[0], "administrator", "/key", "/known", "code", {})
            self.assertNotIn("private-value", str(caught.exception))

    def test_vigil_proxy_pins_both_hosts_and_quotes_every_argument(self):
        targets = {host: "172.16.10." + str(index + 10) for index, host in enumerate(deploy.HOSTS)}
        env = {"EXCHANGE_SSH_VIA_VIGIL": "true", "DEPLOY_HOST": "172.16.10.200", "DEPLOY_USER": "root",
               "EXCHANGE_SSH_TARGETS": json.dumps(targets)}
        route = deploy.ssh_route(env)
        key, known = "/tmp/key ' $(touch never);", "/tmp/known hosts ' file"
        command = deploy.ssh_command(deploy.HOSTS[1], "administrator", key, known, route)
        proxy_text = next(arg[len("ProxyCommand="):] for arg in command if arg.startswith("ProxyCommand="))
        proxy = shlex.split(proxy_text)
        self.assertEqual(proxy[-4:], ["HostKeyAlias=vigil.support123.fr", "-W", targets[deploy.HOSTS[1]] + ":22", "root@172.16.10.200"])
        for argv in (command, proxy):
            self.assertIn("-4", argv)
            self.assertIn("-a", argv)
            self.assertIn("StrictHostKeyChecking=yes", argv)
            self.assertIn("UserKnownHostsFile=" + known, argv)
            self.assertIn("IdentitiesOnly=yes", argv)
            self.assertIn(key, argv)
        self.assertIn("HostKeyAlias=" + deploy.HOSTS[1], command)
        self.assertEqual(command[-2], "administrator@" + deploy.HOSTS[1])
        self.assertIsNone(deploy.ssh_route({}))
        self.assertFalse(any(arg.startswith("ProxyCommand=") for arg in deploy.ssh_command(deploy.HOSTS[0], "administrator", key, known)))

    def test_vigil_route_rejects_bad_maps_addresses_and_injection(self):
        targets = {host: "10.0.0." + str(index + 1) for index, host in enumerate(deploy.HOSTS)}
        base = {"EXCHANGE_SSH_VIA_VIGIL": "true", "DEPLOY_HOST": "10.0.0.100", "DEPLOY_USER": "root",
                "EXCHANGE_SSH_TARGETS": json.dumps(targets)}
        overrides = [
            {"DEPLOY_USER": "root; echo SECRET"}, {"DEPLOY_USER": "-oProxyCommand=SECRET"},
            {"DEPLOY_HOST": "10.0.0.1; echo SECRET"}, {"DEPLOY_HOST": "127.0.0.1"},
            {"DEPLOY_HOST": "169.254.1.1"}, {"DEPLOY_HOST": "8.8.8.8"},
            {"EXCHANGE_SSH_VIA_VIGIL": "yes"}, {"EXCHANGE_SSH_TARGETS": "not-json SECRET"},
            {"EXCHANGE_SSH_TARGETS": json.dumps({})}, {"EXCHANGE_SSH_TARGETS": "[]"},
            {"EXCHANGE_SSH_TARGETS": json.dumps(dict(targets, extra="10.0.0.20"))},
        ]
        for bad in ("127.0.0.1", "169.254.1.1", "8.8.8.8", "::1", "192.0.2.10", "10.0.0.1;SECRET", {}, 123):
            overrides.append({"EXCHANGE_SSH_TARGETS": json.dumps(dict(targets, **{deploy.HOSTS[0]: bad}))})
        duplicate = '{"ex1.monmailpro.lu":"10.0.0.1","ex1.monmailpro.lu":"10.0.0.2"}'
        overrides.append({"EXCHANGE_SSH_TARGETS": duplicate})
        for override in overrides:
            with self.subTest(override=override), self.assertRaises(deploy.DeployError) as caught:
                deploy.ssh_route(dict(base, **override))
            self.assertNotIn("SECRET", str(caught.exception))

    def test_ssh_failure_categories_do_not_expose_hostile_stderr(self):
        cases = {
            "dns": b"ssh: Could not resolve hostname SECRET-HOST: Name or service not known",
            "timeout": b"ssh: connect to host SECRET-HOST port 22: Connection timed out",
            "connection-refused": b"ssh: connect to host SECRET-HOST port 22: Connection refused",
            "network-unreachable": b"ssh: connect to host SECRET-HOST port 22: No route to host",
            "host-key-missing": b"No ED25519 host key is known for SECRET-HOST and you have requested strict checking.",
            "host-key-mismatch": b"WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! SECRET-HOST",
            "host-key-verification": b"Host key verification failed. SECRET-HOST",
            "authentication-refused": b"SECRET-USER@SECRET-HOST: Permission denied (publickey,password).",
            "key-invalid-format": b'Load key "/SECRET-KEY": invalid format. Permission denied (publickey).',
            "key-missing": b"Warning: Identity file /SECRET-KEY not accessible: No such file or directory.",
            "bad-option": b"command-line: Bad configuration option: SECRET-OPTION",
            "powershell-remote-error": b"Exchange remote operation failed SECRET-TOKEN",
            "powershell-unavailable": b"powershell.exe is not recognized as an internal or external command SECRET-TOKEN",
            "unclassified": b"SECRET-TOKEN\xff\x00\x1b[31m arbitrary hostile stderr",
        }
        for expected, diagnostic in cases.items():
            with self.subTest(category=expected):
                hostile = diagnostic + b"\n-----BEGIN PRIVATE KEY-----SECRET-KEY\nhttps://SECRET-TOKEN@SECRET-HOST\n"
                self.assertEqual(deploy.ssh_failure_category(hostile), expected)
                with patch.object(deploy.subprocess, "run", return_value=subprocess.CompletedProcess([], 255, b"SECRET-STDOUT", hostile)):
                    with self.assertRaises(deploy.DeployError) as caught:
                        deploy.remote(deploy.HOSTS[0], "administrator", "/key", "/known", "code", {})
                self.assertEqual(str(caught.exception), "Exchange SSH operation failed [" + expected + "]")
                self.assertNotIn("SECRET", str(caught.exception))
        self.assertEqual(deploy.ssh_failure_category(b'Load key "/SECRET": error in libcrypto'), "key-invalid-format")

    def test_ssh_process_exceptions_are_static(self):
        cases = ((subprocess.TimeoutExpired("SECRET-COMMAND", 55, stderr=b"SECRET"), "timeout"),
                 (FileNotFoundError("SECRET-PATH"), "ssh-client-missing"),
                 (OSError("SECRET-PATH"), "local-process-error"))
        for exception, category in cases:
            with self.subTest(category=category), patch.object(deploy.subprocess, "run", side_effect=exception):
                with self.assertRaises(deploy.DeployError) as caught:
                    deploy.remote(deploy.HOSTS[0], "administrator", "/key", "/known", "code", {})
                self.assertEqual(str(caught.exception), "Exchange SSH operation failed [" + category + "]")

    def test_protected_material_can_be_file_or_text(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "source"
            target = Path(directory) / "target"
            source.write_text("key-content\n")
            deploy.materialize(str(source), target)
            self.assertEqual(target.read_bytes(), b"key-content\n")
            self.assertEqual(target.stat().st_mode & 0o777, 0o600)
            deploy.materialize("literal\nvalue", target)
            self.assertEqual(target.read_bytes(), b"literal\nvalue\n")

    def test_preflight_never_reads_private_configuration(self):
        self.assertIn("Get-Item", deploy.PREFLIGHT)
        self.assertNotIn("Get-Content", deploy.PREFLIGHT)
        self.assertNotIn("ReadAll", deploy.PREFLIGHT)
        self.assertNotIn("New-Item", deploy.PREFLIGHT)
        self.assertNotIn("Register-ScheduledTask -", deploy.PREFLIGHT)

    def test_preflight_unmerged_sha_has_only_read_only_remote_calls(self):
        env = {"EXCHANGE_SCRIPTS_REF": SHA, "CI_API_V4_URL": "https://gitlab.example.invalid/api/v4",
               "CI_JOB_TOKEN": "token", "EXCHANGE_SSH_USER": "administrator",
               "SSH_PRIVATE_KEY": "unused", "EXCHANGE_SSH_KNOWN_HOSTS": "unused"}
        files = {name: name.encode() for name in deploy.FILES}
        def ready(host, user, key, known, code, data, route=None):
            self.assertEqual(code, deploy.PREFLIGHT)
            return {"Status": "ready", "Hostname": host}
        with patch.object(deploy.GitLab, "files", return_value=files), \
             patch.object(deploy.GitLab, "require_main_ancestor") as ancestry, \
             patch.object(deploy, "remote", side_effect=ready) as remote, \
             patch.object(deploy, "materialize"), patch("sys.stdout", new=io.StringIO()):
            deploy.run(False, env)
        ancestry.assert_not_called()
        self.assertEqual(remote.call_count, 5)

    def test_apply_all_preflights_before_mutation_and_fresh_task_success(self):
        env = {"EXCHANGE_SCRIPTS_REF": SHA, "CI_API_V4_URL": "https://gitlab.example.invalid/api/v4",
               "CI_JOB_TOKEN": "token", "EXCHANGE_SSH_USER": "administrator",
               "SSH_PRIVATE_KEY": "unused", "EXCHANGE_SSH_KNOWN_HOSTS": "unused",
               "CI_DEFAULT_BRANCH": "main", "CI_COMMIT_BRANCH": "main", "DEPLOY_EXCHANGE_PEERS": "true"}
        files = {name: name.encode() for name in deploy.FILES}
        codes = []
        def result(host, user, key, known, code, data, route=None):
            codes.append(code)
            if code == deploy.PREFLIGHT:
                return {"Status": "ready", "Hostname": host}
            if code == deploy.APPLY:
                return {"Status": "installed", "TaskName": "Vigil-ExchangePeers", "Hostname": host,
                        "PeerCount": 4, "IntervalSeconds": 60,
                        "ScriptPath": json.loads(r'{"ScriptPath":"C:\\ProgramData\\Vigil\\collectors\\aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\\Test-ExchangePeers.ps1"}')["ScriptPath"],
                        "DeploymentStartedAt": "2026-09-15T10:00:00+00:00"}
            return {"Status": "present", "TaskState": "Ready", "LastTaskResult": 0,
                    "LastRunTime": "2026-09-15T10:01:00+00:00"}
        with patch.object(deploy.GitLab, "files", return_value=files), \
             patch.object(deploy.GitLab, "require_main_ancestor", return_value=HEAD) as ancestry, \
             patch.object(deploy, "remote", side_effect=result), \
             patch.object(deploy, "materialize"), patch("sys.stdout", new=io.StringIO()):
            deploy.run(True, env)
        self.assertEqual(codes, [deploy.PREFLIGHT] * 5 + [deploy.APPLY] * 5 + [deploy.VERIFY] * 5)
        self.assertEqual(ancestry.call_count, 6)

    def test_apply_requires_opt_in_default_branch(self):
        env = {"EXCHANGE_SCRIPTS_REF": SHA, "CI_API_V4_URL": "https://gitlab.example.invalid/api/v4",
               "CI_JOB_TOKEN": "token", "CI_DEFAULT_BRANCH": "main", "CI_COMMIT_BRANCH": "topic",
               "DEPLOY_EXCHANGE_PEERS": "true"}
        with patch.object(deploy.GitLab, "get") as network, self.assertRaises(deploy.DeployError):
            deploy.run(True, env)
        network.assert_not_called()


if __name__ == "__main__":
    unittest.main()
