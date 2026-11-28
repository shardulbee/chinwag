# Phase 2 headless trial — not production

One launcher supervises two native-language workers: existing Swift dictation on
127.0.0.1:3220 and pinned Python MLX Inkling on 127.0.0.1:8001. No GUI, mic,
AppKit, proxy, Serve configuration or production installer. One OS process is
not reasonable without embedding Python/MLX into Swift. This is the simple
alternative, not a production migration.

Build with `NATIVE_DIR=/absolute/native/directory bash headless/build` on Apple
silicon. `scripts/fetch-native` obtains the pinned native library if necessary.
Use an existing verified model directory (including SHA256 marker). Never call
`scripts/service` or `scripts/build-app` for this experiment.

Set `DICTATION_MODELS` (directory), `DICTATION_LIBRARY` (libtranscribe.dylib),
optionally `DICTATION_PORT` and `INKLING_PORT`, and execute `headless/run.py`
with Python containing the pinned prepared dependencies in `inkling/`. The Mac
trial reuses `/Users/choux/inkling-trial/.venv/bin/python` **read-only** and its
existing Hugging Face cache. `inkling/` is copied from maitre local-inference;
its parser retains its MIT license. Copied source revision:
`16b178de019882877d80e60f39648e693400b13c` (only local change: configurable
INKLING_PORT, default8001). Do not run prepare.py against production.

Both model owners use 60s idle unload. Swift lazy-load requests return 503 while
loading (retry after healthz becomes ready); health polls never load the model.
Idle unload protects queued work and complete live-session lifetime, including
before the first audio frame. GUI eager-load behaviour is the default unchanged.

The sample plist uses only experimental paths and ports. Bootstrap manually only
after checking those paths. It deliberately has no Aqua restriction. One worker
exit terminates its sibling and exits the launcher with failure; launchd KeepAlive
is responsible for restarting the unit. Graceful termination has a 15s bound.
This VM's choux user-domain bootstrap failed with error 5; the plist has NOT been
validated as a working logged-out service. A boot daemon would require an admin
installation with UserName choux, outside this non-admin SSH scope.

Run existing `tests/engine/run.sh`, `tests/http/run.sh`, `headless/compare.py`,
`headless/stress.py` and `headless/probe.py` on Mac. Authorized trial weights are
verified under `/Users/choux/chinwag-phase2/models`. Comparison explicitly selects
Parakeet: deployed production currently defaults live to Gemini, which this
local-only service intentionally does not implement.
No production swap is authorized by this branch.
