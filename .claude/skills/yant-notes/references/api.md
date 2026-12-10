# yant Agent API v1 (summary)

The canonical contract is `specs/027-agent-api-tokens/contracts/api-v1.md` in the yant repo. Use `scripts/yant.py` unless you need something it doesn't cover.

- **Base path**: `$YANT_URL/api/v1`
- **Auth**: `Authorization: Bearer $YANT_TOKEN`. Session cookies are not accepted.
- **Errors**: `{"error": {"code": "...", "message": "..."}}`

| Method & path | Body | Success |
|---|---|---|
| `GET /me` | | `{"username"}` |
| `GET /notes?tag=` | | `{"notes": [NoteSummary]}`: active notes, newest first |
| `GET /notes/{slug}` | | `Note` (also works for archived notes) |
| `POST /notes` | `{"title","body"}` | 201 `Note` |
| `PUT /notes/{slug}` | `{"title"?, "body"?}` (omitted fields are kept) | `Note` |
| `GET /search?q=` | | `{"results": [NoteSummary + score, snippet], "semantic": bool}` |
| `GET /tags` | | `{"tags": [{"name","count"}]}` |
| `POST /notes/{slug}/drawings` | `{"display_name", "tool_type":"excalidraw"}` | 201 `Drawing`; the note body is not changed |
| `GET /notes/{slug}/drawings/{id}` | | the scene JSON verbatim (404 until uploaded) |
| `PUT /notes/{slug}/drawings/{id}` | Excalidraw scene JSON (≤10 MB) | `Drawing` |
| `PUT /notes/{slug}/drawings/{id}/svg` | SVG (`image/svg+xml`, ≤5 MB; drawing elements only, no scripts or event handlers; `<a>` links to http(s)/mailto open in a new tab; other `href`s only to `#id` or image data URLs). The server stores a sanitized copy | 204 |

- **NoteSummary**: `slug, title, tags[], archived, created_at, updated_at, url`
- **Note**: NoteSummary plus `body` (raw markdown) and `drawings[]`
- **Drawing**: `drawing_id, display_name, tool_type, marker ("![[draw:id]]"), created_at, updated_at`

Error codes:

- 400: `bad_request`, `unsupported_tool_type`, `invalid_scene`, `invalid_svg`
- 401: `unauthorized`
- 404: `not_found` (also returned for other users' notes)
- 409: `note_archived` (any write to an archived note, including drawings)
- 413: `note_too_large` (body over 5 MB) or `payload_too_large`
- 422: `note_limit_reached`, `drawing_name_invalid`

The slug is fixed at creation, so renaming a note's title keeps its slug. Every write is committed to the note's Git history as the token owner.
