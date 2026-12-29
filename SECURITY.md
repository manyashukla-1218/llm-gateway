# Security Policy

Security matters for this project: llm-gateway handles API keys and sits between applications and AI providers. Thank you for helping keep it and its users safe.

## Table of contents
1. [Supported versions](#1-supported-versions)
2. [Reporting a vulnerability](#2-reporting-a-vulnerability)
3. [What to include in a report](#3-what-to-include-in-a-report)
4. [What to expect](#4-what-to-expect)
5. [Scope](#5-scope)
6. [Security practices for users](#6-security-practices-for-users)
7. [Coordinated disclosure](#7-coordinated-disclosure)

## 1. Supported versions
The project is in early development and has no stable release yet. Security fixes are applied to the latest code on the `main` branch.

| Version | Supported |
|---|---|
| `main` (latest) | Yes |
| Older commits and branches | No |

Once tagged releases exist, this table will list which release lines receive fixes.

## 2. Reporting a vulnerability
**Please do not report security issues through public GitHub issues, pull requests or discussions.**

Report privately using GitHub's private vulnerability reporting:
1. Open the repository's **Security** tab
2. Click **Report a vulnerability**
3. Fill in the form and submit

Only the maintainer can see the report, and it stays private until a fix is ready.

## 3. What to include in a report
The more detail you give, the faster the issue can be fixed:
1. A clear description of the problem and its impact
2. The affected component (for example auth, rate limiting, cache, a provider client)
3. Steps to reproduce, or a small proof of concept
4. The commit or version you tested
5. Your environment (OS, Go version)
6. Any suggested fix, if you have one

Please do not include real API keys or other people's data in a report. Use dummy values.

## 4. What to expect
This is a small open-source project maintained by an individual, so the timelines below are goals, not guarantees:

| Step | Target |
|---|---|
| Acknowledge your report | within 7 days |
| Initial assessment (valid, needs info, or out of scope) | within 14 days |
| Fix or mitigation for confirmed issues | as soon as practical, based on severity |

You will be kept informed of progress. With your consent, you will be credited in the release notes or advisory.

## 5. Scope

### In scope
1. Authentication or authorization bypass (gateway API keys)
2. Rate-limit bypass
3. Cache issues that let one user read another user's cached responses
4. Leaking provider API keys through logs, errors or responses
5. Injection, request smuggling or path traversal in the gateway code
6. Denial of service caused by a flaw in the gateway's own logic
7. Vulnerable dependencies that affect this project

### Out of scope
1. Vulnerabilities in third-party providers (Groq, Gemini, Ollama) themselves
2. Issues that require a compromised machine or stolen credentials
3. Findings from automated scanners with no demonstrated impact
4. Missing best-practice headers with no practical exploit
5. Social engineering or physical attacks
6. Volume-based denial-of-service attacks against a hosted demo

## 6. Security practices for users
If you run your own gateway:
1. **Keep keys out of Git.** Store provider keys in `.env` or your host's environment variables. `.env` is git-ignored; never commit it.
2. **Rotate leaked keys immediately.** If a key was ever committed or posted, revoke it at the provider and create a new one. Deleting the commit is not enough.
3. **Use HTTPS** when exposing the gateway beyond your own machine.
4. **Set per-user rate limits** and use separate gateway keys per user or app.
5. **Keep dependencies updated.** Dependabot opens update pull requests for this repository.
6. **Do not log prompts that contain sensitive data** unless you need to, and protect the database file if you do.

## 7. Coordinated disclosure
Please give the maintainer reasonable time to investigate and release a fix before sharing details publicly. Once a fix is available, the issue may be published as a GitHub Security Advisory with credit to the reporter.

Good-faith security research that follows this policy is welcome, and no legal action will be taken against researchers who act in good faith, avoid harming users, and do not access or modify data that is not their own.
