#!/usr/bin/env python3
"""Real local model catalog/routing check; requires both verified GGUFs in MODEL_DIR."""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
from live import stream

root = Path(__file__).resolve().parents[2]
swift = root/'macos/Chinwag'
native = root/'artifacts/transcribe-native-macos-arm64-metal'
models = os.environ['MODEL_DIR']
ids = ['parakeet-unified-en-0.6b', 'cohere-transcribe-03-2026-Q4_K_M']
base = 'http://localhost:3219'


def get(path):
    return json.load(urllib.request.urlopen(base+path))


def batch(audio, query='', form=None):
    body = b'--b\r\nContent-Disposition: form-data; name="file"; filename="a.wav"\r\nContent-Type: audio/wav\r\n\r\n'+audio+b'\r\n'
    if form is not None:
        body += b'--b\r\nContent-Disposition: form-data; name="model"\r\n\r\n'+form.encode()+b'\r\n'
    body += b'--b--\r\n'
    req = urllib.request.Request(base+'/v1/audio/transcriptions'+query, data=body, headers={'Content-Type':'multipart/form-data; boundary=b'})
    try:
        with urllib.request.urlopen(req, timeout=180) as response:
            return response.status, json.load(response)
    except urllib.error.HTTPError as error:
        return error.code, json.load(error)


with tempfile.TemporaryDirectory(prefix='chinwag-model-api-') as tmp:
    tmp = Path(tmp)
    subprocess.run(['xcrun','clang','-O2','-c',str(swift/'Native/ChinwagNativeBridge.c'),'-o',str(tmp/'bridge.o')],check=True)
    subprocess.run(['xcrun','swiftc','-O','-parse-as-library','-import-objc-header',str(swift/'Native/Chinwag-Bridging-Header.h'),'-L',str(native),'-ltranscribe','-Xlinker','-rpath','-Xlinker',str(native),str(tmp/'bridge.o'),*[str(swift/f'{n}.swift') for n in ['AudioDecoder','NativeModel','TranscriptionEngine','TranscriptionHTTPServer']],str(root/'tests/integration/EngineHost.swift'),'-o',str(tmp/'host')],check=True)
    wav = tmp/'speech.wav'
    subprocess.run(['say','-r','180','-o',str(wav),'--data-format=LEI16@16000','This recording verifies local speech recognition.'],check=True)
    proc = subprocess.Popen([str(tmp/'host'),models,str(native),'-transcriptionModel',ids[1]],stdin=subprocess.PIPE)
    try:
        for _ in range(900):
            assert proc.poll() is None
            try:
                catalog = get('/v1/models')
                if all(m['state']=='ready' for m in catalog['data']):break
            except OSError:pass
            time.sleep(.1)
        else:raise AssertionError('both models not ready')
        print('CATALOG',json.dumps(catalog),flush=True)
        assert [m['id'] for m in catalog['data']]==ids
        assert catalog['data'][0]['default'] and not catalog['data'][1]['default']
        assert catalog['data'][0]['modes']==['live','batch'] and catalog['data'][1]['modes']==['batch']
        assert len(get('/v1/live/models')['data'])==1
        assert get('/healthz')['model']==ids[1], 'GUI preference set Cohere; API default must remain Parakeet'
        audio = wav.read_bytes()
        for query,form,expected in [('',None,200),('?model='+ids[0],None,200),('',ids[1],200),('?model='+ids[1],'whisper-1',200),('', 'whisper-1',200),('?model=unknown',ids[0],400),('', 'unknown',400),('?model=',None,400),('?model',None,400),('?model='+ids[0]+'&model='+ids[1],None,400)]:
            start=time.monotonic(); code,body=batch(audio,query,form)
            print('BATCH',query,form,code,round((time.monotonic()-start)*1000,2),json.dumps(body),flush=True)
            assert code==expected
            if code==200:assert 'recording' in body['text'].lower()
        print('LIVE',json.dumps(stream('ws://localhost:3219/v1/live?model='+ids[0],str(wav))),flush=True)
        unsupported=stream('ws://localhost:3219/v1/live?model='+ids[1],str(wav))
        print('LIVE_UNSUPPORTED',json.dumps(unsupported),flush=True)
        assert unsupported.get('error') and unsupported['finals']==0
        print('PASS local-only model API',flush=True)
    finally:
        proc.stdin.close(); proc.wait(timeout=30)
