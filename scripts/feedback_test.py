"""Synthetic SSH/operator bridge checks; no server or Telegram connections."""
import contextlib
import importlib.util
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import types
import unittest
from unittest.mock import patch
from urllib.error import HTTPError
from email.message import Message

spec = importlib.util.spec_from_file_location('feedback_bridge', Path(__file__).with_name('feedback.py'))
bridge = importlib.util.module_from_spec(spec)
spec.loader.exec_module(bridge)


class Output(io.StringIO):
    def __init__(self):
        super().__init__()
        self.buffer = io.BytesIO()


class FeedbackBridgeTest(unittest.TestCase):
    def local(self, arguments, stdout=b'{}', code=0):
        output, errors = Output(), Output()
        result = subprocess.CompletedProcess([], code, stdout, b'')
        with patch.object(sys, 'argv', ['feedback.py', '--host', 'root@synthetic', *arguments]), \
                patch.object(sys, 'stdout', output), patch.object(sys, 'stderr', errors), \
                patch.object(bridge.subprocess, 'run', return_value=result) as run:
            try:
                bridge.main()
            except SystemExit as exit:
                status = exit.code
            else:
                status = 0
        return status, output.buffer.getvalue(), run

    def remote(self, operation, data=b'{}', mime='application/json', error=None):
        output = Output()
        headers = Message()
        headers['Content-Type'] = mime
        response = io.BytesIO(data)
        response.headers = headers
        config = types.SimpleNamespace(read_text=lambda: 'MESH_FEEDBACK_TOKEN=synthetic-operator-key\nMESH_LUMI_DEVELOPER_TOKEN=synthetic-developer-key\n')
        with patch('pathlib.Path', return_value=config), patch('urllib.request.urlopen', return_value=response, side_effect=error) as request, \
                patch.object(sys, 'stdin', io.StringIO(json.dumps(operation))), patch.object(sys, 'stdout', output), \
                contextlib.redirect_stderr(io.StringIO()):
            try:
                exec(bridge.REMOTE, {})
            except SystemExit as exit:
                status = exit.code
            else:
                status = 0
        return status, output, request

    def test_inbox_uses_only_opted_in_source_and_cursor(self):
        status, output, request = self.remote(dict(action='telegram-inbox', after='23'), b'{"feedback":[],"next_cursor":"23"}')
        self.assertEqual(status, 0)
        sent = request.call_args.args[0]
        self.assertEqual(sent.full_url, 'http://127.0.0.1:8080/api/v1/admin/feedback?source=telegram_support&after=23')
        self.assertIsNone(sent.data)
        self.assertEqual(sent.get_header('X-mesh-admin'), 'synthetic-operator-key')
        self.assertEqual(json.loads(output.getvalue())['next_cursor'], '23')
        status, output, run = self.local(['telegram-inbox', '--after', '23'])
        self.assertEqual(status, 0)
        self.assertEqual(json.loads(run.call_args.kwargs['input']), dict(action='telegram-inbox', after='23'))
        self.assertEqual(run.call_args.args[0][-2], 'root@synthetic')
        self.assertIn('StrictHostKeyChecking=yes', run.call_args.args[0])

    def test_media_binary_private_exclusive_file(self):
        image = b'\x89PNG\r\n\x1a\n\0\xffsynthetic'
        status, output, request = self.remote(dict(action='telegram-media', id='a' * 64), image, 'image/png')
        self.assertEqual(status, 0)
        self.assertEqual(output.buffer.getvalue(), image)
        self.assertTrue(request.call_args.args[0].full_url.endswith('/feedback/telegram/media/' + 'a' * 64))
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'image.png'
            status, output, _ = self.local(['telegram-media', '--id', 'a' * 64, '--output', str(path)], image)
            self.assertEqual(status, 0)
            self.assertEqual(output, b'')
            self.assertEqual(path.read_bytes(), image)
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            with self.assertRaises(FileExistsError):
                self.local(['telegram-media', '--id', 'a' * 64, '--output', str(path)], b'replacement')
            self.assertEqual(path.read_bytes(), image)

    def test_invalid_selectors_do_not_start_ssh(self):
        for arguments in [ ['telegram-inbox', '--after', '-1'], ['telegram-inbox', '--after', '01'],
                           ['telegram-inbox', '--after', '9223372036854775808'],
                           ['telegram-media', '--id', '../private-chat', '--output', '/tmp/not-created'] ]:
            with self.subTest(arguments=arguments):
                status, _, run = self.local(arguments)
                self.assertEqual(status, 2)
                run.assert_not_called()

    def test_unauthorized_or_bad_media_never_writes_file(self):
        for data, mime in [(b'bad', 'image/png'), (b'\xff\xd8\xffx', 'text/html'),
                           (b'\x89PNG\r\n\x1a\n' + b'x' * (10 * 1024 * 1024), 'image/png')]:
            status, output, _ = self.remote(dict(action='telegram-media', id='a' * 64), data, mime)
            self.assertEqual(status, 1)
            self.assertEqual(output.buffer.getvalue(), b'')
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'image.png'
            status, _, _ = self.local(['telegram-media', '--id', 'a' * 64, '--output', str(path)], code=1)
            self.assertEqual(status, 1)
            self.assertFalse(path.exists())

    def test_operator_auth_denial_emits_no_data(self):
        for action in [dict(action='telegram-inbox', after='0'), dict(action='telegram-media', id='a' * 64)]:
            status, output, _ = self.remote(action, error=HTTPError('http://synthetic', 401, 'Denied', {}, None))
            self.assertEqual(status, 1)
            self.assertEqual(output.getvalue(), '')
            self.assertEqual(output.buffer.getvalue(), b'')

    def test_legacy_inbox_and_reply_routes_unchanged(self):
        for operation, suffix in [(dict(action='inbox'), '/feedback'),
                                   (dict(action='developer-inbox'), '/lumi/developer'),
                                   (dict(action='reply', reply=dict(reply='Owner approved')), '/feedback/reply')]:
            status, _, request = self.remote(operation)
            self.assertEqual(status, 0)
            self.assertTrue(request.call_args.args[0].full_url.endswith(suffix))
        status, output, run = self.local(['inbox'], b'{"feedback":[]}')
        self.assertEqual(status, 0)
        self.assertEqual(output, b'{"feedback":[]}')
        self.assertEqual(json.loads(run.call_args.kwargs['input']), dict(action='inbox'))


if __name__ == '__main__':
    unittest.main(verbosity=2)
