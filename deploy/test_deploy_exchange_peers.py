import base64
import hashlib
import io
import json
from pathlib import Path
import subprocess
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
        def ready(host, user, key, known, code, data):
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
        def result(host, user, key, known, code, data):
            codes.append(code)
            if code == deploy.PREFLIGHT:
                return {"Status": "ready", "Hostname": host}
            if code == deploy.APPLY:
                return {"Status": "installed", "TaskName": "Vigil-ExchangePeers", "Hostname": host,
                        "PeerCount": 4, "IntervalSeconds": 60,
                        "ScriptPath": "C:\\ProgramData\\Vigil\\collectors\\" + SHA + "\\Test-ExchangePeers.ps1",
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
