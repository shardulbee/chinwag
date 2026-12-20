package main

import _ "embed"

// openapi describes the settings an agent may change; Executor's Dictation app makes its tools from it.
//
//go:embed openapi.json
var openapi string
