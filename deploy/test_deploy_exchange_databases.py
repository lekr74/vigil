import base64
import contextlib
import io
import tarfile
import unittest
from unittest.mock import patch

import deploy_exchange_databases as deploy
from deploy_exchange_peers import extract_files, FILES as PEER_FILES

SHA = 'a' * 40


def archive(files):
    output = io.BytesIO()
    with tarfile.open(fileobj=output, mode='w:gz') as tar:
        for name, body in files.items():
            entry = tarfile.TarInfo('root/' + name)
            entry.size = len(body)
            tar.addfile(entry, io.BytesIO(body))
    return output.getvalue()


def environment():
    return {'EXCHANGE_DATABASE_SCRIPTS_REF': SHA, 'EXCHANGE_DATABASE_DAG_NAME': 'DAG1',
            'EXCHANGE_SSH_USER': 'administrator', 'SSH_PRIVATE_KEY': 'test-key',
            'EXCHANGE_SSH_KNOWN_HOSTS': 'test-known', 'CI_API_V4_URL': 'https://git.test/api/v4',
            'CI_JOB_TOKEN': 'test-token', 'CI_COMMIT_BRANCH': 'main', 'CI_DEFAULT_BRANCH': 'main',
            'DEPLOY_EXCHANGE_DATABASES': 'true'}


class DeploymentTests(unittest.TestCase):
    def test_independent_source_allowlist_excludes_config_and_peer_scripts(self):
        files = {name: name.encode() for name in set(deploy.FILES) | set(PEER_FILES)}
        files['vigil-config.ps1'] = b'private-token'
        selected = extract_files(archive(files), deploy.FILES)
        self.assertEqual(set(selected), set(deploy.FILES))
        self.assertNotIn(b'private-token', b''.join(selected.values()))
        del files['Monitor-ExchangeDatabases.ps1']
        with self.assertRaises(deploy.DeployError):
            extract_files(archive(files), deploy.FILES)

    def test_explicit_dag_and_rollout_gate_before_network(self):
        for change in ({'EXCHANGE_DATABASE_DAG_NAME': ''}, {'EXCHANGE_DATABASE_DAG_NAME': 'DAG1;whoami'},
                       {'CI_COMMIT_BRANCH': 'feature'}, {'DEPLOY_EXCHANGE_DATABASES': 'false'}):
            with self.subTest(change=change), patch.object(deploy, 'GitLab') as api:
                with self.assertRaises(deploy.DeployError):
                    deploy.run(True, dict(environment(), **change))
                api.return_value.files.assert_not_called()
                api.return_value.require_main_ancestor.assert_not_called()

    def fake_remote(self, calls, fail_preflight=None, execution_result=0):
        def remote(host, user, key, known, code, data, route=None):
            calls.append((host, code, data))
            if code == deploy.PREFLIGHT:
                if host == fail_preflight:
                    raise deploy.DeployError('preflight failed')
                return {'Status': 'ready', 'Hostname': host}
            if code == deploy.APPLY:
                self.assertEqual(data['dag'], 'DAG1')
                self.assertEqual({f['name'] for f in data['files']}, set(deploy.FILES))
                for record in data['files']:
                    self.assertEqual(base64.b64decode(record['content']), record['name'].encode())
                return {'Status': 'installed', 'TaskName': 'Vigil-ExchangeDatabases', 'Hostname': host,
                        'ScriptPath': 'C:\\ProgramData\\Vigil\\database-collectors\\' + SHA + '\\Monitor-ExchangeDatabases.ps1',
                        'IntervalSeconds': 60, 'DagName': 'DAG1', 'ExecutionTimeLimitSeconds': 120, 'DeploymentStartedAt': '2026-09-15T10:00:00+00:00'}
            self.assertEqual(code, deploy.VERIFY)
            return {'Status': 'present', 'TaskState': 'Ready', 'LastTaskResult': execution_result,
                    'LastRunTime': '2026-09-15T10:01:00+00:00'}
        return remote

    def run_mock(self, apply, calls, **kwargs):
        with patch.object(deploy, 'GitLab') as api, patch.object(deploy, 'remote', self.fake_remote(calls, **kwargs)), contextlib.redirect_stdout(io.StringIO()):
            api.return_value.files.return_value = {name: name.encode() for name in deploy.FILES}
            deploy.run(apply, environment())
            api.return_value.files.assert_called_once_with(SHA, deploy.FILES)
            return api.return_value.require_main_ancestor.call_count

    def test_last_host_preflight_failure_never_installs_any_task(self):
        calls = []
        with self.assertRaises(deploy.DeployError):
            self.run_mock(True, calls, fail_preflight=deploy.HOSTS[-1])
        self.assertEqual(len(calls), 5)
        self.assertTrue(all(code == deploy.PREFLIGHT for _, code, _ in calls))

    def test_read_only_mode_and_successful_system_execution(self):
        calls = []
        self.assertEqual(self.run_mock(False, calls), 0)
        self.assertEqual([code for _, code, _ in calls], [deploy.PREFLIGHT] * 5)
        calls = []
        self.assertEqual(self.run_mock(True, calls), 6)
        self.assertEqual([code for _, code, _ in calls], [deploy.PREFLIGHT] * 5 + [deploy.APPLY] * 5 + [deploy.VERIFY] * 5)

    def test_failed_system_execution_is_not_deployment_success(self):
        with self.assertRaises(deploy.DeployError):
            self.run_mock(True, [], execution_result=1)


if __name__ == '__main__':
    unittest.main()
