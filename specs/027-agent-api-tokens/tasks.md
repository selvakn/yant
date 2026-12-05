# Tasks: Agent API Tokens

**Input**: Design documents from `/specs/027-agent-api-tokens/`
**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/api-v1.md, quickstart.md

**Tests**: Required by constitution Principle IV (integration tests against real SQLite + filesystem). Test tasks precede implementation within each story.

**Commit discipline (Principle VI)**: run `make test && make lint` before each commit; commit at each checkpoint.

## Format: `[ID] [P?] [Story] Description`

---

## Phase 1: Setup

- [X] T001 Confirm baseline is green on branch `027-agent-api-tokens`: run `make test && make lint` from repo root and fix nothing-but-report if red

---

## Phase 2: Foundational (blocking all stories)

- [X] T002 Add `api_tokens` table + `idx_api_tokens_user` index (columns per data-model.md, `user_id REFERENCES users(id) ON DELETE CASCADE`, `token_hash UNIQUE`) to `migrateSchema` in backend/internal/models/models.go
- [X] T003 [P] Write tests for token model in backend/internal/models/tokens_test.go: create returns `yant_` secret + stored prefix, hash not equal to secret, list newest-first, revoke only own token, authenticate rejects unknown/revoked/expired/disabled-user, 20-active-token limit (`ErrTokenLimitReached`), name validation (empty/>100), past expiry rejected, Touch throttles to 1/min, cascade delete with user
- [X] T004 Implement `APIToken`, `CreateAPIToken`, `ListAPITokens`, `RevokeAPIToken`, `AuthenticateAPIToken` (returns `*APIToken`, username), `TouchAPIToken`, `ErrTokenLimitReached`, `ErrTokenInvalid` in backend/internal/models/tokens.go (crypto/rand 32 bytes, base32 no-padding lowercase, sha256 hex)
- [X] T005 [P] Write middleware tests in backend/internal/auth/token_test.go: missing header → 401 JSON `unauthorized` + `WWW-Authenticate: Bearer`; non-Bearer scheme → 401; valid token sets context user; session cookie alone → 401
- [X] T006 Implement `RequireToken(authenticate func(string) (userID int64, username string, tokenID int64, err error), touch func(int64))`, `WithAPIUser`, `APIUser(r) (int64, string)` in backend/internal/auth/token.go
- [X] T007 Add JSON helpers `writeJSON(w, status, v)` and `writeAPIError(w, status, code, msg)` (envelope `{"error":{"code","message"}}`) plus `h.RequireToken` wiring method in backend/internal/handlers/api.go
- [X] T008 Extract `persistNoteBody(userID int64, username string, note *models.Note, title, body, verb string) error` (write file, `versioning.CommitFileAs`, SyncTags/SyncLinks/SyncTodos, generateEmbedding) from `NotesCreatePOST`/`noteUpdate` in backend/internal/handlers/notes.go; make both HTML handlers call it; existing tests must stay green
- [X] T009 Mount `r.Route("/api/v1", ...)` with `h.RequireToken` before the session-protected group in backend/cmd/server/main.go (routes added per story); add `GET /api/v1/me` handler in backend/internal/handlers/api.go
- [X] T010 Commit: "feat(027): api_tokens model, bearer middleware, api skeleton"

**Checkpoint**: tokens can be created in tests and authenticate `/api/v1/me`.

---

## Phase 3: User Story 1 — Create and revoke tokens (P1) 🎯 MVP

**Goal**: Signed-in user manages tokens at `/settings/tokens`; secret shown once.
**Independent Test**: create → appears in list with prefix only → `/api/v1/me` 200 → revoke → `/api/v1/me` 401.

