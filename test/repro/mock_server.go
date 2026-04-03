// mock_server.go — a minimal OpenAI-compatible server that simulates
// failure modes in tool call responses. Used to reproduce crush bugs
// without needing a real LLM backend.
//
// Usage:
//   go run mock_server.go -mode empty-args    # empty tool call arguments
//   go run mock_server.go -mode null-args     # null tool call arguments
//   go run mock_server.go -mode truncated     # truncated JSON in arguments
//   go run mock_server.go -mode valid         # valid tool call (for comparison)
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
)

func main() {
	mode := flag.String("mode", "empty-args", "failure mode: empty-args, null-args, truncated, valid")
	port := flag.Int("port", 9999, "port to listen on")
	flag.Parse()

	responses := map[string]string{
		"empty-args": `{
			"id": "chatcmpl-test",
			"object": "chat.completion",
			"choices": [{
				"index": 0,
				"finish_reason": "tool_calls",
				"message": {
					"role": "assistant",
					"content": null,
					"tool_calls": [{
						"id": "call_001",
						"type": "function",
						"function": {
							"name": "bash",
							"arguments": ""
						}
					}]
				}
			}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`,
		"null-args": `{
			"id": "chatcmpl-test",
			"object": "chat.completion",
			"choices": [{
				"index": 0,
				"finish_reason": "tool_calls",
				"message": {
					"role": "assistant",
					"content": null,
					"tool_calls": [{
						"id": "call_001",
						"type": "function",
						"function": {
							"name": "bash",
							"arguments": null
						}
					}]
				}
			}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`,
		"truncated": `{
			"id": "chatcmpl-test",
			"object": "chat.completion",
			"choices": [{
				"index": 0,
				"finish_reason": "tool_calls",
				"message": {
					"role": "assistant",
					"content": null,
					"tool_calls": [{
						"id": "call_001",
						"type": "function",
						"function": {
							"name": "bash",
							"arguments": "{\"command\": \"echo hel"
						}
					}]
				}
			}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`,
		"valid": `{
			"id": "chatcmpl-test",
			"object": "chat.completion",
			"choices": [{
				"index": 0,
				"finish_reason": "stop",
				"message": {
					"role": "assistant",
					"content": "Hello! How can I help you?",
					"tool_calls": null
				}
			}],
			"usage": {"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
		}`,
	}

	body, ok := responses[*mode]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown mode: %s\n", *mode)
		os.Exit(1)
	}

	// Validate the response is valid JSON
	var check json.RawMessage
	if err := json.Unmarshal([]byte(body), &check); err != nil {
		fmt.Fprintf(os.Stderr, "invalid response JSON for mode %s: %v\n", *mode, err)
		os.Exit(1)
	}

	requestCount := 0

	http.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		fmt.Fprintf(os.Stderr, "[%d] %s %s\n", requestCount, r.Method, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	})

	http.HandleFunc("/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		fmt.Fprintf(os.Stderr, "[%d] %s %s\n", requestCount, r.Method, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(body))
	})

	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
	})

	http.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"mock-model","object":"model"}]}`))
	})

	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	fmt.Fprintf(os.Stderr, "mock server starting on %s (mode: %s)\n", addr, *mode)
	if err := http.ListenAndServe(addr, nil); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}
