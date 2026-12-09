package handlers_test

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/selvakn/yant/internal/models"
)

var secretRe = regexp.MustCompile(`yant_[a-z2-7]{40,}`)

func TestTokensPage_RequiresLogin(t *testing.T) {
	app := newTestApp(t)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(app.url("/settings/tokens"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Errorf("status %d", resp.StatusCode)
	}
}

func TestTokensPage_CreateShowsSecretOnce(t *testing.T) {
	app := newTestApp(t)
	app.login(t, "alice")

	body := bodyStr(t, app.get(t, "/settings/tokens"))
	if !strings.Contains(body, "No tokens yet") {
		t.Error("expected empty state")
	}

	resp := app.postForm(t, "/settings/tokens", url.Values{"name": {"claude-laptop"}})
	if resp.StatusCode != 200 {
		t.Fatalf("create status %d", resp.StatusCode)
	}
	body = bodyStr(t, resp)
	secrets := secretRe.FindAllString(body, -1)
	if len(secrets) != 1 {
		t.Fatalf("expected exactly one secret on page, got %d", len(secrets))
	}
	secret := secrets[0]

	// works against the API
	if status, b := app.api(t, secret, "GET", "/api/v1/me", nil); status != 200 {
		t.Fatalf("api/me with new token: %d %s", status, b)
	}

	// reload never shows the secret
	body = bodyStr(t, app.get(t, "/settings/tokens"))
	if strings.Contains(body, secret) || secretRe.MatchString(body) {
		t.Error("secret visible after reload")
	}
	if !strings.Contains(body, "claude-laptop") || !strings.Contains(body, secret[:12]) {
		t.Error("expected name and prefix in list")
	}

	// audit log
	var n int
	app.db.QueryRow(`SELECT COUNT(*) FROM admin_audit_log WHERE action='token.create' AND admin_username='alice' AND details='claude-laptop'`).Scan(&n)
	if n != 1 {
		t.Errorf("audit rows %d", n)
	}
}

func TestTokensPage_CreateWithExpiry(t *testing.T) {
	app := newTestApp(t)
	app.login(t, "alice")
	day := time.Now().AddDate(0, 0, 3).Format("2006-01-02")
	resp := app.postForm(t, "/settings/tokens", url.Values{"name": {"temp"}, "expires_on": {day}})
	body := bodyStr(t, resp)
	if resp.StatusCode != 200 || !strings.Contains(body, day) {
		t.Fatalf("status %d; expiry not shown", resp.StatusCode)
	}
}

func TestTokensPage_Validation(t *testing.T) {
	app := newTestApp(t)
	app.login(t, "alice")

	cases := []struct {
		name string
		vals url.Values
		code int
	}{
		{"empty name", url.Values{"name": {""}}, 400},
		{"bad date", url.Values{"name": {"x"}, "expires_on": {"tomorrow"}}, 400},
		{"past date", url.Values{"name": {"x"}, "expires_on": {"2001-01-01"}}, 400},
	}
	for _, c := range cases {
		resp := app.postForm(t, "/settings/tokens", c.vals)
		body := bodyStr(t, resp)
		if resp.StatusCode != c.code {
			t.Errorf("%s: status %d", c.name, resp.StatusCode)
		}
		if !strings.Contains(body, "token-form-error") || secretRe.MatchString(body) {
			t.Errorf("%s: expected form error and no secret", c.name)
		}
	}
}

func TestTokensPage_Limit(t *testing.T) {
	app := newTestApp(t)
	app.login(t, "alice")
	u, _ := models.GetUserByUsername(app.db, "alice")
	for i := 0; i < models.MaxActiveTokensPerUser; i++ {
		models.CreateAPIToken(app.db, u.ID, fmt.Sprintf("t%d", i), nil)
	}
	resp := app.postForm(t, "/settings/tokens", url.Values{"name": {"one-more"}})
	body := bodyStr(t, resp)
	if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Revoke one") {
		t.Errorf("status %d", resp.StatusCode)
	}
}

func TestTokensPage_Revoke(t *testing.T) {
	app := newTestApp(t)
	app.login(t, "alice")
	u, _ := models.GetUserByUsername(app.db, "alice")
	tok, secret, _ := models.CreateAPIToken(app.db, u.ID, "laptop", nil)

	resp := app.postForm(t, fmt.Sprintf("/settings/tokens/%d/revoke", tok.ID), nil)
	body := bodyStr(t, resp)
	if resp.StatusCode != 200 || !strings.Contains(body, "revoked") {
		t.Fatalf("revoke status %d", resp.StatusCode)
	}
	if status, _ := app.api(t, secret, "GET", "/api/v1/me", nil); status != 401 {
		t.Errorf("revoked token still works: %d", status)
	}
	var n int
	app.db.QueryRow(`SELECT COUNT(*) FROM admin_audit_log WHERE action='token.revoke'`).Scan(&n)
	if n != 1 {
		t.Errorf("audit rows %d", n)
	}
}

func TestTokensPage_RevokeHTMX(t *testing.T) {
	app := newTestApp(t)
	app.login(t, "alice")
	u, _ := models.GetUserByUsername(app.db, "alice")
	tok, _, _ := models.CreateAPIToken(app.db, u.ID, "laptop", nil)

	req, _ := http.NewRequest("POST", app.url(fmt.Sprintf("/settings/tokens/%d/revoke", tok.ID)), nil)
	req.Header.Set("HX-Request", "true")
	resp, err := app.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("HX-Redirect") != "/settings/tokens" {
		t.Errorf("status %d redirect %q", resp.StatusCode, resp.Header.Get("HX-Redirect"))
	}
}

func TestTokensPage_RevokeOtherUsersToken404(t *testing.T) {
	app := newTestApp(t)
	bob, _ := models.GetOrCreateUser(app.db, "bob")
	tok, secret, _ := models.CreateAPIToken(app.db, bob.ID, "bob", nil)
	app.login(t, "alice")

	for _, path := range []string{fmt.Sprintf("/settings/tokens/%d/revoke", tok.ID), "/settings/tokens/abc/revoke"} {
		resp := app.postForm(t, path, nil)
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		}
	}
	if status, _ := app.api(t, secret, "GET", "/api/v1/me", nil); status != 200 {
		t.Error("bob's token should still work")
	}
}
