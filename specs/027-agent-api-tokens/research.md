# Research: Agent API Tokens (027)

## R1. Token format & storage

- **Decision**: `yant_` + 32 random bytes base62/base32-encoded (≈ 43 chars). Store `sha256(token)` hex in SQLite plus an 8-char display prefix (`yant_ab12…`). Lookup by hash (unique index).
- **Rationale**: High-entropy tokens don't need slow hashing (bcrypt/argon2) — sha256 is the GitHub/Stripe norm and allows O(1) indexed lookup. `yant_` prefix lets secret scanners recognise leaks.
- **Alternatives**: bcrypt (needs id+secret split for lookup, slower, no benefit for random secrets); JWT (stateless, can't revoke without denylist — rejected).

## R2. Where bearer auth applies

- **Decision**: New chi sub-router mounted at `/api/v1` *outside* the session-protected group, with its own `auth.RequireToken` middleware. It never reads the session cookie; HTML routes never read `Authorization`.
- **Rationale**: Prevents CSRF (no ambient cookie auth on API) and keeps the existing session middleware untouched (FR-006).
- **Note**: `auth.SessionManager.LoadAndSave` is global; it is harmless on API routes (no cookie set since session is never written).

## R3. Passing identity to handlers

- **Decision**: `RequireToken` resolves `(userID, username)` and stores them in request context (`auth.WithAPIUser`). API handlers call `auth.APIUser(r)`. Existing `userIDFromSession` is not changed.
- **Rationale**: Minimal blast radius; existing handlers and tests stay as-is.
- **Disabled users**: middleware joins `users.disabled`; disabled → 401 `token_invalid` (FR-008). Deleted users: `api_tokens.user_id` has `ON DELETE CASCADE`.

## R4. Reusing note write logic

- **Decision**: Extract the post-write pipeline duplicated in `NotesCreatePOST` / `noteUpdate` (write file → commit → sync tags/links/todos → embedding) into `h.persistNoteBody(userID, username, note, title, body, verb)`; the HTML handlers and the API both call it.
- **Rationale**: Guarantees API writes behave identically to UI writes (FR-012) without copy-paste drift. This is a justified extraction (two existing call sites + one new), not speculative abstraction.

## R5. Search

- **Decision**: Reuse `h.searchNotes(userID, q, false)` (semantic when enabled, else fuzzy text). Map `SearchResult` to JSON with plain-text snippet (strip `template.HTML` tags via `html.UnescapeString` + tag strip).

## R6. Drawings

- **Decision**: API wraps existing model/storage functions (`models.CreateDrawing`, `storage.WriteDrawingByID`, `storage.WriteDrawingSVG`, `versioning.CommitFileAs`). Only `tool_type: "excalidraw"` accepted in v1 (400 `unsupported_tool_type` otherwise). Scene body limit 10 MB, SVG 5 MB (same as UI).
- **Scene format**: Excalidraw `serializeAsJSON` shape — `{"type":"excalidraw","version":2,"source":...,"elements":[...],"appState":{...},"files":{}}` — the same the browser island writes, so the editor opens agent-made drawings unchanged. Server validates it is JSON with `type == "excalidraw"` and an `elements` array.
- **SVG**: Accepted as `image/svg+xml`; must start with `<svg` or `<?xml` after trimming (basic sanity). Previews are already served with the same rules as browser-generated SVGs.

## R7. Error envelope

- **Decision**: `{"error":{"code":"note_limit_reached","message":"..."}}` with HTTP status; codes: `unauthorized`, `not_found`, `bad_request`, `note_too_large`, `note_limit_reached`, `note_archived`, `unsupported_tool_type`, `token_limit_reached`, `internal`.

## R8. last_used_at write amplification

- **Decision**: Update `last_used_at` only if older than 1 minute (single conditional `UPDATE ... WHERE last_used_at < ?`).

## R9. Token management UI

- **Decision**: Server-rendered page `/settings/tokens` (session-auth) with a plain form (name, optional expiry date) → POST creates and re-renders the page showing the secret once; revoke via `POST /settings/tokens/{id}/revoke` (htmx `hx-post`, falls back to form). Nav link "API tokens" in `base.html`. Audit log entries `token.create`/`token.revoke` via existing `models.WriteAuditLog` (FR-018).
- **Limit**: 20 active tokens per user (`token_limit_reached`).

## R10. Skill-side SVG rendering (informs contract only)

- **Decision**: The skill bundles a Node script that uses `@excalidraw/utils`' `exportToSvg` under jsdom, falling back to a small built-in renderer for rectangles/ellipses/diamonds/arrows/lines/text if the package can't load. Out of scope for backend; the API only needs to accept the SVG.