- [X] T011 [P] [US1] Write handler tests in backend/internal/handlers/tokens_test.go: GET lists tokens without secrets; POST valid creates and response body contains secret exactly once; reload does not contain secret; POST empty name → 400 with form error; POST past `expires_on` → 400; 21st token → error message; revoke own → token unusable; revoke other user's token id → 404; audit log rows `token.create`/`token.revoke` written
- [X] T012 [US1] Implement `TokensPageGET`, `TokensCreatePOST`, `TokenRevokePOST` in backend/internal/handlers/tokens.go (audit via `models.WriteAuditLog(db, username, action, "api_token", id, name)`; revoke responds `HX-Redirect` for htmx or 303 otherwise)
- [X] T013 [US1] Create template frontend/templates/settings/tokens.html (extends base.html; form name + optional date; one-time secret box with copy button; table name/prefix/created/last used/expires/status/revoke; short curl usage hint with `/api/v1/me`)
- [X] T014 [US1] Register `/settings/tokens` routes inside the session-protected group in backend/cmd/server/main.go and add "API tokens" nav link in frontend/templates/base.html
- [X] T015 [US1] Add minimal styles for token page (secret box, status badges) to frontend/static/css/app.css matching existing patterns
- [X] T016 [US1] Commit: "feat(027): token management page"

---

## Phase 4: User Story 2 — Agent reads and writes notes (P1)

**Goal**: list/get/create/update notes over `/api/v1`.
**Independent Test**: create via API → GET returns identical body → PUT → history shows commit by owner → other user's slug 404.

- [X] T017 [P] [US2] Write tests in backend/internal/handlers/api_test.go: list (+tag filter, excludes archived); get returns body byte-identical incl. unicode/CRLF, tags, drawings[]; get archived returns `archived:true`; create 201 with slug, tags synced, git commit authored as user; create >5MB → 413 `note_too_large`; create at limit → 422 `note_limit_reached`; update title-only keeps body and vice versa; update archived → 409 `note_archived`; other user's slug → 404; invalid JSON → 400
- [X] T018 [US2] Implement `APINotesListGET`, `APINoteGET`, `APINoteCreatePOST`, `APINoteUpdatePUT` + `noteJSON(note, body, drawings)` mapper in backend/internal/handlers/api.go (use `persistNoteBody`, `models.ListDrawings`, limits from `maxNoteSizeBytes`/`ErrNoteLimitReached`)
- [X] T019 [US2] Register `GET/POST /notes`, `GET/PUT /notes/{slug}` under `/api/v1` in backend/cmd/server/main.go
- [X] T020 [US2] Commit: "feat(027): notes JSON API"

---

## Phase 5: User Story 3 — Agent attaches Excalidraw drawing (P2)

**Goal**: create drawing record, put/get scene, put SVG.
**Independent Test**: create → PUT scene → GET identical → PUT SVG → `/notes/{slug}/drawings/{id}/svg` (session) serves it; tldraw type rejected.

- [X] T021 [P] [US3] Write tests in backend/internal/handlers/api_drawings_test.go: create 201 returns id+marker, defaults tool_type excalidraw; `tool_type:"tldraw"` → 400 `unsupported_tool_type`; bad name → 422 `drawing_name_invalid`; PUT valid scene → 200 and GET returns identical bytes, file committed; PUT non-JSON / wrong type / missing elements → 400 `invalid_scene`; >10MB → 413; GET before scene uploaded → 404; PUT SVG valid → 204 and file stored; PUT non-SVG → 400 `invalid_svg`; unknown drawing → 404; other user's note → 404
- [X] T022 [US3] Implement `APIDrawingCreatePOST`, `APIDrawingGET`, `APIDrawingPUT`, `APIDrawingSVGPUT` in backend/internal/handlers/api_drawings.go reusing `models.CreateDrawing`, `storage.WriteDrawingByID`/`ReadDrawingByID`, `storage.WriteDrawingSVG`, `models.UpdateDrawingTimestamp`, `versioning.CommitFileAs`; call `h.migrateLegacyDrawingIfNeeded` like the UI
- [X] T023 [US3] Register drawing routes under `/api/v1/notes/{slug}/drawings` in backend/cmd/server/main.go
- [X] T024 [US3] Commit: "feat(027): excalidraw drawings JSON API"

