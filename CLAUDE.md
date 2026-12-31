# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project overview

mAIrchen generates personalized German children's stories ("Märchen") for grades 1-4, using words from the German "Grundwortschatz" (basic vocabulary) as a reading exercise. It's a Go backend + vanilla JS frontend, deployed as a single Docker container (Nginx in front, Go binary behind it, internal only).

## Commands

### Dev environment setup
```bash
scripts/dev-setup.sh   # no root needed: installs Go (version from backend/go.mod) + golangci-lint into ~/.local, downloads deps; idempotent
```
Runs automatically as a `SessionStart` hook (`.claude/settings.json`).

### Backend (Go)
```bash
cd backend
go mod download                          # install deps
go run main.go                           # run locally (needs AI_PROVIDER env vars, see .env.example)
go test ./pkg/... -v                     # run all tests
go test ./pkg/... -cover                 # with coverage
go test ./pkg/story/... -run TestName -v # run a single test
golangci-lint run                        # lint (matches CI)
```

### Tools (model comparison benchmark)
```bash
cd tools
go run model_comparison.go   # compares story generation across configured models; needs its own .env, see tools/README.md
```

### E2E tests (Playwright)
```bash
cd tests
npm install
npm test          # requires the app already running at http://localhost:80, e.g. with the fake LLM (no API key):
                  #   docker compose -f docker-compose.yml -f docker-compose.e2e.yml up --build -d
npm run test:ui
npm run test:debug
```

### Docker
```bash
cp .env.example .env             # configure AI_PROVIDER etc. first
docker-compose up --build -d     # build and run the single combined container
docker-compose logs -f
docker-compose down
```

### Frontend (static, no build step)
```bash
cd frontend
python -m http.server 8080   # UI only: app.js calls /api on the same origin, so story generation needs docker compose
```

## Architecture

**Single container, two processes:** Nginx (port 80, public) reverse-proxies `/api/*` to the Go backend, which listens only on `127.0.0.1:8000` and is never exposed directly. This is the core security boundary — see `docker/nginx-combined.conf` and `docker/start-go.sh`.

**Backend package layout** (`backend/pkg/`), each with a single responsibility:
- `config` — reads `AI_PROVIDER` (`openai` | `ollama-cloud` | `ollama-local`) and derives the OpenAI-compatible base URL / model / key. All providers go through the same `go-openai` client since Ollama and most hosted providers are OpenAI-API-compatible. `AI_PROVIDER=openai` respects `OPENAI_BASE_URL` if set (falling back to `api.openai.com`) — this is how self-hosters plug in other providers, so don't hardcode the OpenAI URL there. Local models via `ollama-local` are the documented setup and the `docker-compose.yml` default; everything else is optional. The binary itself still defaults to `openai` when `AI_PROVIDER` is unset, so existing `docker run` setups that only set `OPENAI_*` keep working; an unknown value aborts startup.
- `data` — the Grundwortschatz word list (`gws.md`) is **embedded into the binary at compile time** (`go:embed`), not read from disk at runtime.
- `prompt` — builds system/user prompts from a `StoryRequest`; word-count targets and vocabulary difficulty depend on `Klassenstufe` ("12" vs "34" pulls a different slice of the embedded Grundwortschatz).
- `story` — `Generator.Generate()` makes **one streaming LLM call** and feeds it through `streamParser`: parse the `TITEL:` line (emitted via `OnTitle`), strip markdown line by line, stop at the standalone `ENDE` marker (replaced by a decorative footer), and emit body text via `OnChunk`. The accumulated text is then scanned against the Grundwortschatz dict. Token usage comes from the stream's final usage chunk. Only opening the stream is retried, never after the first chunk. For the `ollama-*` providers it sends `reasoning_effort: none`, because thinking delays the title by many seconds.
- `analysis` — matches Grundwortschatz words against generated story text. A token (run of Unicode letters) matches if it is a dictionary form or one plus an inflection ending (so "Hunde" → "Hund", but "Zweig" is not "zwei"); only the longest match counts ("Finger" is not also "fing" → "fangen"). Forms are the head words, the forms listed in parentheses in `gws.md`, and generated regular verb forms ("spielt" for "spielen"). Case matters: nouns only match capitalized tokens, other entries match capitalized tokens only at a sentence start or as the head word itself ("das Spielen"). Entries of ≤3 letters ("Ei", "ab") only match whole tokens.

