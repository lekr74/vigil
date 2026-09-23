import contextlib
import io
import json
import os
from pathlib import Path
import shlex
import stat
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import prepare_sentinel_deploy as deploy


class SentinelPreparationTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="sentinel-test-")
        self.addCleanup(self.tmp.cleanup)
        self.base = Path(self.tmp.name)
        self.out = self.base / "private output"
        self.env = {
            "SSH_PRIVATE_KEY": "private-key-fixture\n",
            "SENTINEL_SSH_KNOWN_HOSTS": "known-host-keys-fixture\n",
            "SENTINEL_DATA": json.dumps([
                {"name": "oracle-ash", "host": "10.0.0.1", "user": "ubuntu", "arch": "arm64", "token": "private-token-fixture"},
                {"name": "sentinel-fenrir", "host": "10.0.0.2", "user": "root", "arch": "amd64", "token": ""},
            ]),
            "DEPLOY_HOST": "172.16.0.1", "DEPLOY_USER": "root",
        }

    def success(self, argv, **kwargs):
        self.assertNotIn("private-token-fixture", repr(argv))
        self.assertNotIn("private-key-fixture", repr(argv))
        self.assertTrue(kwargs["capture_output"])
        self.assertLessEqual(kwargs["timeout"], 15)
        return subprocess.CompletedProcess(argv, 0, "host ssh-ed25519 public-key-fixture\n", "")

    def inventory(self):
        return json.loads((self.out / "inventory.json").read_text())["all"]["children"]["sentinels"]["hosts"]

    def assertStrict(self, options):
        self.assertIn("StrictHostKeyChecking=yes", options)
        self.assertIn("GlobalKnownHostsFile=/dev/null", options)
        self.assertIn("BatchMode=yes", options)
        self.assertIn("IdentitiesOnly=yes", options)
        self.assertNotIn("StrictHostKeyChecking=no", options)
        self.assertNotIn("accept-new", str(options))

    def test_pinned_jump_uses_strict_keys_for_exact_addresses_and_private_files(self):
        self.env["SENTINEL_SSH_VIA_VIGIL"] = "true"
        with patch.object(deploy.subprocess, "run", side_effect=self.success) as run:
            self.assertEqual(deploy.prepare(self.env, self.out), 2)
        self.assertEqual([call.args[0][2] for call in run.call_args_list], ["10.0.0.1", "10.0.0.2", "172.16.0.1"])
        self.assertTrue(all(call.args[0][0] == "ssh-keygen" for call in run.call_args_list))
        inv = self.inventory()
        self.assertEqual(inv["oracle-ash"]["sentinel_token"], "private-token-fixture")
        self.assertEqual(inv["sentinel-fenrir"]["sentinel_token"], "")
        self.assertEqual(inv["oracle-ash"]["sentinel_arch"], "arm64")
        args = shlex.split(inv["oracle-ash"]["ansible_ssh_common_args"])
        self.assertStrict(args)
        self.assertIn("HostKeyAlias=10.0.0.1", args)
        proxy = next(arg.split("=", 1)[1] for arg in args if arg.startswith("ProxyCommand="))
        proxy_args = shlex.split(proxy)
        self.assertStrict(proxy_args)
        self.assertIn("HostKeyAlias=172.16.0.1", proxy_args)
        self.assertEqual(proxy_args[-3:], ["-W", "10.0.0.1:22", "root@172.16.0.1"])
        self.assertNotIn("-A", proxy_args)
        self.assertEqual(stat.S_IMODE(self.out.stat().st_mode), 0o700)
        for filename in ["inventory.json", "known_hosts", "id_ed25519"]:
            self.assertEqual(stat.S_IMODE((self.out / filename).stat().st_mode), 0o600)

    def test_direct_pinned_does_not_scan_or_use_jump(self):
        for enabled in ("", "false"):
            self.env["SENTINEL_SSH_VIA_VIGIL"] = enabled
            self.out = self.base / ("direct" + enabled)
            with patch.object(deploy.subprocess, "run", side_effect=self.success) as run:
                deploy.prepare(self.env, self.out)
            self.assertTrue(all(call.args[0][0] == "ssh-keygen" for call in run.call_args_list))
            for values in self.inventory().values():
                self.assertNotIn("ProxyCommand", values["ansible_ssh_common_args"])
                self.assertStrict(shlex.split(values["ansible_ssh_common_args"]))

    def test_legacy_direct_discovery_remains_bounded_and_strict(self):
        del self.env["SENTINEL_SSH_KNOWN_HOSTS"]
        with patch.object(deploy.subprocess, "run", side_effect=self.success) as run:
            deploy.prepare(self.env, self.out)
        scans = [call.args[0] for call in run.call_args_list if call.args[0][0] == "ssh-keyscan"]
        self.assertEqual(scans, [["ssh-keyscan", "-H", "-T", "10", "10.0.0.1"], ["ssh-keyscan", "-H", "-T", "10", "10.0.0.2"]])
        self.assertStrict(shlex.split(self.inventory()["oracle-ash"]["ansible_ssh_common_args"]))

    def test_jump_without_pins_and_bad_inputs_fail_before_commands(self):
        for key, value in [("SENTINEL_SSH_VIA_VIGIL", "yes"), ("DEPLOY_HOST", "$(secret)"), ("DEPLOY_USER", "root;secret"), ("SENTINEL_SSH_KNOWN_HOSTS", "")]:
            with self.subTest(key=key):
                env = dict(self.env, SENTINEL_SSH_VIA_VIGIL="true")
                env[key] = value
                with patch.object(deploy.subprocess, "run") as run:
                    with self.assertRaises(deploy.PreparationError): deploy.prepare(env, self.out)
                    run.assert_not_called()
                self.assertFalse(self.out.exists())
        for field, value in [("host", "-oProxyCommand=secret"), ("user", "root;secret"), ("name", "[all:vars]"), ("arch", "../secret"), ("token", None)]:
            env = dict(self.env)
            records = json.loads(env["SENTINEL_DATA"])
            records[0][field] = value
            env["SENTINEL_DATA"] = json.dumps(records)
            with self.assertRaises(deploy.PreparationError): deploy.prepare(env, self.out)

    def test_file_variables(self):
        for key in ["SSH_PRIVATE_KEY", "SENTINEL_SSH_KNOWN_HOSTS"]:
            source = self.base / key
            source.write_text(self.env[key])
            self.env[key] = str(source)
        with patch.object(deploy.subprocess, "run", side_effect=self.success): deploy.prepare(self.env, self.out)
        self.assertEqual((self.out / "id_ed25519").read_text(), "private-key-fixture\n")
        self.assertEqual((self.out / "known_hosts").read_text(), "known-host-keys-fixture\n")

    def test_missing_pinned_key_has_no_discovery_fallback_and_cleans_material(self):
        with patch.object(deploy.subprocess, "run", return_value=subprocess.CompletedProcess([], 1, "", "private remote failure")) as run:
            with self.assertRaisesRegex(deploy.PreparationError, "host key is missing"): deploy.prepare(self.env, self.out)
        self.assertEqual(run.call_count, 1)
        self.assertEqual(run.call_args.args[0][0], "ssh-keygen")
        self.assertFalse(self.out.exists())

    def test_discovery_failure_does_not_leave_inventory_or_secret(self):
        del self.env["SENTINEL_SSH_KNOWN_HOSTS"]
        with patch.object(deploy.subprocess, "run", side_effect=subprocess.TimeoutExpired(["secret-command"], 15)):
            with self.assertRaises(deploy.PreparationError) as caught: deploy.prepare(self.env, self.out)
        self.assertNotIn("secret", str(caught.exception))
        self.assertFalse(self.out.exists())

    def test_main_output_never_contains_sensitive_material(self):
        output, errors = io.StringIO(), io.StringIO()
        with patch.dict(os.environ, self.env, clear=True), patch.object(deploy.sys, "argv", ["prepare", "--output-dir", str(self.out)]), patch.object(deploy.subprocess, "run", side_effect=self.success), contextlib.redirect_stdout(output), contextlib.redirect_stderr(errors):
            self.assertEqual(deploy.main(), 0)
        self.assertEqual(output.getvalue(), "Private sentinel inventory prepared for 2 host(s)\n")
        self.assertEqual(errors.getvalue(), "")

    def test_existing_directory_is_not_reused(self):
        self.out.mkdir()
        sentinel = self.out / "inventory.json"
        sentinel.write_text("do not replace")
        with self.assertRaises(FileExistsError): deploy.prepare(self.env, self.out)
        self.assertEqual(sentinel.read_text(), "do not replace")


if __name__ == "__main__":
    unittest.main()
