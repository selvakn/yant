# Contract: yant Agent API v1

Base path: `/api/v1`. Auth: `Authorization: Bearer yant_...` (required on every endpoint). Session cookies are ignored.
All JSON bodies are UTF-8. Timestamps are RFC3339 UTC.

## Errors

```json
{ "error": { "code": "not_found", "message": "note not found" } }
```

| HTTP | code |
|------|------|
| 400 | `bad_request`, `unsupported_tool_type`, `invalid_scene`, `invalid_svg` |
| 401 | `unauthorized` (missing/unknown/revoked/expired token, disabled user) |
| 404 | `not_found` (also for other users' notes) |
| 409 | `note_archived` (any write — note update, drawing create, scene or SVG upload — to an archived note; reads still work) |
| 413 | `note_too_large` (>5 MB markdown body), `payload_too_large` (JSON request >30 MB, scene >10 MB, svg >5 MB) |
| 422 | `note_limit_reached`, `drawing_name_invalid` |
| 500 | `internal` |

## Shapes

```jsonc
// NoteSummary
{ "slug": "weekly-review", "title": "Weekly review", "tags": ["work"], "archived": false,
  "created_at": "...", "updated_at": "...", "url": "/notes/weekly-review" }

// Note (full)
NoteSummary + { "body": "# Weekly review\n...", "drawings": [Drawing] }

// Drawing
{ "drawing_id": "a1b2c3d4", "display_name": "Architecture", "tool_type": "excalidraw",
  "marker": "![[draw:a1b2c3d4]]", "created_at": "...", "updated_at": "..." }
```

## Endpoints

### `GET /api/v1/me`
→ 200 `{ "username": "selvakn" }` — token check.

### `GET /api/v1/notes?tag=<tag>`
→ 200 `{ "notes": [NoteSummary] }` — active notes, most recently updated first.

### `GET /api/v1/notes/{slug}`
→ 200 `Note` (works for archived notes; `archived: true`). 404 otherwise.

### `POST /api/v1/notes`
Body `{ "title": "string", "body": "markdown" }` (title defaults to "Untitled Note").
→ 201 `Note`. Errors: 413 `note_too_large`, 422 `note_limit_reached`.

### `PUT /api/v1/notes/{slug}`
Body `{ "title"?: "string", "body"?: "markdown" }` — omitted fields keep current value. Slug never changes.
→ 200 `Note`. Errors: 404, 409 `note_archived`, 413.

### `GET /api/v1/search?q=<query>`
→ 200 `{ "results": [ NoteSummary + { "score": 87, "snippet": "plain text…" } ], "semantic": true|false }`

### `GET /api/v1/tags`
→ 200 `{ "tags": [ { "name": "work", "count": 4 } ] }`

### `POST /api/v1/notes/{slug}/drawings`
Body `{ "display_name": "Architecture", "tool_type": "excalidraw" }` (`tool_type` defaults to `excalidraw`; anything else → 400 `unsupported_tool_type` in v1).
→ 201 `Drawing`. Creating the record does **not** edit the note body; insert `marker` yourself.

### `GET /api/v1/notes/{slug}/drawings/{drawingID}`
→ 200 scene JSON (`application/json`), exactly as stored. 404 if no record or no scene yet.

### `PUT /api/v1/notes/{slug}/drawings/{drawingID}`
Body: Excalidraw scene JSON — `{"type":"excalidraw","version":2,"source":"...","elements":[...],"appState":{...},"files":{}}`.
→ 200 `Drawing`. Errors: 400 `invalid_scene` (not JSON / `type` ≠ `excalidraw` / no `elements` array), 413.

### `PUT /api/v1/notes/{slug}/drawings/{drawingID}/svg`
Body: SVG document (`Content-Type: image/svg+xml`).
→ 204. Errors: 400 `invalid_svg`, 409, 413.
The SVG is parsed (entities decoded) and must pass an allowlist: a single `<svg>` root; drawing elements only (no `script`, `foreignObject`, `a`, `animate`/`set`, HTML); no `on*` attributes; `href` only to `#fragments` or raster `data:image/(png|jpeg|gif|webp)` URLs; CSS without `@import` or non-data `url()`; no DOCTYPE.

## Session-auth routes (token management UI, HTML)

- `GET /settings/tokens` — list tokens.
- `POST /settings/tokens` — form `name`, `expires_on` (YYYY-MM-DD, optional) → re-render with one-time secret.
- `POST /settings/tokens/{id}/revoke` — revoke; redirects/HX-Redirect to `/settings/tokens`.
