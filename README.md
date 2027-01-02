![CI](https://github.com/manyashukla-1218/llm-gateway/actions/workflows/ci.yml/badge.svg)
![License](https://img.shields.io/badge/license-MIT-blue.svg)
![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8.svg)
![Status](https://img.shields.io/badge/status-early%20development-orange.svg)

# llm-gateway

A lightweight LLM gateway written in Go. It puts one authenticated HTTP API in front of several AI providers (Groq, Gemini, Ollama), rate-limits each user, and automatically falls back to the next provider when one fails.

> **Status:** early development. Features marked "Planned" are on the roadmap and are not implemented yet. The gateway has not been deployed or load-tested so far, and the rate limiter keeps its state in memory (it resets on restart and works for a single instance only).

## Table of contents

1. [Overview](#1-overview)
2. [Features](#2-features)
3. [Architecture](#3-architecture)
4. [Quick start](#4-quick-start)
5. [Configuration](#5-configuration)
6. [API reference](#6-api-reference)
7. [Middleware](#7-middleware)
8. [Fallback behavior](#8-fallback-behavior)
9. [Project structure](#9-project-structure)
10. [Development](#10-development)
11. [Design decisions](#11-design-decisions)
12. [Security notes](#12-security-notes)
13. [Limitations](#13-limitations)
14. [Roadmap](#14-roadmap)
15. [Contributing](#15-contributing)
16. [License](#16-license)

## 1. Overview

Applications that call LLM APIs run into the same problems again and again:

| Problem | What happens | What the gateway does |
|---|---|---|
| Vendor lock-in | Code is tied to one provider's API | One unified API; providers are swappable |
| Downtime | The provider fails and so does the app | Falls back to the next provider automatically |
| No protection | Anyone can burn your provider quota | API-key authentication and per-user rate limits |
| No visibility | Nobody knows who called what | One structured log line per request, with the user and duration |
| Cost blindness | Nobody knows who used how many tokens | Token usage is returned for every request (persistent tracking is planned) |
| Repeated questions | The same prompt is paid for twice | Per-user response cache (planned) |

## 2. Features

| Feature | Status |
|---|---|
| Health endpoint | Done |
| Provider interface and mock provider | Done |
| Groq, Gemini and Ollama providers | Done |
| Configuration from environment variables and `.env` | Done |
| Unified `POST /v1/chat` endpoint | Done |
| Fallback with a timeout per provider attempt | Done |
| Input validation and request size limit | Done |
| API-key authentication | Done |
| Per-user rate limiting (token bucket) | Done |
| Structured request logging with request IDs | Done |
| Streaming responses (Server-Sent Events) | Done |
| Usage, latency and cost tracking (SQLite) | Planned |
| Per-user response cache | Planned |
| Docker image and live deployment | Planned |
| Agent endpoint with tool calling | Planned |

## 3. Architecture

```mermaid
flowchart LR
    Client["Client"] --> Log["Logging"]
    Log --> Auth["API-key auth"]
    Auth --> Limit["Per-user rate limit"]
    Limit --> Handler["POST /v1/chat<br/>validation, size limit"]
    Handler --> Router["Router<br/>timeout per attempt, fallback"]
    Router --> Groq["Groq"]
    Router --> Gemini["Gemini"]
    Router --> Ollama["Ollama (local)"]
```

`GET /health` is public and only passes through the logging layer.

Every provider implements the same small interface, so the router does not know which AI it is talking to:

```go
type Provider interface {
    Name() string
    Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}
```

### Request lifecycle

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant M as Middleware
    participant H as Handler
    participant R as Router
    participant P1 as Groq
    participant P2 as Gemini

    C->>M: POST /v1/chat with Bearer key
    M->>M: Check API key, then rate limit
    alt key missing or invalid
        M-->>C: 401
    else limit exceeded
        M-->>C: 429 with Retry-After
    else allowed
        M->>H: Request with user in context
        H->>H: Validate JSON and messages
        H->>R: Chat(request)
        R->>P1: Call with timeout
        alt first provider fails
            P1-->>R: Error or timeout
            R->>P2: Call next provider
            P2-->>R: Answer
        else first provider succeeds
            P1-->>R: Answer
        end
        R-->>H: Answer and list of failed providers
        H-->>C: 200 JSON with provider and fallback info
    end
    M->>M: Log method, path, status, duration, user
```

## 4. Quick start

Requirements: Go 1.22 or newer (the exact version is in `go.mod`).

```bash
git clone https://github.com/manyashukla-1218/llm-gateway.git
cd llm-gateway
cp .env.example .env        # Windows: copy .env.example .env
```

Open `.env` and set:

1. At least one provider key (`GROQ_API_KEY` or `GEMINI_API_KEY`), or run Ollama locally.
2. `GATEWAY_API_KEYS`, the keys that clients must send to the gateway, in the form `name:key`.

Generate a strong gateway key:

```bash
openssl rand -hex 32
```

On Windows PowerShell:

```powershell
$b = New-Object byte[] 32; [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); "gw-" + [BitConverter]::ToString($b).Replace("-","").ToLower()
```

Example `.env` line:

```
GATEWAY_API_KEYS=alice:gw-0123456789abcdef
```

Start the server:

```bash
go run ./cmd/gateway
```

Check that it is running (no key needed):

```bash
curl http://localhost:8080/health
# {"status":"ok"}
```

Send a chat request:

```bash
curl -X POST http://localhost:8080/v1/chat \
  -H "Authorization: Bearer gw-0123456789abcdef" \
  -H "Content-Type: application/json" \
  -d '{"messages":[{"role":"user","content":"Say hello in one short sentence."}]}'
```

On Windows PowerShell:

```powershell
$h = @{ Authorization = "Bearer gw-0123456789abcdef" }
$body = @{ messages = @(@{ role = "user"; content = "Say hello in one short sentence." }) } | ConvertTo-Json -Depth 5
Invoke-RestMethod -Method Post -Uri http://localhost:8080/v1/chat -Headers $h -ContentType "application/json" -Body $body
```

To see the answer arrive piece by piece, add `"stream": true` (`-N` stops curl from buffering):

```bash
curl -N -X POST http://localhost:8080/v1/chat \
  -H "Authorization: Bearer gw-0123456789abcdef" \
  -H "Content-Type: application/json" \
  -d '{"messages":[{"role":"user","content":"Explain Go in 3 sentences."}],"stream":true}'
```

On Windows PowerShell, write the JSON body to a file and use `curl.exe`:

```powershell
$f = "$env:TEMP\body.json"
'{"messages":[{"role":"user","content":"Explain Go in 3 sentences."}],"stream":true}' | Out-File -Encoding ascii $f
curl.exe -N -X POST http://localhost:8080/v1/chat -H "Authorization: Bearer gw-0123456789abcdef" -H "Content-Type: application/json" --data-binary "@$f"
```

No cloud key is needed to try the gateway with a local model: install [Ollama](https://ollama.com), pull a model, and set `OLLAMA_MODEL` to its name.

## 5. Configuration

Settings are read from environment variables. A `.env` file in the working directory is loaded automatically if it exists.

| Variable | Description | Default |
|---|---|---|
| `PORT` | Server port | `8080` |
| `GATEWAY_API_KEYS` | Client keys as `name:key`, separated by commas | none (every `/v1/chat` request is rejected) |
| `RATE_LIMIT_PER_MINUTE` | Sustained requests per minute for each user | `20` |
| `RATE_LIMIT_BURST` | Requests a user may send at once before being limited | `5` |
| `GROQ_API_KEY` | Groq API key | none (provider is skipped) |
| `GROQ_MODEL` | Groq model name | `openai/gpt-oss-20b` |
| `GEMINI_API_KEY` | Gemini API key | none (provider is skipped) |
| `GEMINI_MODEL` | Gemini model name | `gemini-3.5-flash-lite` |
| `OLLAMA_URL` | Address of the local Ollama server | `http://localhost:11434` |
| `OLLAMA_MODEL` | Local model name | `tinyllama` |

Notes:

1. Providers are tried in this order: Groq, Gemini, Ollama.
2. A provider without an API key is skipped. Ollama is always added as the last option.
3. Invalid or non-positive numbers for the rate-limit settings fall back to the defaults.
4. Model names change often. If a provider answers with a 404 error, check its documentation for the current model name and update the setting.
5. Never commit `.env`. It is listed in `.gitignore`.

## 6. API reference

### GET /health

Public. Returns `200 OK`:

```json
{"status":"ok"}
```

### POST /v1/chat

Sends a conversation to the first available provider.

Headers:

| Header | Required | Description |
|---|---|---|
| `Authorization` | yes | `Bearer <gateway key>` |
| `Content-Type` | yes | `application/json` |

Request body:

| Field | Type | Required | Description |
|---|---|---|---|
| `messages` | array | yes | Conversation so far, at least one message |
| `messages[].role` | string | yes | `system`, `user` or `assistant` |
| `messages[].content` | string | yes | Message text, must not be empty |
| `model` | string | no | Overrides the configured model of the provider that answers |
| `stream` | boolean | no | `true` returns the answer as Server-Sent Events (see [Streaming](#streaming)) |

Example request body:

```json
{
  "messages": [
    { "role": "system", "content": "Answer briefly." },
    { "role": "user", "content": "What is Go?" }
  ]
}
```

Example response (values will differ):

```json
{
  "provider": "groq",
  "model": "openai/gpt-oss-20b",
  "content": "Go is a statically typed, compiled programming language.",
  "usage": { "input_tokens": 78, "output_tokens": 53 },
  "fallback": { "used": false, "failed": [] }
}
```

Response headers:

| Header | Description |
|---|---|
| `X-Provider` | Name of the provider that answered |
| `X-Request-ID` | Identifier of the request; the same value appears in the server log |

When the first provider fails, the next one answers and the response shows it:

```json
"fallback": { "used": true, "failed": ["groq"] }
```

Error responses:

| Status | When | Body |
|---|---|---|
| 400 | Invalid JSON, empty `messages`, unknown role, empty content, body larger than 1 MB | `{"error":"..."}` |
| 401 | Missing or invalid gateway key (response includes `WWW-Authenticate: Bearer`) | `{"error":"missing or invalid API key"}` |
| 405 | Wrong HTTP method | standard Go message |
| 429 | Rate limit exceeded (response includes `Retry-After` in seconds) | `{"error":"rate limit exceeded, retry later"}` |
| 502 | Every provider failed | `{"error":"all providers failed","tried":["groq","gemini","ollama"]}` |

Internal provider error details are written to the server log and are not sent to the client.

### Streaming

With `"stream": true` the answer is sent while the model writes it, as Server-Sent Events (`Content-Type: text/event-stream`).

| Event | Data | Meaning |
|---|---|---|
| default (no event name) | `{"delta":"text"}` | One piece of the answer |
| `done` | the same JSON as a normal response (provider, model, full content, usage, fallback) | The stream finished successfully |
| `error` | `{"error":"stream interrupted"}` | The provider failed after some text had already been sent |

Example output:

```
data: {"delta":"Go"}

data: {"delta":" is a"}

event: done
data: {"provider":"groq","model":"openai/gpt-oss-20b","content":"Go is a...","usage":{"input_tokens":80,"output_tokens":203},"fallback":{"used":false,"failed":[]}}
```

Rules:

1. Validation errors (400), authentication errors (401), rate limits (429) and a failure before the first piece (502) are answered with normal JSON errors.
2. The stream response has no `X-Provider` header, because the provider is only known at the end. Read it from the `done` event.
3. Fallback works until the first piece has been sent. After that, a provider failure ends the stream with an `error` event, because another provider cannot continue a half-written answer.

## 7. Middleware

Middleware wraps a handler: a request passes through each layer before it reaches the chat handler. The order is logging, authentication, rate limiting.

### Logging

One log line per request with the request ID, method, path, status code, duration in milliseconds and the authenticated user. Headers are never logged, so API keys cannot end up in the logs. Rejected requests (401, 429) are logged too.

### Authentication

1. The client sends `Authorization: Bearer <key>`.
2. The key is compared with every configured key in constant time, so the response time does not reveal how close a guess was.
3. Several users are supported: `GATEWAY_API_KEYS=alice:key-1,bob:key-2`.
4. If no keys are configured, every request to `/v1/chat` is rejected.

### Rate limiting

1. Every user has their own token bucket: the bucket holds up to `RATE_LIMIT_BURST` tokens and refills at `RATE_LIMIT_PER_MINUTE` tokens per minute.
2. Each request uses one token. When the bucket is empty the gateway answers `429` with a `Retry-After` header.
3. Limits are per user, so one heavy user does not block the others.
4. Rejected requests do not reach any provider, so they cost no provider quota.

## 8. Fallback behavior

1. Providers are tried one after another in the configured order.
2. Each attempt has its own timeout (60 seconds), so one slow provider cannot block the request forever.
3. If an attempt fails or times out, the next provider is tried and the failed provider is recorded.
4. If the client cancels the request, no further providers are called.
5. If every provider fails, the gateway answers with `502` and the list of providers it tried.
6. For streaming requests, falling back is only possible before the first piece of text has been sent (see [Streaming](#streaming)).

## 9. Project structure

```
llm-gateway/
├── cmd/
│   └── gateway/
│       └── main.go          # entry point: wires config, providers, router, middleware and routes
├── internal/
│   ├── config/              # settings from environment variables and .env
│   ├── middleware/          # logging, API-key auth, per-user rate limiting
│   ├── provider/            # Provider interface, Groq, Gemini, Ollama, Mock
│   ├── router/              # tries providers in order, timeout and fallback
│   └── server/              # HTTP handlers (chat endpoint)
├── .github/
│   ├── workflows/ci.yml     # formatting check, vet, build and tests
│   ├── ISSUE_TEMPLATE/      # bug report and feature request forms
│   ├── PULL_REQUEST_TEMPLATE.md
│   └── dependabot.yml       # weekly dependency updates
├── .env.example             # template for local settings
├── .gitattributes           # keeps LF line endings
├── CONTRIBUTING.md
├── SECURITY.md
├── LICENSE
└── README.md
```

## 10. Development

Run these before every push (CI runs the same checks):

```bash
gofmt -l .          # must print nothing
go vet ./...
go build ./...
go test ./... -v
```

Testing approach:

1. Provider clients are tested against a fake HTTP server (`httptest`), so tests need no API keys and no internet.
2. The router is tested with fake providers that can fail, be slow, or succeed.
3. The chat handler is tested with a fake chat backend, including a check that internal error details are never sent to the client.
4. The middleware tests cover valid and invalid keys, the rate-limit burst and `Retry-After`, per-user buckets, and a check that API keys never appear in the logs.
5. Tests are table-driven where several cases share the same logic.

Workflow: every change starts as an issue, is developed on a branch, and is merged through a pull request after CI passes. See [CONTRIBUTING.md](CONTRIBUTING.md).

## 11. Design decisions

1. **Provider interface.** Each AI backend is a small type with two methods. Adding a new provider means adding one file; nothing else changes.
2. **Adapter per provider.** Each provider has a different request and response format (roles, system messages, token fields). The differences are handled inside the provider, so clients always see one format.
3. **Router separate from HTTP.** Fallback logic lives in its own package and is tested without a running server.
4. **Small interfaces at the edges.** The chat handler depends on a tiny `Chatter` interface instead of the concrete router, which makes it easy to test.
5. **Timeout per attempt.** Each provider gets its own deadline through `context`.
6. **Middleware as plain functions.** Each middleware has the shape `func(http.Handler) http.Handler` and they are combined with a small `Chain` helper. No framework is needed.
7. **Constant-time key comparison.** Authentication compares keys without leaking timing information.
8. **Authenticate before rate limiting.** The limit is per user, so the user must be known first; unauthenticated requests never create limiter state.
9. **Standard library first.** HTTP routing, JSON, logging (`log/slog`) and tests use the standard library. External dependencies are `godotenv` and `golang.org/x/time/rate`.
10. **Errors stay private.** Provider error details go to the log; clients get a short, safe message.
11. **Streaming with a callback.** A provider calls a small `emit` function for every piece of text. The router wraps it to know whether anything was sent, which decides whether a fallback is still possible.
12. **Response headers are written late when streaming.** They are sent only when the first piece arrives, so an early failure can still be answered with a proper JSON error.

## 12. Security notes

1. Provider keys and gateway keys are read from the environment and kept in `.env`, which is git-ignored. Rotate a key immediately if it was ever committed, pasted or shown in a screenshot.
2. Gateway keys are long random strings. Generate them with a secure random source, and give each user or application its own key.
3. Keys are compared in constant time and never written to logs.
4. The request body is limited to 1 MB and every message is validated before any provider is called.
5. Failed authentication does not reveal whether the key or the header was wrong.
6. Use HTTPS when the gateway is reachable from the internet. Put it behind a reverse proxy or a host that terminates TLS.
7. To report a vulnerability, follow [SECURITY.md](SECURITY.md).

## 13. Limitations

1. The rate limiter is in memory: its state is lost on restart, and it is not shared between several instances.
2. Gateway keys are configured in the environment; there is no key management API.
3. There is no persistence yet, so usage is returned per request but not stored.
4. The HTTP client of Groq and Gemini has a 30 second limit and the router allows 60 seconds per attempt, so very long streamed answers can be cut off.
5. Streaming needs every proxy in front of the gateway to pass events through without buffering.

## 14. Roadmap

- [x] Project setup, health endpoint and CI
- [x] Open-source setup (license, templates, Dependabot)
- [x] Provider interface and mock provider
- [x] Configuration loader
- [x] Groq, Gemini and Ollama providers
- [x] `POST /v1/chat` with fallback
- [x] Request logging, API-key authentication and per-user rate limiting
- [x] Streaming responses (SSE)
- [ ] SQLite: usage, latency and cost tracking, `GET /v1/usage`
- [ ] Per-user response cache
- [ ] Load test and published benchmark numbers
- [ ] Graceful shutdown, Dockerfile and live deployment
- [ ] Agent endpoint with tool calling
- [ ] Circuit breaker and load balancing between providers

### Benchmarks

Not measured yet. Numbers will be added after the load test, for example the share of requests that still succeed when the primary provider is down, and the tokens saved by the cache.

## 15. Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md), pick or open an issue, and send a pull request.

## 16. License

Released under the [MIT License](LICENSE).
