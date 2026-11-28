"""Headless Inkling: upstream generation/protocol, local lifecycle overlay."""
import functools
import hashlib
import io
import json
import os
import sys
from pathlib import Path

from inkling_parser import parse_tool_call
from prepare import PATCHED
from protocol import MODEL, TRANSITIONS, validate


def main():
    from mlx_lm import server
    from mlx_lm.generate import TextStateMachine
    if hashlib.sha256(Path(server.__file__).read_bytes()).hexdigest() != PATCHED:
        raise SystemExit('Run prepare.py to apply the pinned lifecycle overlay first')
    if float(os.environ.get('INKLING_IDLE_SECONDS', '300')) <= 0:
        raise SystemExit('INKLING_IDLE_SECONDS must be positive')
    original_load = server.ModelProvider.load

    def load(self, *args, **kwargs):
        result = original_load(self, *args, **kwargs)
        tokenizer = self.tokenizer
        tokenizer._tool_call_start = '<|content_invoke_tool_json|>'
        tokenizer._tool_call_end = '<|end_message|>'
        tokenizer._tool_parser = lambda text, tools: parse_tool_call('tool<|content_invoke_tool_json|>' + text, tools)
        return result

    server.ModelProvider.load = load
    TextStateMachine.from_tokenizer = classmethod(lambda cls, tokenizer: cls(TRANSITIONS))

    class Handler(server.APIHandler):
        def reply(self, status, body):
            self.send_response(status)
            self.send_header('Content-Type', 'application/json')
            self.end_headers()
            self.wfile.write(json.dumps(body).encode())

        def authorized(self):
            key = os.environ.get('INKLING_API_KEY')
            return not key or self.headers.get('Authorization') == 'Bearer ' + key

        def do_GET(self):
            if self.path == '/health':
                return self.reply(200, {'ok': True})
            if not self.authorized():
                return self.reply(401, {'error': 'unauthorized'})
            if self.path == '/v1/models':
                return self.reply(200, {'object': 'list', 'data': [{'id': MODEL, 'object': 'model'}]})
            self.reply(404, {'error': 'not found'})

        def do_POST(self):
            if not self.authorized():
                return self.reply(401, {'error': 'unauthorized'})
            if self.path != '/v1/chat/completions':
                return self.reply(404, {'error': 'not found'})
            try:
                size = int(self.headers.get('Content-Length', '0'))
                if not 0 < size <= 8 * 1024 * 1024:
                    return self.reply(413, {'error': 'invalid body size'})
                body = validate(json.loads(self.rfile.read(size)))
            except (ValueError, TypeError) as error:
                return self.reply(400, {'error': str(error)})
            payload = json.dumps(body).encode()
            original = self.rfile
            self.rfile = io.BytesIO(payload)
            self.headers.replace_header('Content-Length', str(len(payload)))
            try:
                super().do_POST()
            finally:
                self.rfile = original

    server._run_http_server = functools.partial(server._run_http_server, handler_class=Handler)
    # No remote listener in the trial; tailnet exposure is a separate approval.
    sys.argv = ['inkling', '--model', MODEL, '--host', '127.0.0.1', '--port', os.environ.get('INKLING_PORT', '8001')]
    server.main()


if __name__ == '__main__':
    main()
