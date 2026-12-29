# Contributing to llm-gateway

Thanks for your interest in improving llm-gateway! This guide explains how to set up the project, how we work, and what a good contribution looks like.

## Table of contents
1. [Ways to contribute](#1-ways-to-contribute)
2. [Local setup](#2-local-setup)
3. [Project layout](#3-project-layout)
4. [Workflow](#4-workflow)
5. [Branch naming](#5-branch-naming)
6. [Commit messages](#6-commit-messages)
7. [Code style](#7-code-style)
8. [Testing](#8-testing)
9. [Pull request checklist](#9-pull-request-checklist)
10. [Reporting bugs and requesting features](#10-reporting-bugs-and-requesting-features)
11. [Review process](#11-review-process)
12. [Security](#12-security)
13. [License](#13-license)

## 1. Ways to contribute
1. Report bugs
2. Suggest features
3. Improve documentation
4. Add or improve tests
5. Pick up an open issue (look for `good first issue` and `help wanted`)

If you plan a big change, please open an issue first so we can discuss the idea before you spend time on it.

## 2. Local setup
Requirements: Go (version listed in `go.mod`) and Git.

```bash
git clone https://github.com/<your-username>/llm-gateway.git
cd llm-gateway
cp .env.example .env        # Windows: copy .env.example .env
go run ./cmd/gateway
```

Check that it works:
```bash
curl http://localhost:8080/health
# {"status":"ok"}
```

API keys (Groq, Gemini) go only in your local `.env` file. It is git-ignored. Never commit it.

## 3. Project layout
```
cmd/gateway/       entry point
internal/provider/ provider interface and clients
internal/server/   HTTP handlers and middleware
internal/store/    database, cache, usage logs
.github/           CI, issue and PR templates
```

## 4. Workflow
1. Open or pick an issue and comment that you are working on it
2. Fork the repo (external contributors) or create a branch (maintainers)
3. Create a branch from the latest `main`
4. Make your change in small, focused commits
5. Run the checks in [Testing](#8-testing)
6. Push your branch and open a pull request
7. Respond to review comments
8. A maintainer squash-merges the PR once CI is green

Direct pushes to `main` are not allowed. Everything goes through a pull request.

## 5. Branch naming
Use a short prefix and a dash-separated name:

| Prefix | Use for | Example |
|---|---|---|
| `feat/` | new feature | `feat/groq-provider` |
| `fix/` | bug fix | `fix/stream-timeout` |
| `docs/` | documentation | `docs/api-examples` |
| `test/` | tests only | `test/fallback-cases` |
| `chore/` | tooling, CI, dependencies | `chore/update-ci` |

## 6. Commit messages
Format: `type: short description` (imperative mood, under about 70 characters).

Types: `feat`, `fix`, `docs`, `test`, `refactor`, `chore`.

Good examples:
1. `feat: add Groq provider`
2. `fix: close response body on timeout`
3. `docs: add curl example for /v1/chat`

## 7. Code style
1. Format code with `gofmt` (or `go fmt ./...`) before committing
2. Run `go vet ./...` and fix all warnings
3. Handle every error; do not ignore returned errors
4. Wrap errors with context: `fmt.Errorf("call groq: %w", err)`
5. Pass `context.Context` as the first argument to functions that do I/O
6. Keep packages small and focused; prefer the standard library when it is enough
7. Add a short comment on exported types and functions

## 8. Testing
Run before every push:

```bash
go vet ./...
go build ./...
go test ./...
```

Guidelines:
1. New behavior needs a test; bug fixes need a test that fails without the fix
2. Prefer table-driven tests
3. Never call real provider APIs in tests; use the mock provider or `httptest`

## 9. Pull request checklist
Before opening a PR, confirm:
- [ ] The PR does one thing and is reasonably small
- [ ] `go vet ./...`, `go build ./...` and `go test ./...` pass
- [ ] Code is formatted with `gofmt`
- [ ] No secrets, API keys or `.env` files are included
- [ ] README or docs are updated if behavior changed
- [ ] The PR description links the issue (`Closes #123`)

## 10. Reporting bugs and requesting features
Use the issue templates:
1. **Bug report:** what happened, steps to reproduce, expected behavior, OS and Go version
2. **Feature request:** the problem it solves and your proposed solution

Search existing issues first to avoid duplicates.

## 11. Review process
1. CI must pass before merge
2. A maintainer reviews the PR and may ask for changes
3. Please keep discussion respectful and focused on the code
4. Small PRs are reviewed faster than large ones

## 12. Security
Do not open public issues for security problems. See [SECURITY.md](SECURITY.md) for how to report them privately.

## 13. License
By contributing, you agree that your contributions will be licensed under the [MIT License](LICENSE).
