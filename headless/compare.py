"""Mac-only isolated acceptance measurements; does not manage production."""
import concurrent.futures
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import time
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / 'tests/integration'))
from live import stream


def emit(name, value):
    print(json.dumps({'test': name, 'value': value}), flush=True)


def health(port):
    return json.load(urllib.request.urlopen(f'http://localhost:{port}/healthz'))


def rss():
    return [l.strip() for l in subprocess.check_output(['ps', '-axo', 'pid,ppid,rss,command'], text=True).splitlines() if '/headless/' in l or '/bin/dictation-host' in l]


def batch(port, wav):
    data = b'--trial\r\nContent-Disposition: form-data; name="file"; filename="speech.wav"\r\nContent-Type: audio/wav\r\n\r\n' + wav.read_bytes() + b'\r\n--trial--\r\n'
    request = urllib.request.Request(f'http://localhost:{port}/v1/audio/transcriptions', data=data, headers={'Content-Type': 'multipart/form-data; boundary=trial'})
    start = time.monotonic()
    try:
        with urllib.request.urlopen(request, timeout=120) as response:
            return {'ms': round((time.monotonic()-start)*1000, 2), 'status': response.status, 'text': json.load(response)['text']}
    except urllib.error.HTTPError as error:
        return {'ms': round((time.monotonic()-start)*1000, 2), 'status': error.code}


def warm(wav):
    start = time.monotonic()
    cold = batch(3220, wav)
    while health(3220)['state'] != 'ready':
        assert time.monotonic() - start < 90
        time.sleep(.1)
    emit('cold_load', {'first': cold, 'ready_seconds': time.monotonic()-start})


def llm():
    payload = {'model': 'mlx-community/Inkling-2-Mini-4bit', 'messages': [{'role': 'user', 'content': 'Count from 1 to 60.'}], 'stream': True, 'max_tokens': 300}
    request = urllib.request.Request('http://localhost:8001/v1/chat/completions', data=json.dumps(payload).encode(), headers={'Content-Type': 'application/json'})
    start = time.monotonic()
    with urllib.request.urlopen(request, timeout=180) as response:
        result = response.read()
    assert b'[DONE]' in result
    return {'seconds': time.monotonic()-start, 'bytes': len(result)}


def launch():
    env = dict(os.environ, DICTATION_MODELS=str(ROOT/'models'), DICTATION_LIBRARY=str(ROOT/'artifacts/transcribe-native-macos-arm64-metal/libtranscribe.dylib'))
    proc = subprocess.Popen([sys.executable, str(ROOT/'headless/run.py')], env=env, stdout=log, stderr=log)
    start = time.monotonic()
    while True:
        assert proc.poll() is None
        try:
            health(3220)
            urllib.request.urlopen('http://localhost:8001/health').close()
            break
        except OSError:
            assert time.monotonic()-start < 30
            time.sleep(.1)
    emit('startup_seconds', time.monotonic()-start)
    return proc


log = open(ROOT/'headless/compare-service.log', 'a')
proc = None
try:
    wavs = []
    for name, sentence in [('short', 'The quick brown fox jumps over the lazy dog.'), ('medium', 'This recording checks local speech recognition. The model stays loaded and the application responds without sending audio to the cloud.'), ('long', 'We are testing concurrent local speech recognition while a language model runs on the same computer. Please preserve the punctuation and all the important details. ' * 4)]:
        wav = ROOT/'headless'/f'{name}.wav'
        subprocess.run(['say', '-r', '180', '-o', str(wav), '--data-format=LEI16@16000', sentence], check=True)
        wavs.append(wav)
    proc = launch()
    emit('initial_health', health(3220))
    emit('initial_rss', rss())
    warm(wavs[0])
    for wav in wavs:
        for n in range(3):
            baseline = batch(3212, wav); trial = batch(3220, wav)
            emit('batch', {'fixture': wav.stem, 'run': n, 'baseline': baseline, 'trial': trial})
            emit('batch_identical', baseline['text'] == trial['text'])
        for n in range(2):
            baseline = stream('ws://localhost:3212/v1/live?model=parakeet-unified-en-0.6b', str(wav))
            trial = stream('ws://localhost:3220/v1/live?model=parakeet-unified-en-0.6b', str(wav))
            emit('live', {'fixture': wav.stem, 'run': n, 'baseline': baseline, 'trial': trial})
            emit('live_identical', baseline['text'] == trial['text'])
            assert trial['finals'] == 1
    with concurrent.futures.ThreadPoolExecutor() as pool:
        future = pool.submit(llm)
        # Dictation overlaps cold LLM load and generation.
        for n in range(3):
            emit('concurrent_batch', batch(3220, wavs[1]))
            emit('concurrent_live', stream('ws://localhost:3220/v1/live?model=parakeet-unified-en-0.6b', str(wavs[0])))
        emit('concurrent_llm', future.result())
    emit('loaded_rss', rss())
    time.sleep(75)
    emit('idle_health', health(3220)); emit('idle_rss', rss())
    assert health(3220)['state'] == 'idle'
    warm(wavs[0]); emit('reload_batch', batch(3220, wavs[0]))
    start = time.monotonic(); proc.terminate(); proc.wait(timeout=20)
    emit('graceful_stop', {'seconds': time.monotonic()-start, 'status': proc.returncode})
    proc = launch(); warm(wavs[0]); emit('restart_batch', batch(3220, wavs[0]))
    child = health(3220)['pid']; start = time.monotonic(); os.kill(child, signal.SIGKILL)
    proc.wait(timeout=20)
    emit('crash_cleanup', {'seconds': time.monotonic()-start, 'launcher_status': proc.returncode})
    # Emulates KeepAlive restart; actual launchd recovery remains pending PR approval.
    proc = launch(); warm(wavs[0]); emit('post_crash_restart_batch', batch(3220, wavs[0]))
    emit('completed', 'transport/lifecycle assertions passed; inspect text equality separately')
finally:
    if proc and proc.poll() is None:
        proc.terminate(); proc.wait(timeout=20)
    log.close()
