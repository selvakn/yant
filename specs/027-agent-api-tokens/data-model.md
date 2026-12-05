# Data Model: Agent API Tokens (027)

## New table: `api_tokens`

Added in `migrateSchema` (idempotent `CREATE TABLE IF NOT EXISTS`). Derived/auth data only — notes remain Markdown files (Principle I).

| Column        | Type    | Notes |
|---------------|---------|-------|
| id            | INTEGER | PK autoincrement |
| user_id       | INTEGER | NOT NULL, `REFERENCES users(id) ON DELETE CASCADE` |
| name          | TEXT    | NOT NULL, 1–100 chars, trimmed |
| prefix        | TEXT    | NOT NULL, first 12 chars of token (`yant_` + 7) for display |
| token_hash    | TEXT    | NOT NULL UNIQUE, hex sha256 of full token |
| created_at    | TEXT    | RFC3339 UTC |
| expires_at    | TEXT    | NULL = never; RFC3339 UTC end-of-day |
| last_used_at  | TEXT    | NULL until first use |
| revoked_at    | TEXT    | NULL = active |

Indexes: `idx_api_tokens_user (user_id)`; unique on `token_hash`.

### Validation

- `name`: required, ≤100 chars.
- `expires_at`: optional date; must be in the future at creation.
- Max 20 active (non-revoked, non-expired) tokens per user.

### States

`active` → (`revoked` via user action) | (`expired` when now ≥ expires_at). Revoked/expired are terminal; rows are kept for display/audit.

### Authentication rule

Token valid iff: hash matches a row AND `revoked_at IS NULL` AND (`expires_at IS NULL OR expires_at > now`) AND owning user exists and `disabled = 0`.

## Go model (`internal/models/tokens.go`)

```go
type APIToken struct {
    ID         int64
    UserID     int64
    Name       string
    Prefix     string
    CreatedAt  time.Time
    ExpiresAt  *time.Time
    LastUsedAt *time.Time
    RevokedAt  *time.Time
}

func CreateAPIToken(db *DB, userID int64, name string, expiresAt *time.Time) (tok *APIToken, secret string, err error)
func ListAPITokens(db *DB, userID int64) ([]APIToken, error)
func RevokeAPIToken(db *DB, userID, tokenID int64) error           // ErrNotFound if not owner's
func AuthenticateAPIToken(db *DB, secret string) (tok *APIToken, username string, err error)
func TouchAPIToken(db *DB, tokenID int64)                           // throttled last_used_at
var ErrTokenLimitReached, ErrTokenInvalid
```

## Existing entities used (unchanged)

- **Note** (`notes` + `<userID>/<slug>.md`), **NoteDrawing** (`note_drawings` + `<userID>/<slug>--<drawingID>.excalidraw.json` + SVG preview), **TagCount**, **SearchResult**, **admin_audit_log**.
