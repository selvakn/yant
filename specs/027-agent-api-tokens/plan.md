# Implementation Plan: Agent API Tokens

**Branch**: `027-agent-api-tokens` | **Date**: 2026-12-05 | **Spec**: [spec.md](spec.md)
**Input**: Feature specification from `/specs/027-agent-api-tokens/spec.md`

## Summary

Add personal access tokens (sha256-hashed, `yant_` prefix, optional expiry, revocable) managed on a session-auth settings page, and a bearer-only JSON API at `/api/v1` for notes (list/get/create/update), search, tags, and Excalidraw drawings (create, get/put scene, put SVG). API writes reuse the same persistence pipeline as the web UI (file write → git commit as user → tag/link/todo sync → embedding). This unblocks the `yant-notes` Claude skill (built after this feature, in `.claude/skills/yant-notes/`).

## Technical Context

**Language/Version**: Go 1.25+ (backend), Go templates + htmx (settings page)
**Primary Dependencies**: chi/v5, scs/v2, modernc.org/sqlite, goldmark — no new dependencies (`crypto/rand`, `crypto/sha256` from stdlib)
**Storage**: New SQLite table `api_tokens` (auth data, not note content); notes/drawings unchanged on filesystem
**Testing**: `go test` with real SQLite + temp notes dir via existing `testhelpers_test.go`; testcontainers integration test for the API in `backend/internal/integration`
**Target Platform**: Linux server / Docker
**Project Type**: Web service (monorepo backend + frontend)
**Performance Goals**: Token auth adds one indexed lookup per request; `last_used_at` writes throttled to ≤1/min/token
**Constraints**: Bearer auth only on `/api/v1`; same size/count limits as UI (5 MB note, 25 notes non-admin, 10 MB scene, 5 MB SVG)
**Scale/Scope**: Personal/small-team instance; ≤20 tokens per user

## Constitution Check

- [x] **I. Markdown-first storage** — Notes stay as Markdown files; `api_tokens` is auth metadata, not note content (same category as `sessions`).
- [x] **II. Simplicity** — Stdlib crypto, no new deps, no scopes/OAuth server. One justified extraction (`persistNoteBody`) shared by three call sites.
- [x] **III. Monorepo** — Backend in `backend/`, settings template in `frontend/templates/settings/`, API contract in `specs/027-agent-api-tokens/contracts/`.
- [x] **IV. Integration testing** — Handler tests against real SQLite/filesystem for every endpoint and auth failure mode; testcontainers API test. Coverage gate maintained (repo `make coverage` gate).
- [x] **V. Simple web UI** — One server-rendered page with a form + htmx revoke; no JS framework.
- [x] **VI. Commit & test discipline** — Commit per task group (model → middleware → API notes → API drawings → UI → integration), `make test && make lint` green before each.

Post-design re-check: no violations.

## Project Structure

### Documentation (this feature)

```text
specs/027-agent-api-tokens/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/api-v1.md
└── tasks.md            # /speckit-tasks
```

### Source Code

```text
backend/
├── cmd/server/main.go                    # mount /api/v1 (token mw) + /settings/tokens (session group)
└── internal/
    ├── auth/
    │   ├── token.go                      # RequireToken middleware, WithAPIUser/APIUser ctx helpers
    │   └── token_test.go
    ├── models/
    │   ├── models.go                     # migrateSchema: api_tokens table
    │   ├── tokens.go                     # Create/List/Revoke/Authenticate/Touch
    │   └── tokens_test.go
    ├── handlers/
    │   ├── notes.go                      # extract persistNoteBody(); HTML handlers call it
    │   ├── api.go                        # JSON helpers, error envelope, notes/search/tags endpoints
    │   ├── api_drawings.go               # drawing endpoints
    │   ├── tokens.go                     # /settings/tokens page handlers
    │   ├── api_test.go
    │   ├── api_drawings_test.go
    │   └── tokens_test.go
    └── integration/
        └── api_test.go                   # testcontainers: token → note → drawing round trip
frontend/
└── templates/
    ├── base.html                         # nav link "API tokens"
    └── settings/tokens.html
.claude/skills/yant-notes/                # built after backend (separate phase, skill-creator loop)
```

**Structure Decision**: Existing monorepo layout; new files follow the handler/model/test pairing used by prior features (e.g. 016 shares, 020 drawings).

## Key Design Points

1. **Auth middleware** (`auth.RequireToken(db lookup func)`): parse `Authorization: Bearer <t>`; reject non-`yant_` early; `models.AuthenticateAPIToken` → ctx; on failure `401 {"error":{"code":"unauthorized"}}` + `WWW-Authenticate: Bearer`. Never touches session.
2. **Routing**: `r.Route("/api/v1", func(r) { r.Use(h.RequireToken); ... })` placed before the session-protected group. `/settings/tokens*` inside the session group.
3. **Shared write pipeline**: `persistNoteBody(userID, username, note, title, body, verb)` — write file, `versioning.CommitFileAs`, `SyncTags`, `SyncLinks`, `SyncTodos`, `generateEmbedding`. HTML create/update refactored to use it (behaviour unchanged; existing tests guard).
4. **Update semantics**: `PUT` merges omitted title/body with current values; archived → 409.
5. **Drawings**: only `excalidraw`; scene validated (`type=="excalidraw"`, `elements` array); commit drawing file as user; SVG sanity check.
6. **Audit**: `token.create` / `token.revoke` via `models.WriteAuditLog(db, username, action, "api_token", id, name)`.
7. **Security**: constant-time not required (hash lookup); token secret never logged — chi `middleware.Logger` logs path only. Settings POST protected by existing session + SameSite cookie (same as other forms).

## Complexity Tracking

No violations.
