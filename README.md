# Chinwag

Local speech-to-text for macOS: Parakeet Unified (live and batch) and Cohere Transcribe (batch) on Apple Metal,
through [transcribe.cpp](https://github.com/handy-computer/transcribe.cpp). One Go binary joins the tailnet as its
own node, `https://chinwag.li-werner.ts.net` (embedded tsnet, no Tailscale app needed), and also serves
`127.0.0.1:3212` on the Mac.

## Install

`nix build` builds the binary (`packages.aarch64-darwin.default`, Apple silicon only) against transcribe.cpp's
released Metal libraries. Turbogadget runs it as a Home Manager launch agent declared in
[Homelab](https://github.com/shardulbee/homelab) (`machines/turbogadget/home.nix`): it starts at login, restarts if
it exits, and logs to `~/.local/state/chinwag/service.log`. On the first start the log prints a
`https://login.tailscale.com/…` URL; open it once to add the `chinwag` node, whose state then lives in
`~/.local/share/chinwag/tailnet`. Models live in `~/.local/share/chinwag/models`; missing ones download on start
(0.73 GB and 1.56 GB).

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

## Dictate

The model `dictate`, shown as Sharkey (live and batch), is polished text, shaped after [Function's API](https://functionvoice.ai/docs/api):
Cohere's transcript of the whole clip once it ends, then a cleanup by a language model (`-cleanup-url`, an OpenAI chat completions endpoint, by
default maitre's Fireworks route, and `-cleanup-model`). The cleanup fixes misheard terms, drops false starts, resolves
self-corrections and punctuates; it never answers what was said. A failed cleanup fails the request. It reads:

```text
context       what the speaker was reading, such as the last reply in a chat; its last 8 KB count
keyterms[]    names and terms to spell exactly as given
              batch: multipart fields. live: {"type":"session.update","context":…,"keyterms":[…]} before {"type":"end"}
```

What it corrects against and how it writes are saved here and changed for every app at once, as `{"text": …}`:

```text
GET, PUT /v1/vocabulary    terms, one a line, and known mishearings as "heard -> meant"; POST adds the lines it lacks
GET, PUT /v1/style         a note on how to write
GET /v1/dictations         the kept dictations, newest first (limit=10); /v1/dictations/<id>.wav is one's audio
GET /v1/openapi.json       these, for agents: Executor's Dictation app makes its tools from it
```

Live `dictate` sends no partials, only the final. Every dictation that had speech, on any model, is kept for
`-keep-days` (30) in `~/.local/share/chinwag/dictations` as `<time>.wav` and `<time>.json` (the transcript, the
returned text, the hints and timings): the clips a test set and a slower second opinion are made from.

No API key required. Use `not-needed` if your client requires one. Tailnet and loopback only, no HTTP authentication.

## Check

`nix build` runs the Go tests for the transcript cleaner and chunking. `nix run . -- -port 3229 -hostname ""`
serves a second copy on loopback only.
