package models

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// APITokenPrefix marks yant personal access tokens so leaked values are recognisable.
const APITokenPrefix = "yant_"

// MaxActiveTokensPerUser caps the number of usable (non-revoked, non-expired) tokens.
const MaxActiveTokensPerUser = 20

const maxTokenNameLength = 100

// touchInterval throttles last_used_at writes.
const touchInterval = time.Minute

var (
	ErrTokenLimitReached = errors.New("token limit reached")
	ErrTokenInvalid      = errors.New("invalid token")
	ErrTokenNotFound     = errors.New("token not found")
)

// APIToken is a personal access token's metadata (the secret is never stored).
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

// Active reports whether the token can currently authenticate.
func (t APIToken) Active(now time.Time) bool {
	return t.RevokedAt == nil && (t.ExpiresAt == nil || t.ExpiresAt.After(now))
}

// Status returns "active", "revoked" or "expired".
func (t APIToken) Status(now time.Time) string {
	switch {
	case t.RevokedAt != nil:
		return "revoked"
	case t.ExpiresAt != nil && !t.ExpiresAt.After(now):
		return "expired"
	default:
		return "active"
	}
}

func hashToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func newTokenSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
	return APITokenPrefix + strings.ToLower(enc), nil
}

// CreateAPIToken creates a token for userID and returns its metadata plus the
// one-time secret. expiresAt, if non-nil, must be in the future.
func CreateAPIToken(db *DB, userID int64, name string, expiresAt *time.Time) (*APIToken, string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > maxTokenNameLength {
		return nil, "", fmt.Errorf("token name must be 1-%d characters", maxTokenNameLength)
	}
	now := time.Now().UTC()
	if expiresAt != nil && !expiresAt.After(now) {
		return nil, "", errors.New("expiry must be in the future")
	}

	secret, err := newTokenSecret()
	if err != nil {
		return nil, "", err
	}
	prefix := secret[:len(APITokenPrefix)+7]

	var exp any
	if expiresAt != nil {
		exp = expiresAt.UTC().Format(time.RFC3339)
	}

	// Count and insert in one transaction so concurrent requests can't both
	// pass the cap (the pool has a single connection, held for the tx).
	tx, err := db.Begin()
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback() //nolint:errcheck

	var active int
	err = tx.QueryRow(`SELECT COUNT(*) FROM api_tokens
		WHERE user_id = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)`,
		userID, now.Format(time.RFC3339)).Scan(&active)
	if err != nil {
		return nil, "", err
	}
	if active >= MaxActiveTokensPerUser {
		return nil, "", ErrTokenLimitReached
	}

	res, err := tx.Exec(`INSERT INTO api_tokens(user_id, name, prefix, token_hash, created_at, expires_at)
		VALUES(?, ?, ?, ?, ?, ?)`, userID, name, prefix, hashToken(secret), now.Format(time.RFC3339), exp)
	if err != nil {
		return nil, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", err
	}
	id, _ := res.LastInsertId()
	tok := &APIToken{ID: id, UserID: userID, Name: name, Prefix: prefix, CreatedAt: now.Truncate(time.Second)}
	if expiresAt != nil {
		e := expiresAt.UTC().Truncate(time.Second)
		tok.ExpiresAt = &e
	}
	return tok, secret, nil
}

const tokenColumns = `id, user_id, name, prefix, created_at, expires_at, last_used_at, revoked_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAPIToken(s rowScanner) (*APIToken, error) {
	var t APIToken
	var created string
	var expires, lastUsed, revoked sql.NullString
	if err := s.Scan(&t.ID, &t.UserID, &t.Name, &t.Prefix, &created, &expires, &lastUsed, &revoked); err != nil {
		return nil, err
	}
	t.CreatedAt, _ = time.Parse(time.RFC3339, created)
	t.ExpiresAt = parseNullTime(expires)
	t.LastUsedAt = parseNullTime(lastUsed)
	t.RevokedAt = parseNullTime(revoked)
	return &t, nil
}

func parseNullTime(s sql.NullString) *time.Time {
	if !s.Valid {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s.String)
	if err != nil {
		return nil
	}
	return &t
}

// ListAPITokens returns all of a user's tokens, newest first.
func ListAPITokens(db *DB, userID int64) ([]APIToken, error) {
	rows, err := db.Query(`SELECT `+tokenColumns+` FROM api_tokens WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		t, err := scanAPIToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// GetAPIToken returns one of the user's tokens, or ErrTokenNotFound.
func GetAPIToken(db *DB, userID, tokenID int64) (*APIToken, error) {
	t, err := scanAPIToken(db.QueryRow(`SELECT `+tokenColumns+` FROM api_tokens WHERE id = ? AND user_id = ?`, tokenID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTokenNotFound
	}
	return t, err
}

// RevokeAPIToken revokes one of the user's tokens. Revoking an already revoked
// token is a no-op. Returns ErrTokenNotFound if the token isn't the user's.
func RevokeAPIToken(db *DB, userID, tokenID int64) error {
	if _, err := GetAPIToken(db, userID, tokenID); err != nil {
		return err
	}
	_, err := db.Exec(`UPDATE api_tokens SET revoked_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL`,
		time.Now().UTC().Format(time.RFC3339), tokenID, userID)
	return err
}

// AuthenticateAPIToken resolves a secret to its active token and owner's username.
// Unknown, revoked, expired tokens and tokens of disabled users yield ErrTokenInvalid.
func AuthenticateAPIToken(db *DB, secret string) (*APIToken, string, error) {
	if !strings.HasPrefix(secret, APITokenPrefix) {
		return nil, "", ErrTokenInvalid
	}
	row := db.QueryRow(`SELECT t.id, t.user_id, t.name, t.prefix, t.created_at, t.expires_at, t.last_used_at, t.revoked_at,
			u.username, u.disabled
		FROM api_tokens t JOIN users u ON u.id = t.user_id
		WHERE t.token_hash = ?`, hashToken(secret))
	var t APIToken
	var created, username string
	var expires, lastUsed, revoked sql.NullString
	var disabled bool
	err := row.Scan(&t.ID, &t.UserID, &t.Name, &t.Prefix, &created, &expires, &lastUsed, &revoked, &username, &disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrTokenInvalid
	}
	if err != nil {
		return nil, "", err
	}
	t.CreatedAt, _ = time.Parse(time.RFC3339, created)
	t.ExpiresAt = parseNullTime(expires)
	t.LastUsedAt = parseNullTime(lastUsed)
	t.RevokedAt = parseNullTime(revoked)
	if disabled || !t.Active(time.Now().UTC()) {
		return nil, "", ErrTokenInvalid
	}
	return &t, username, nil
}

// TouchAPIToken records token use, at most once per touchInterval.
func TouchAPIToken(db *DB, tokenID int64) {
	now := time.Now().UTC()
	_, _ = db.Exec(`UPDATE api_tokens SET last_used_at = ?
		WHERE id = ? AND (last_used_at IS NULL OR last_used_at < ?)`,
		now.Format(time.RFC3339), tokenID, now.Add(-touchInterval).Format(time.RFC3339))
}
