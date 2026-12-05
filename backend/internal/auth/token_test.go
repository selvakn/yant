package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testAuthenticator(secret string) (APIIdentity, error) {
	if secret == "yant_good" {
		return APIIdentity{UserID: 7, Username: "alice", TokenID: 3}, nil
	}
	return APIIdentity{}, errors.New("invalid")
}

func runTokenMW(t *testing.T, req *http.Request) (*httptest.ResponseRecorder, APIIdentity, int64) {
	t.Helper()
	var got APIIdentity
	var touched int64
	h := RequireToken(testAuthenticator, func(id int64) { touched = id })(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = APIUser(r)
		w.WriteHeader(http.StatusTeapot)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, got, touched
}

func TestRequireToken_RejectsMissingAndMalformed(t *testing.T) {
	for _, hdr := range []string{"", "yant_good", "Basic yant_good", "Bearer ", "Bearer yant_bad"} {
		req := httptest.NewRequest("GET", "/api/v1/me", nil)
		if hdr != "" {
			req.Header.Set("Authorization", hdr)
		}
		rec, _, touched := runTokenMW(t, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%q: status %d", hdr, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"code":"unauthorized"`) {
			t.Errorf("%q: body %s", hdr, rec.Body.String())
		}
		if rec.Header().Get("WWW-Authenticate") == "" || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%q: headers %v", hdr, rec.Header())
		}
		if touched != 0 {
			t.Errorf("%q: should not touch", hdr)
		}
		if strings.Contains(rec.Body.String(), "yant_") {
			t.Errorf("%q: token echoed", hdr)
		}
	}
}

func TestRequireToken_SetsIdentity(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/v1/me", nil)
	req.Header.Set("Authorization", "bearer yant_good")
	rec, got, touched := runTokenMW(t, req)
	if rec.Code != http.StatusTeapot {
		t.Fatalf("status %d", rec.Code)
	}
	if got.UserID != 7 || got.Username != "alice" || touched != 3 {
		t.Errorf("identity %+v touched %d", got, touched)
	}
}

func TestRequireToken_IgnoresSessionCookie(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/v1/me", nil)
	req.AddCookie(&http.Cookie{Name: "session", Value: "whatever"})
	rec, _, _ := runTokenMW(t, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("cookie-only request status %d", rec.Code)
	}
}

func TestAPIUser_ZeroWithoutContext(t *testing.T) {
	if id := APIUser(httptest.NewRequest("GET", "/", nil)); id.UserID != 0 {
		t.Errorf("expected zero identity, got %+v", id)
	}
}
