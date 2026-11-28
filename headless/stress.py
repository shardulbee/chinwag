"""Additional real-model queue, active-stream idle and LLM-crash checks."""
import concurrent.futures
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import time
import urllib.request
import wave

root = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(root/'tests/integration'))
from live import stream


def health():
    return json.load(urllib.request.urlopen('http://localhost:3220/healthz'))


def batch():
    audio = (root/'headless/medium.wav').read_bytes()
    body = b'--b\r\nContent-Disposition: form-data; name="file"; filename="a.wav"\r\nContent-Type: audio/wav\r\n\r\n'+audio+b'\r\n--b--\r\n'
    req = urllib.request.Request('http://localhost:3220/v1/audio/transcriptions', data=body, headers={'Content-Type': 'multipart/form-data; boundary=b'})
    with urllib.request.urlopen(req) as response:
        return json.load(response)['text']


def launch():
    env = dict(os.environ, DICTATION_MODELS=str(root/'models'), DICTATION_LIBRARY=str(root/'artifacts/transcribe-native-macos-arm64-metal/libtranscribe.dylib'))
    proc = subprocess.Popen([sys.executable, str(root/'headless/run.py')], env=env, stdout=log, stderr=log)
    start = time.monotonic()
    while True:
        assert proc.poll() is None and time.monotonic()-start < 60
        try:
            urllib.request.urlopen('http://localhost:8001/health').close()
            batch()
            break
        except OSError:
            time.sleep(.1)
    return proc


log = open(root/'headless/stress-service.log', 'a')
proc = None
try:
    proc = launch()
    with concurrent.futures.ThreadPoolExecutor(max_workers=10) as pool:
        jobs = [pool.submit(batch) for _ in range(8)]
        jobs += [pool.submit(stream, 'ws://localhost:3220/v1/live?model=parakeet-unified-en-0.6b', str(root/'headless/medium.wav')) for _ in range(2)]
        results = [job.result(timeout=60) for job in jobs]
    assert len(set(results[:8])) == 1
    assert all(result['finals'] == 1 and not result.get('error') for result in results[8:])
    print(json.dumps({'queued_8_batch_2_live': results}), flush=True)
    long = root/'headless/long.wav'
    with wave.open(str(long)) as audio:
        params, pcm = audio.getparams(), audio.readframes(audio.getnframes())
    active = root/'headless/active.wav'
    with wave.open(str(active), 'wb') as audio:
        audio.setparams(params); audio.writeframes(pcm*2)
    with concurrent.futures.ThreadPoolExecutor() as pool:
        job = pool.submit(stream, 'ws://localhost:3220/v1/live?model=parakeet-unified-en-0.6b', str(active))
        time.sleep(65)
        status = health()
        assert status['state'] == 'ready', status
        print(json.dumps({'live_active_at65s': status, 'result': job.result(timeout=30)}), flush=True)
    subprocess.run([sys.executable, str(root/'headless/smoke.py')], check=True)
    children = subprocess.check_output(['pgrep', '-P', str(proc.pid)], text=True).split()
    llm = next(pid for pid in children if '/inkling/server.py' in subprocess.check_output(['ps', '-p', pid, '-o', 'command='], text=True))
    start = time.monotonic(); os.kill(int(llm), signal.SIGKILL); proc.wait(timeout=20)
    print(json.dumps({'llm_crash_cleanup_seconds': time.monotonic()-start, 'exit': proc.returncode}), flush=True)
    proc = launch()
    subprocess.run([sys.executable, str(root/'headless/smoke.py')], check=True)
    print('PASS: queue, active-stream idle protection, LLM crash/manual restart', flush=True)
finally:
    if proc and proc.poll() is None:
        proc.terminate(); proc.wait(timeout=20)
    log.close()
