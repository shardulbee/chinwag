# Chinwag

Local speech-to-text for macOS: Parakeet Unified (live and batch) and Cohere Transcribe (batch) on Apple Metal,
through [transcribe.cpp](https://github.com/handy-computer/transcribe.cpp). One Go binary joins the tailnet as its
own node, `https://chinwag.li-werner.ts.net` (embedded tsnet, no Tailscale app needed), and also serves
`127.0.0.1:3212` on the Mac.

## Install

Requires Apple silicon, macOS 14+, Xcode command-line tools and Nix (for Go).

```sh
scripts/service install
```

This builds `dist/chinwag`, installs it to `~/.local/share/chinwag/service`, and runs it as the LaunchAgent
`com.shardul.chinwag.service`: it starts at login and restarts if it exits. Install also removes earlier installs
(the menu-bar app, its backup, the `tailscale serve` agent). On the first start the log prints a
`https://login.tailscale.com/…` URL; open it once to add the `chinwag` node, whose state then lives in
`~/.local/share/chinwag/tailnet`. Models live in `~/.local/share/chinwag/models`; missing ones download on start
(0.73 GB and 1.56 GB). Logs go to `~/.local/state/chinwag/service.log`.

```sh
scripts/service status
scripts/service uninstall
```

## API

OpenAI-compatible transcription for native apps and CLI clients.

```text
Base URL  https://chinwag.li-werner.ts.net/v1 (tailnet) or http://127.0.0.1:3212/v1 (the Mac)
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

No API key required. Use `not-needed` if your client requires one. Tailnet and loopback only, no HTTP authentication.

## Check

```sh
scripts/check
```

Runs gofmt, go vet and the Go tests. `chinwag -port 3229 -hostname ""` serves a second copy on loopback only.
