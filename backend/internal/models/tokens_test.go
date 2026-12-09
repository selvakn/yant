package models_test

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/selvakn/yant/internal/models"
)

func newUser(t *testing.T, db *models.DB, name string) *models.User {
	t.Helper()
	u, err := models.GetOrCreateUser(db, name)
	if err != nil {
		t.Fatalf("user: %v", err)
	}
	return u
}

func TestCreateAPIToken_ReturnsSecretAndStoresOnlyHash(t *testing.T) {
	db := openTestDB(t)
	u := newUser(t, db, "alice")

	tok, secret, err := models.CreateAPIToken(db, u.ID, "  laptop  ", nil)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.HasPrefix(secret, "yant_") || len(secret) < 40 {
		t.Fatalf("unexpected secret %q", secret)
	}
	if tok.Name != "laptop" {
		t.Errorf("name not trimmed: %q", tok.Name)
	}
	if !strings.HasPrefix(secret, tok.Prefix) || len(tok.Prefix) != 12 {
		t.Errorf("prefix %q should be first 12 chars of secret", tok.Prefix)
	}
	var hash string
	if err := db.QueryRow(`SELECT token_hash FROM api_tokens WHERE id = ?`, tok.ID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash == secret || strings.Contains(hash, secret) {
		t.Error("secret stored in recoverable form")
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM api_tokens WHERE token_hash = ? OR prefix = ?`, secret, secret).Scan(&n)
	if n != 0 {
		t.Error("secret found in table")
	}
}

func TestCreateAPIToken_Validation(t *testing.T) {
	db := openTestDB(t)
	u := newUser(t, db, "alice")

	if _, _, err := models.CreateAPIToken(db, u.ID, "   ", nil); err == nil {
		t.Error("expected error for empty name")
	}
	if _, _, err := models.CreateAPIToken(db, u.ID, strings.Repeat("x", 101), nil); err == nil {
		t.Error("expected error for long name")
	}
	past := time.Now().Add(-time.Hour)
	if _, _, err := models.CreateAPIToken(db, u.ID, "old", &past); err == nil {
		t.Error("expected error for past expiry")
	}
	future := time.Now().Add(48 * time.Hour)
	tok, _, err := models.CreateAPIToken(db, u.ID, "future", &future)
	if err != nil || tok.ExpiresAt == nil {
		t.Fatalf("future expiry: %v %v", tok, err)
	}
}

func TestCreateAPIToken_Limit(t *testing.T) {
	db := openTestDB(t)
	u := newUser(t, db, "alice")
	var first *models.APIToken
	for i := 0; i < models.MaxActiveTokensPerUser; i++ {
		tok, _, err := models.CreateAPIToken(db, u.ID, "t", nil)
		if err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
		if first == nil {
			first = tok
		}
	}
	if _, _, err := models.CreateAPIToken(db, u.ID, "t", nil); !errors.Is(err, models.ErrTokenLimitReached) {
		t.Fatalf("expected limit error, got %v", err)
	}
	// Revoked tokens don't count.
	if err := models.RevokeAPIToken(db, u.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := models.CreateAPIToken(db, u.ID, "t", nil); err != nil {
		t.Fatalf("after revoke: %v", err)
	}
}

func TestListAndRevokeAPITokens(t *testing.T) {
	db := openTestDB(t)
	alice := newUser(t, db, "alice")
	bob := newUser(t, db, "bob")

	a1, _, _ := models.CreateAPIToken(db, alice.ID, "one", nil)
	a2, _, _ := models.CreateAPIToken(db, alice.ID, "two", nil)
	b1, _, _ := models.CreateAPIToken(db, bob.ID, "bob", nil)

	list, err := models.ListAPITokens(db, alice.ID)
	if err != nil || len(list) != 2 || list[0].ID != a2.ID || list[1].ID != a1.ID {
		t.Fatalf("list newest-first: %+v %v", list, err)
	}
	if list[0].Status(time.Now()) != "active" {
		t.Error("expected active")
	}

	if err := models.RevokeAPIToken(db, alice.ID, b1.ID); !errors.Is(err, models.ErrTokenNotFound) {
		t.Errorf("revoking other user's token: %v", err)
	}
	if err := models.RevokeAPIToken(db, alice.ID, a1.ID); err != nil {
		t.Fatal(err)
	}
	if err := models.RevokeAPIToken(db, alice.ID, a1.ID); err != nil {
		t.Errorf("second revoke should be no-op: %v", err)
	}
	got, _ := models.GetAPIToken(db, alice.ID, a1.ID)
	if got.RevokedAt == nil || got.Status(time.Now()) != "revoked" {
		t.Errorf("expected revoked: %+v", got)
	}
}

func TestAuthenticateAPIToken(t *testing.T) {
	db := openTestDB(t)
	u := newUser(t, db, "alice")
	tok, secret, _ := models.CreateAPIToken(db, u.ID, "laptop", nil)

	got, username, err := models.AuthenticateAPIToken(db, secret)
	if err != nil || got.ID != tok.ID || got.UserID != u.ID || username != "alice" {
		t.Fatalf("auth: %+v %q %v", got, username, err)
	}

	for _, bad := range []string{"", "nope", "yant_unknown", strings.ToUpper(secret)} {
		if _, _, err := models.AuthenticateAPIToken(db, bad); !errors.Is(err, models.ErrTokenInvalid) {
			t.Errorf("%q: expected invalid, got %v", bad, err)
		}
	}

	// expired
	db.Exec(`UPDATE api_tokens SET expires_at = ? WHERE id = ?`, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), tok.ID)
	if _, _, err := models.AuthenticateAPIToken(db, secret); !errors.Is(err, models.ErrTokenInvalid) {
		t.Errorf("expired: %v", err)
	}
	got2, _ := models.GetAPIToken(db, u.ID, tok.ID)
	if got2.Status(time.Now()) != "expired" {
		t.Errorf("status: %s", got2.Status(time.Now()))
	}
	db.Exec(`UPDATE api_tokens SET expires_at = NULL WHERE id = ?`, tok.ID)

	// disabled user
	models.DisableUser(db, u.ID)
	if _, _, err := models.AuthenticateAPIToken(db, secret); !errors.Is(err, models.ErrTokenInvalid) {
		t.Errorf("disabled: %v", err)
	}
	models.EnableUser(db, u.ID)

	// revoked
	models.RevokeAPIToken(db, u.ID, tok.ID)
	if _, _, err := models.AuthenticateAPIToken(db, secret); !errors.Is(err, models.ErrTokenInvalid) {
		t.Errorf("revoked: %v", err)
	}
}

func TestTouchAPIToken_Throttled(t *testing.T) {
	db := openTestDB(t)
	u := newUser(t, db, "alice")
	tok, _, _ := models.CreateAPIToken(db, u.ID, "laptop", nil)

	models.TouchAPIToken(db, tok.ID)
	first, _ := models.GetAPIToken(db, u.ID, tok.ID)
	if first.LastUsedAt == nil {
		t.Fatal("expected last_used_at set")
	}

	old := time.Now().Add(-30 * time.Second).UTC().Format(time.RFC3339)
	db.Exec(`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, old, tok.ID)
	models.TouchAPIToken(db, tok.ID)
	var v string
	db.QueryRow(`SELECT last_used_at FROM api_tokens WHERE id = ?`, tok.ID).Scan(&v)
	if v != old {
		t.Errorf("touch within interval should not update: %s vs %s", v, old)
	}

	older := time.Now().Add(-2 * time.Minute).UTC().Format(time.RFC3339)
	db.Exec(`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, older, tok.ID)
	models.TouchAPIToken(db, tok.ID)
	db.QueryRow(`SELECT last_used_at FROM api_tokens WHERE id = ?`, tok.ID).Scan(&v)
	if v == older {
		t.Error("touch after interval should update")
	}
}

func TestDeleteUserCascade_RemovesTokens(t *testing.T) {
	db := openTestDB(t)
	u := newUser(t, db, "alice")
	_, secret, _ := models.CreateAPIToken(db, u.ID, "laptop", nil)
	if err := models.DeleteUserCascade(db, u.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM api_tokens`).Scan(&n)
	if n != 0 {
		t.Errorf("tokens remain: %d", n)
	}
	if _, _, err := models.AuthenticateAPIToken(db, secret); !errors.Is(err, models.ErrTokenInvalid) {
		t.Errorf("deleted user token: %v", err)
	}
}

func TestCreateAPIToken_ConcurrentRequestsRespectLimit(t *testing.T) {
	db := openTestDB(t)
	u := newUser(t, db, "alice")
	for i := 0; i < models.MaxActiveTokensPerUser-1; i++ {
		if _, _, err := models.CreateAPIToken(db, u.ID, "t", nil); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := models.CreateAPIToken(db, u.ID, "race", nil)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	ok := 0
	for err := range errs {
		if err == nil {
			ok++
		} else if !errors.Is(err, models.ErrTokenLimitReached) {
			t.Errorf("unexpected error: %v", err)
		}
	}
	if ok != 1 {
		t.Errorf("expected exactly 1 concurrent create to succeed, got %d", ok)
	}
	toks, _ := models.ListAPITokens(db, u.ID)
	if len(toks) != models.MaxActiveTokensPerUser {
		t.Errorf("tokens: %d", len(toks))
	}
}