---

## Phase 6: User Story 4 — Search and tags (P3)

**Goal**: search + tag list for agents.
**Independent Test**: search a known word → note returned with plain-text snippet; tags returned with counts.

- [X] T025 [P] [US4] Write tests in backend/internal/handlers/api_test.go: search returns matching note with score & plain-text snippet (no HTML tags), `semantic:false` without embedder, empty q → 200 results; tags list names+counts excludes archived
- [X] T026 [US4] Implement `APISearchGET` (via `h.searchNotes`, strip HTML from snippet) and `APITagsGET` (via `models.ListTagsForUser(db, uid, false)`) in backend/internal/handlers/api.go; register routes in backend/cmd/server/main.go
- [X] T027 [US4] Commit: "feat(027): search and tags JSON API"

---

## Phase 7: Polish & Cross-Cutting

- [X] T028 Add testcontainers API auth-boundary test (token creation needs GitHub login, so the round trip is covered by handler tests) in backend/internal/integration/api_test.go (seed a token directly in the container DB or via test-only path consistent with existing integration helpers; create note → drawing → scene → svg → get note shows drawing; revoked token → 401)
- [X] T029 [P] Verify token secrets never appear in logs (request logger logs path only) and add a test asserting `Authorization` is not echoed in any error body in backend/internal/handlers/api_test.go
- [X] T030 Run `make coverage` and add tests until the gate passes for new files
- [X] T031 [P] Update README / docs section "Agent API" pointing to specs/027-agent-api-tokens/contracts/api-v1.md and quickstart
- [X] T032 Execute quickstart.md manually against `make run`; fix discrepancies
- [X] T033 Commit: "test/docs(027): integration test, coverage, docs"

---

## Phase 8: yant-notes Claude skill (follows backend; skill-creator loop)

- [X] T034 Draft .claude/skills/yant-notes/SKILL.md (config via `YANT_URL`/`YANT_TOKEN`, read/search-before-write, markdown conventions: `#tags`, `[[wiki links]]`, `- [ ]` todos with due dates, mermaid, `![[draw:id]]` markers) and references/api.md (from contracts/api-v1.md)
- [X] T035 Add .claude/skills/yant-notes/scripts/yant.py (stdlib-only CLI: me, list, get, create, update, search, tags, attach-drawing) and scripts/excalidraw_svg (scene → SVG renderer) + references/excalidraw.md (scene schema, element templates, layout tips)
- [X] T036 Run skill-creator evals (with/without skill) against a local server, review in eval viewer, iterate
- [X] T037 Commit: "feat(027): yant-notes skill"

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 (blocks everything) → US1, US2, US3, US4.
- US1 (UI) and US2–US4 (API) are independent after Phase 2; tests use tokens created via the model directly.
- US3 depends on US2 only for end-to-end usefulness (marker insertion via note update), not for its tests.
- Phase 7 after all stories; Phase 8 after Phase 7.

### Parallel Opportunities

- T003 ∥ T005 (different packages).
- After Phase 2: T011 (tokens_test.go) ∥ T017 (api_test.go) ∥ T021 (api_drawings_test.go).
- T029 ∥ T031.

## Parallel Example: after Phase 2

```text
Task: T011 tokens page tests (backend/internal/handlers/tokens_test.go)
Task: T017 notes API tests (backend/internal/handlers/api_test.go)
Task: T021 drawings API tests (backend/internal/handlers/api_drawings_test.go)
```

## Implementation Strategy

1. MVP = Phase 2 + US1 + US2 (token + notes CRUD) — already usable by an agent for markdown.
2. Add US3 (drawings) → enables the skill's Excalidraw feature.
3. Add US4 (search/tags) → better agent behaviour.
4. Polish, then build and evaluate the skill.

## Notes

- Never log or echo token secrets.
- Keep HTML handler behaviour unchanged when extracting `persistNoteBody` (T008) — existing tests are the guard.
- Commit only on green (`make test && make lint`).
