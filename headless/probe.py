"""Isolated LLM cancellation/idle memory probe, macOS stdlib only."""
import json
import subprocess
import time
import urllib.request


def memory():
    lines = subprocess.check_output(['ps', '-axo', 'pid,rss,command'], text=True).splitlines()
    return [line.strip() for line in lines if '/headless/inkling/server.py' in line or '/bin/dictation-host' in line]


print('loaded_rss_KiB', memory(), flush=True)
payload = {'model': 'mlx-community/Inkling-2-Mini-4bit', 'messages': [{'role': 'user', 'content': 'Count from 1 to 1000.'}], 'stream': True, 'max_tokens': 1024}
request = urllib.request.Request('http://127.0.0.1:8001/v1/chat/completions', data=json.dumps(payload).encode(), headers={'Content-Type': 'application/json'})
start = time.monotonic()
with urllib.request.urlopen(request, timeout=60) as response:
    while True:
        line = response.readline()
        assert line, 'stream ended before data'
        if line.startswith(b'data: '):
            break
print('client_disconnect_seconds', time.monotonic() - start, flush=True)
# First request after a disconnect must still complete.
payload.update(stream=False, max_tokens=64, messages=[{'role': 'user', 'content': 'Reply only: ready'}])
request = urllib.request.Request('http://127.0.0.1:8001/v1/chat/completions', data=json.dumps(payload).encode(), headers={'Content-Type': 'application/json'})
start = time.monotonic()
with urllib.request.urlopen(request, timeout=60) as response:
    print('post_cancel', response.status, response.read().decode(), flush=True)
print('post_cancel_seconds', time.monotonic() - start, flush=True)
# This is a lifecycle measurement, not waiting on CI.
time.sleep(75)
print('idle_75s_rss_KiB', memory(), flush=True)