**`main.go` streams the story as NDJSON** (`title` → `chunk`* → `done` | `error`). HTTP 200 is committed before generation starts, so failures arrive as an in-band `error` event. A truncated (`finish_reason: length`) or empty story is such an error too, but its tokens still count towards the budget. If the model drops the `TITEL:` marker, a short unpunctuated first line becomes the title. The request has no model field; the model is always the server-configured one.

While the model is silent (queue, loading), blank heartbeat lines keep proxies from cutting the connection; clients skip them, and `maxGenerationTime` ends requests that hang.

**Request-level protection lives in `main.go`**, not in a middleware/package: in-memory (non-persistent) rate limiting per IP (requests per hour, and at most `maxStoriesAtOnce` stories in the making), a global daily request cap, and a daily EUR cost budget derived from token usage — all guarded by one `sync.Mutex`. Cost-per-token differs by provider (`ollama-local` is free, others use a rough EUR/1000-token estimate, overridable with `COST_PER_1K_TOKENS`); if the provider reports no token usage, the flat per-request reservation (`CostPerRequest`, derived from `tokensPerRequest`) is kept. If the provider fails before producing anything, the reservation and the counted attempt are given back. Because this state is in-memory, it resets on every restart/redeploy — don't treat `/api/stats` numbers as durable.

**Logging:** the backend logs JSON lines with `slog` to stdout. `logStory` in `main.go` writes one per story request (`msg: "story"`; `fehler` is ERROR, `abgelehnt` WARN, the rest INFO). The Grafana dashboard in `monitoring/` queries its field names, so change both together. Never log user input or IPs. Nginx and Gin write no access log for that reason (`access_log off`, `gin.New()`); `monitoring/config.alloy` still drops such lines, for containers running an older image.

**`tools/model_comparison.go`** imports the same `backend/pkg/*` packages directly (not via HTTP) so benchmark runs exercise identical prompt-building and story-generation logic as production.

**Frontend is a PWA:** `frontend/sw.js` cache-first-serves the static app shell (HTML/CSS/JS/icons) and always network-only-passes `/api/*` and `/health` — story generation itself still needs the backend, only the UI works offline. Registration (`frontend/sw-register.js`, loaded by both `index.html` and `about.html`) is skipped whenever `navigator.webdriver` is set, so the Playwright suite never runs against a cached app shell. **Bump `CACHE_VERSION` in `sw.js` whenever a cached file's content changes** — otherwise already-installed clients keep serving the stale cached version. `docker/nginx-combined.conf` serves HTML and static assets with `Cache-Control: no-cache` (filenames are unversioned, so browsers must revalidate), `sw.js` precaches with `cache: 'reload'` to bypass the HTTP cache, and the config sets the correct MIME type for `/manifest.webmanifest`.

## CI (`.github/workflows/default.yml`)

Runs on every PR/push to `main`, in dependency order: `build` → (`test`, `lint`) → `e2e`. On PRs, `lint` also fails if a file under `frontend/` changed without a `CACHE_VERSION` bump. The `e2e` job builds the real Docker image, boots it together with `tests/fakellm` (via `docker-compose.e2e.yml`, a stdlib-only fake OpenAI-compatible server that streams one canned story, pausing 1s after the first paragraph so buffering gets noticed), waits on `/health`, then runs the Playwright suite against the live container. No API key is needed, and E2E tests the app flow, not real LLM output quality — use `tools/model_comparison.go` for that. If you change the stream format the backend expects (e.g. the `TITEL:`/`ENDE` markers), update `tests/fakellm/main.go` too. On push to `main` (or a manual run), a final `docker-push` job publishes the image to `ghcr.io`, only after `e2e` and `lint` passed. `main` is protected: changes go through PRs with `build`, `test`, `lint` and `e2e-tests` as required checks, and Renovate automerges minor/patch updates once those pass.
