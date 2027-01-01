![CI](https://github.com/manyashukla-1218/llm-gateway/actions/workflows/ci.yml/badge.svg)
![License](https://img.shields.io/badge/license-MIT-blue.svg)
![Go](https://img.shields.io/badge/Go-1.27%2B-00ADD8.svg)
![Status](https://img.shields.io/badge/status-early%20development-orange.svg)

# llm-gateway

A lightweight LLM gateway written in Go. It puts one HTTP API in front of several AI providers (Groq, Gemini, Ollama) and automatically falls back to the next provider when one fails.

> **Status:** early development. Features marked "Planned" are on the roadmap and are not implemented yet. The gateway has no authentication or rate limiting so far, so do not expose it to the public internet yet.

## Table of contents

1. [Overview](#1-overview)
2. [Features](#2-features)
3. [Architecture](#3-architecture)
4. [Quick start](#4-quick-start)
5. [Configuration](#5-configuration)
6. [API reference](#6-api-reference)
7. [Fallback behavior](#7-fallback-behavior)
8. [Project structure](#8-project-structure)
9. [Development](#9-development)
10. [Design decisions](#10-design-decisions)
11. [Security notes](#11-security-notes)
12. [Roadmap](#12-roadmap)
13. [Contributing](#13-contributing)
14. [License](#14-license)

## 1. Overview

Applications that call LLM APIs run into the same problems again and again:

| Problem            | What happens                           | What the gateway does                                                      |
| ------------------ | -------------------------------------- | -------------------------------------------------------------------------- |
| Vendor lock-in     | Code is tied to one provider's API     | One unified API; providers are swappable                                   |
| Downtime           | The provider fails and so does the app | Falls back to the next provider automatically                              |
| Cost blindness     | Nobody knows who used how many tokens  | Token usage is returned for every request (persistent tracking is planned) |
| No protection      | Anyone can burn your quota             | API keys and per-user rate limits (planned)                                |
| Repeated questions | The same prompt is paid for twice      | Per-user response cache (planned)                                          |

## 2. Features

| Feature                                             | Status  |
| --------------------------------------------------- | ------- |
| Health endpoint                                     | Done    |
| Provider interface and mock provider                | Done    |
| Groq, Gemini and Ollama providers                   | Done    |
| Configuration from environment variables and `.env` | Done    |
| Unified `POST /v1/chat` endpoint                    | Done    |
| Fallback with a timeout per provider attempt        | Done    |
| Input validation and request size limit             | Done    |
| Streaming responses (SSE)                           | Planned |
| API-key authentication                              | Planned |
| Per-user rate limiting                              | Planned |
| Request logging middleware                          | Planned |
| Usage, latency and cost tracking (SQLite)           | Planned |
| Per-user response cache                             | Planned |
| Docker image and live deployment                    | Planned |
| Agent endpoint with tool calling                    | Planned |

## 3. Architecture

```mermaid
flowchart LR
    Client["Client"] --> Handler["POST /v1/chat<br/>validation, size limit"]
    Handler --> Router["Router<br/>timeout per attempt, fallback"]
    Router --> Groq["Groq"]
    Router --> Gemini["Gemini"]
    Router --> Ollama["Ollama (local)"]
```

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
    participant H as Handler
    participant R as Router
    participant P1 as Groq
    participant P2 as Gemini

    C->>H: POST /v1/chat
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
```

## 4. Quick start

Requirements: Go 1.22 or newer (the exact version is in `go.mod`).

```bash
git clone https://github.com/manyashukla-1218/llm-gateway.git
cd llm-gateway
cp .env.example .env        # Windows: copy .env.example .env
```

Open `.env` and add at least one API key (see [Configuration](#5-configuration)). Then start the server:

```bash
go run ./cmd/gateway
```

Check that it is running:

```bash
curl http://localhost:8080/health
# {"status":"ok"}
```

Send a chat request:

```bash
curl -X POST http://localhost:8080/v1/chat \
  -H "Content-Type: application/json" \
  -d '{"messages":[{"role":"user","content":"Say hello in one short sentence."}]}'
```

On Windows PowerShell:

```powershell
$body = @{ messages = @(@{ role = "user"; content = "Say hello in one short sentence." }) } | ConvertTo-Json -Depth 5
Invoke-RestMethod -Method Post -Uri http://localhost:8080/v1/chat -ContentType "application/json" -Body $body
```

No API key is needed to try the gateway with a local model: install [Ollama](https://ollama.com), pull a model, and set `OLLAMA_MODEL` to its name.

## 5. Configuration

Settings are read from environment variables. A `.env` file in the working directory is loaded automatically if it exists.

| Variable         | Description                        | Default                    |
| ---------------- | ---------------------------------- | -------------------------- |
| `PORT`           | Server port                        | `8080`                     |
| `GROQ_API_KEY`   | Groq API key                       | none (provider is skipped) |
| `GROQ_MODEL`     | Groq model name                    | `openai/gpt-oss-20b`       |
| `GEMINI_API_KEY` | Gemini API key                     | none (provider is skipped) |
| `GEMINI_MODEL`   | Gemini model name                  | `gemini-3.5-flash-lite`    |
| `OLLAMA_URL`     | Address of the local Ollama server | `http://localhost:11434`   |
| `OLLAMA_MODEL`   | Local model name                   | `tinyllama`                |

Notes:

1. Providers are tried in this order: Groq, Gemini, Ollama.
2. A provider without an API key is skipped. Ollama is always added as the last option.
3. Model names change often. If a provider answers with a 404 error, check its documentation for the current model name and update the setting.
4. Never commit `.env`. It is listed in `.gitignore`.

## 6. API reference

### GET /health

Returns `200 OK`:

```json
{ "status": "ok" }
```

### POST /v1/chat

Sends a conversation to the first available provider.

Request body:

| Field                | Type   | Required | Description                                                 |
| -------------------- | ------ | -------- | ----------------------------------------------------------- |
| `messages`           | array  | yes      | Conversation so far, at least one message                   |
| `messages[].role`    | string | yes      | `system`, `user` or `assistant`                             |
| `messages[].content` | string | yes      | Message text, must not be empty                             |
| `model`              | string | no       | Overrides the configured model of the provider that answers |

Example request:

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
  "usage": { "input_tokens": 78, "output_tokens": 80 },
  "fallback": { "used": false, "failed": [] }
}
```

The `X-Provider` response header also contains the name of the provider that answered.

When the first provider fails, the next one answers and the response shows it:

```json
"fallback": { "used": true, "failed": ["groq"] }
```

Error responses:

| Status | When                                                                               | Body                                                                  |
| ------ | ---------------------------------------------------------------------------------- | --------------------------------------------------------------------- |
| 400    | Invalid JSON, empty `messages`, unknown role, empty content, body larger than 1 MB | `{"error":"..."}`                                                     |
| 405    | Wrong HTTP method                                                                  | standard Go message                                                   |
| 502    | Every provider failed                                                              | `{"error":"all providers failed","tried":["groq","gemini","ollama"]}` |

Internal provider error details are written to the server log and are not sent to the client.

## 7. Fallback behavior

1. Providers are tried one after another in the configured order.
2. Each attempt has its own timeout (60 seconds), so one slow provider cannot block the request forever.
3. If an attempt fails or times out, the next provider is tried and the failed provider is recorded.
4. If the client cancels the request, no further providers are called.
5. If every provider fails, the gateway answers with `502` and the list of providers it tried.

## 8. Project structure

```
llm-gateway/
├── cmd/
│   └── gateway/
│       └── main.go          # entry point: wires config, providers, router and routes
├── internal/
│   ├── config/              # settings from environment variables and .env
│   ├── provider/            # Provider interface, Groq, Gemini, Ollama, Mock
│   ├── router/              # tries providers in order, timeout and fallback
│   └── server/              # HTTP handlers (chat endpoint)
├── .github/
│   ├── workflows/ci.yml     # formatting check, vet, build and tests
│   ├── ISSUE_TEMPLATE/      # bug report and feature request forms
│   ├── PULL_REQUEST_TEMPLATE.md
│   └── dependabot.yml       # weekly dependency updates
├── .env.example             # template for local settings
├── CONTRIBUTING.md
├── SECURITY.md
├── LICENSE
└── README.md
```

## 9. Development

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
4. Tests are table-driven where several cases share the same logic.

Workflow: every change starts as an issue, is developed on a branch, and is merged through a pull request after CI passes. See [CONTRIBUTING.md](CONTRIBUTING.md).

## 10. Design decisions

1. **Provider interface.** Each AI backend is a small type with two methods. Adding a new provider means adding one file; nothing else changes.
2. **Adapter per provider.** Each provider has a different request and response format (roles, system messages, token fields). The differences are handled inside the provider, so clients always see one format.
3. **Router separate from HTTP.** Fallback logic lives in its own package and is tested without a running server.
4. **Small interfaces at the edges.** The chat handler depends on a tiny `Chatter` interface instead of the concrete router, which makes it easy to test.
5. **Timeout per attempt.** Each provider gets its own deadline through `context`.
6. **Standard library first.** HTTP routing, JSON, logging (`log/slog`) and tests use the standard library. The only external dependency is `godotenv`.
7. **Errors stay private.** Provider error details go to the log; clients get a short, safe message.

## 11. Security notes

1. API keys are read from the environment and kept in `.env`, which is git-ignored. Rotate a key immediately if it was ever committed or shared.
2. The request body is limited to 1 MB and every message is validated before any provider is called.
3. The gateway has no authentication or rate limiting yet. Anyone who can reach it can spend your provider quota. Run it locally or behind a private network until those features are added.
4. To report a vulnerability, follow [SECURITY.md](SECURITY.md).

## 12. Roadmap

- [x] Project setup, health endpoint and CI
- [x] Open-source setup (license, templates, Dependabot)
- [x] Provider interface and mock provider
- [x] Configuration loader
- [x] Groq provider
- [x] Gemini provider
- [x] Ollama provider
- [x] `POST /v1/chat` with fallback
- [ ] Request logging, API-key authentication and per-user rate limiting
- [ ] Streaming responses (SSE)
- [ ] SQLite: usage, latency and cost tracking, `GET /v1/usage`
- [ ] Per-user response cache
- [ ] Load test and published benchmark numbers
- [ ] Graceful shutdown, Dockerfile and live deployment
- [ ] Agent endpoint with tool calling
- [ ] Circuit breaker and load balancing between providers

### Benchmarks

Not measured yet. Numbers will be added after the load test, for example the share of requests that still succeed when the primary provider is down, and the tokens saved by the cache.

## 13. Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md), pick or open an issue, and send a pull request.

## 14. License

Released under the [MIT License](LICENSE).
