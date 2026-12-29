<div align="center">

# llm-gateway

**One API in front of many LLMs. Written in Go.**
Automatic fallback, streaming, rate limiting, caching and cost tracking.

![CI](https://github.com/manyashukla-1218/llm-gateway/actions/workflows/ci.yml/badge.svg)
![License](https://img.shields.io/badge/license-MIT-blue.svg)
![Go](https://img.shields.io/badge/Go-1.27-00ADD8.svg)
![Status](https://img.shields.io/badge/status-early%20development-orange.svg)

[Why](#-why) · [Architecture](#-architecture) · [Quick start](#-quick-start) · [API](#-api) · [Roadmap](#-roadmap) · [Contributing](#-contributing)

</div>

> **Status:** early development. Everything marked **Planned** is on the roadmap and not implemented yet. This README is updated as features land.

## 🎯 Why

Apps that call LLMs hit the same problems again and again:

| Problem | What happens | What the gateway does |
|---|---|---|
| Vendor lock-in | Code is tied to one provider's API | One unified API, providers are swappable |
| Downtime | Provider fails, your app fails | Automatic fallback to the next provider |
| Cost blindness | Nobody knows who spent how many tokens | Per-request usage and cost tracking |
| No protection | Anyone can burn your quota | API keys and per-user rate limits |
| Repeated questions | Same prompt, paid twice | Response cache, isolated per user |

## ✨ Features

| Feature | Status |
|---|---|
| Health endpoint | ✅ Done |
| Provider interface and mock provider | 🔜 Planned |
| Groq and Gemini providers | 🔜 Planned |
| Unified `POST /v1/chat` | 🔜 Planned |
| Fallback, timeout and retry | 🔜 Planned |
| Streaming responses (SSE) | 🔜 Planned |
| API-key auth and per-user rate limit | 🔜 Planned |
| Per-user response cache | 🔜 Planned |
| Usage, latency and cost tracking | 🔜 Planned |
| Docker and live deployment | 🔜 Planned |
| Agent endpoint with tool calling | 🔜 Planned |

## 🏗 Architecture

```mermaid
flowchart LR
    Client["Client / AI agent"] --> Gateway
    subgraph Gateway["llm-gateway (Go)"]
        direction TB
        Auth["Auth + rate limit"] --> Cache["Cache (per user)"] --> Router["Router + fallback"]
    end
    Router --> Groq
    Router --> Gemini
    Router --> Ollama["Ollama (local)"]
    Gateway --> DB[("SQLite: logs, cost, cache")]
```

### Request lifecycle

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant G as Gateway
    participant K as Cache
    participant P1 as Groq (primary)
    participant P2 as Gemini (fallback)
    participant D as SQLite

    C->>G: POST /v1/chat
    G->>G: Check API key and rate limit
    G->>K: Lookup (user + prompt hash)
    alt cache hit
        K-->>G: Stored answer
        G-->>C: 200 (X-Cache: HIT)
    else cache miss
        G->>P1: Forward request
        alt primary fails or times out
            P1-->>G: Error or timeout
            G->>P2: Retry on fallback
            P2-->>G: Answer
        else primary ok
            P1-->>G: Answer
        end
        G->>K: Store answer
        G-->>C: 200 (X-Cache: MISS)
    end
    G->>D: Log provider, latency, tokens, cost
```

### Fallback logic

```mermaid
flowchart TD
    S[Request arrives] --> A{Primary provider healthy?}
    A -->|yes| B[Call primary with timeout]
    A -->|no| F[Call next provider]
    B --> C{Success?}
    C -->|yes| OK[Return answer]
    C -->|no| R{Retries left?}
    R -->|yes| B
    R -->|no| F
    F --> G{Any provider left?}
    G -->|yes| B
    G -->|no| ERR[Return 502 error]
```

### Agent loop (planned)

```mermaid
flowchart TD
    A[User goal] --> B[LLM decides next step]
    B -->|needs a tool| C[Run tool]
    C --> D[Tool result]
    D --> B
    B -->|has enough info| E[Final answer]
```

Example tools: `get_usage` (read gateway stats), `web_fetch`, `calculator`.

## 🧱 Tech stack

| Layer | Choice |
|---|---|
| Language | Go |
| HTTP | Standard library `net/http` |
| Database | SQLite |
| Providers | Groq, Gemini, Ollama |
| CI | GitHub Actions |
| Deployment | Docker on a free hosting tier |

## 📁 Project structure

```
llm-gateway/
├── cmd/gateway/main.go     # entry point
├── internal/
│   ├── provider/           # Provider interface + Groq, Gemini, Ollama, mock
│   ├── server/             # HTTP handlers and middleware
│   └── store/              # SQLite: usage logs, cache
├── .github/                # CI, issue and PR templates, dependabot
├── .env.example
├── LICENSE
└── README.md
```

## 🚀 Quick start

Requirements: Go (version in `go.mod`).

```bash
git clone https://github.com/manyashukla-1218/llm-gateway.git
cd llm-gateway
cp .env.example .env        # Windows: copy .env.example .env
go run ./cmd/gateway
```

Check it:

```bash
curl http://localhost:8080/health
# {"status":"ok"}
```

### Configuration

| Variable | Description |
|---|---|
| `GROQ_API_KEY` | Groq API key (free tier available) |
| `GEMINI_API_KEY` | Gemini API key (free tier available) |
| `PORT` | Server port, default `8080` |

Never commit `.env`.

## 🔌 API

| Method | Path | Description | Status |
|---|---|---|---|
| GET | `/health` | Health check | ✅ Done |
| POST | `/v1/chat` | Chat completion across providers | 🔜 Planned |
| GET | `/v1/usage` | Usage and cost statistics | 🔜 Planned |
| POST | `/v1/agent` | Agent with tool calling | 🔜 Planned |

Planned request shape:

```bash
curl -X POST http://localhost:8080/v1/chat \
  -H "Authorization: Bearer <gateway-key>" \
  -H "Content-Type: application/json" \
  -d '{"messages":[{"role":"user","content":"Hello"}]}'
```

## 📊 Benchmarks

Numbers will be measured with a load-test script once fallback and cache are done. Nothing here is estimated.

| Metric | Result |
|---|---|
| Requests succeeded with primary provider down | _to be measured_ |
| Tokens saved by cache | _to be measured_ |
| Median latency (cache hit vs miss) | _to be measured_ |
| Max requests per second on a free tier | _to be measured_ |

## 🧠 Design decisions

1. **Provider interface:** every AI is a small `Provider` interface in Go, so adding a new one means one new file.
2. **Per-user cache keys:** the cache key includes the user, so one user never receives another user's answer.
3. **Standard library first:** `net/http` is enough for the core; extra dependencies only when they clearly help.
4. **SQLite:** zero setup, a single file, good enough for logs and cache.
5. **Context everywhere:** every request carries a timeout and can be cancelled.

## 🗺 Roadmap

- [x] Project setup and health endpoint
- [x] Open-source setup (license, CI, templates)
- [ ] Provider interface and mock provider
- [ ] Config loader (`.env`)
- [ ] Groq client
- [ ] `POST /v1/chat`
- [ ] Gemini client and fallback
- [ ] Streaming (SSE)
- [ ] Auth and rate limiting
- [ ] Cache and cost tracking
- [ ] Docker and live deployment
- [ ] Agent endpoint
- [ ] Circuit breaker and load balancing

## 🤝 Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md), pick an issue, and open a pull request.

## 📄 License

[MIT](LICENSE)