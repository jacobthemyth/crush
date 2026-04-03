# Crush Session Corruption Reproduction Cases

These reproduce bugs where crush sessions become unrecoverable due to
malformed tool call responses from OpenAI-compatible backends (e.g.,
llama-server with local models).

## Prerequisites

- crush (any recent version, tested on v0.55.0)
- Go (to run the mock server)

## Setup

Start the mock server in one terminal:

```bash
cd test/repro
go run mock_server.go -mode empty-args
```

Create a `crush.json` in your test directory:

```json
{
  "providers": {
    "mock": {
      "name": "mock",
      "base_url": "http://127.0.0.1:9999",
      "type": "openai",
      "models": [{"name": "mock", "id": "mock-model", "context_window": 4096, "default_max_tokens": 1000}]
    }
  }
}
```

## Case 1: Empty tool call arguments → session death

**Bug:** When the backend returns a tool call with empty `arguments` string,
crush stores the malformed tool call in the session database. On subsequent
requests (including `--continue`), crush sends this malformed history to the
backend, which rejects it with 500. The session becomes permanently
unrecoverable.

**Reproduce:**

```bash
# Terminal 1: start mock server that returns empty tool call arguments
go run mock_server.go -mode empty-args

# Terminal 2: start crush pointing at mock server
crush --yolo

# Type anything, e.g. "hello"
# crush will try to execute the tool call with empty arguments
# → ERROR: missing required parameters or similar
# Type "continue" or anything else
# → 500 loop: backend rejects the request because conversation history
#   contains the malformed tool call
# Session is now permanently broken — --continue will hit the same 500
```

**Expected:** crush should not store malformed tool calls in session history,
or should be able to recover from them on `--continue`.

**Root cause:** The backend (llama-server) returns `"arguments": ""` in the
tool call. crush stores this verbatim. On the next request, it sends the
conversation history including this malformed tool call. The backend's JSON
parser fails on the empty string, returning 500. crush retries with the
same history, creating an infinite 500 loop.

This affects llama.cpp backends specifically — see:
- ggml-org/llama.cpp#20650
- ggml-org/llama.cpp#16710
- ggml-org/llama.cpp#15755

## Case 2: job_output blocks forever on completed/dead jobs

**Bug:** `job_output` with `wait: true` calls `WaitContext(ctx)` with no
timeout. If the background job's process has exited but the `done` channel
wasn't properly signaled (e.g., due to pipe fd inheritance), crush hangs
indefinitely at "Waiting for tool response..." with no way to recover
except killing the process.

**Reproduce:**

```bash
crush --yolo

# Ask crush to run a background job:
#   "run this in background: echo hello && sleep 2 && echo done"
# It will start the job and call job_output to check on it
# This works fine normally.

# Now start a long-running background job:
#   "run in background: python3 -c 'import time; time.sleep(3600)'"
# crush starts the job, then calls job_output with wait:true
# → Hangs at "Waiting for tool response..." for up to an hour
# No timeout, no way to cancel except Ctrl+C which may corrupt the session
```

**Expected:** `job_output` should have a configurable timeout (e.g., 60s)
and return the current output with a "still running" status when the timeout
is reached.

**Fix location:** `internal/agent/tools/job_output.go:48-49`

```go
// Before (blocks forever):
bgShell.WaitContext(ctx)

// After (timeout after 60s):
timeoutCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
defer cancel()
bgShell.WaitContext(timeoutCtx)
```

## Case 3: --continue with stale background job references

**Bug:** When crush restarts with `--continue`, background jobs from the
previous session are gone (in-memory only), but the conversation history
still contains messages about them. The model sees "Background shell started
with ID: 010" and calls `job_output("010")` which correctly returns
"background shell not found". However, the model often retries or calls
`job_output` again, and if the tool execution itself hangs (Case 2), the
session is stuck.

**Reproduce:**

```bash
# Session 1:
crush --yolo
# Start a background job: "run in background: sleep 3600"
# Wait for it to start
# Kill crush (Ctrl+C)

# Session 2:
crush --yolo --continue
# Type "continue" or "what were you doing?"
# Model sees the background job in history and calls job_output
# → "background shell not found" error, but model may retry
```

**Expected:** On `--continue`, crush should detect stale background job
references and inject synthetic error results before the model sees the
history. PR #1925 (`recover` branch) partially addresses this.

## Related PRs

- charmbracelet/crush#1925 — `recover` branch (approved, not merged, 2.5 months old)
- charmbracelet/crush#537 — `handle-broken-sessions` (closed, superseded by #1925)
- charmbracelet/crush#1691 — job_kill hangs
- charmbracelet/crush#2490 — Failed to kill process
