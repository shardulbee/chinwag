# Chinwag

Local speech-to-text for macOS: Parakeet Unified (live and batch) and Cohere Transcribe (batch) on Apple Metal,
served on `127.0.0.1:3212` by a background service. No menu bar, no microphone, no UI.

## Install

Requires Apple silicon, macOS 14+, and Xcode command-line tools.

```sh
scripts/service install
```

This builds `dist/chinwag`, installs it to `~/.local/share/chinwag/service`, and runs it as the LaunchAgent
`com.shardul.chinwag.service`: it starts at login and restarts if it exits. A second LaunchAgent,
`com.shardul.chinwag.tailnet`, keeps `tailscale serve --https=8444 http://127.0.0.1:3212` running in the
foreground, so the tailnet address maitre uses comes back by itself when Tailscale restarts or updates. Install also removes
the old menu-bar app, its LaunchAgent and the `~/.local/state/chinwag-pre-27eda39` backup. Models live in
`~/.local/share/chinwag/models`; missing ones download on start (0.73 GB and 1.56 GB), and files already there are
kept. Logs go to `~/.local/state/chinwag/service.log`.

```sh
scripts/service status
scripts/service uninstall
```

## API

OpenAI-compatible transcription for native apps and CLI clients.

```text
Base URL  http://127.0.0.1:3212/v1
POST      /audio/transcriptions
Model     parakeet-unified-en-0.6b (default), cohere-transcribe-03-2026-Q4_K_M
```

`GET /v1/models` returns `{object:"list",data:[{id,name,modes,default,state}]}`.
Parakeet supports `live` and `batch`; Cohere supports `batch` only. The default
is Parakeet. Batch selection
is `?model=<id>` then multipart `model` then the default. Unknown, empty and duplicate
query selectors return400. `whisper-1` is a legacy batch alias for Parakeet, not a
separate catalog entry. During startup a model may be `loading` and return503;
retry when its catalog state becomes `ready`. Both catalogs allow browser reads;
batch uploads remain native/CLI only.

Live streaming, also for browser clients:

```text
GET  /v1/live/models          {"data":[{"id":"parakeet-unified-en-0.6b","state":"ready","default":true}]}
WS   /v1/live?model=<id>      send binary 16 kHz mono PCM16 LE frames, then {"type":"end"}
                              receive {"type":"partial","text":…}, one {"type":"final","text":…} then close,
                              or {"type":"error","message":…}
```

Finals drop fillers (um, uh, er, ah, hmm) and immediate repeats ("the the"), keeping the model's punctuation.

No API key required. Use `not-needed` if your client requires one. Loopback only, no HTTP authentication. Keep it private.

## Check

```sh
scripts/check
```

With both verified model files in `MODEL_DIR`, `python3 tests/integration/models.py`
tests the unified catalog, both batch models, routing errors and live capabilities.
With the model installed, `python3 tests/integration/run.py` tests real Metal transcription, concurrent live streams, and warm API latency. `python3 tests/integration/live.py <ws-url> <wav>` measures real-time end-to-final latency.
