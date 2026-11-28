"""One launchd service, two language-native workers; any worker exit restarts both."""
import os
from pathlib import Path
import signal
import subprocess
import sys
import time

root = Path(__file__).resolve().parent
children = []
stop = False


def stopping(*_):
    global stop
    stop = True


for sig in (signal.SIGINT, signal.SIGTERM):
    signal.signal(sig, stopping)
try:
    env = dict(os.environ, INKLING_IDLE_SECONDS='60')
    children.append(subprocess.Popen([str(root / 'bin/dictation-host'),
                                     os.environ['DICTATION_MODELS'], os.environ['DICTATION_LIBRARY']], env=env))
    children.append(subprocess.Popen([sys.executable, str(root / 'inkling/server.py')], env=env))
    while not stop and all(child.poll() is None for child in children):
        time.sleep(0.2)
finally:
    for child in children:
        if child.poll() is None:
            child.terminate()
    for child in children:
        try:
            child.wait(timeout=15)
        except subprocess.TimeoutExpired:
            child.kill()
            child.wait()
if not stop:
    sys.exit(1)
