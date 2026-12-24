package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNewRefusesWhatIsNoTenantURLOrToken(t *testing.T) {
	for _, bad := range []struct{ endpoint, token string }{
		{"acme.excubio.example", "exk_x"},
		{"ftp://acme.excubio.example", "exk_x"},
		{"https://acme.excubio.example/api", "exk_x"},
		{"https://acme.excubio.example", "exd_device"},
	} {
		if _, err := New(bad.endpoint, bad.token, "t"); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	if _, err := New("https://acme.excubio.example/", "exk_x", "t"); err != nil {
		t.Error(err)
	}
}

// A write is retried on 503 and idempotency.in_progress with the same
// Idempotency-Key, and the token goes as a bearer.
func TestWritesRetryWithOneIdempotencyKey(t *testing.T) {
	var mu sync.Mutex
	var keys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer exk_t" {
			t.Errorf("authorization %q", r.Header.Get("Authorization"))
		}
		keys = append(keys, r.Header.Get("Idempotency-Key"))
		w.Header().Set("Content-Type", "application/problem+json")
		switch len(keys) {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"type":"about:blank","title":"Service Unavailable","status":503,"code":"service.unavailable"}`)
		case 2:
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"type":"about:blank","title":"Conflict","status":409,"code":"idempotency.in_progress"}`)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"slug":"ops","name":"Operations","mail":null,"idp_group":null,"members":[],"rotations":[]}`)
		}
	}))
	defer srv.Close()
	c, err := New(srv.URL, "exk_t", "t")
	if err != nil {
		t.Fatal(err)
	}
	c.Backoff = time.Millisecond
	team, err := c.CreateTeam(context.Background(), Team{Slug: "ops", Name: "Operations"})
	if err != nil {
		t.Fatal(err)
	}
	if team.Name != "Operations" || len(keys) != 3 || keys[0] == "" || keys[0] != keys[1] || keys[1] != keys[2] {
		t.Fatalf("%+v %v", team, keys)
	}
}

// Another problem is not retried and reads as the API's code and detail.
func TestProblemsReadWithCodeDetailAndRequest(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "title": "Unprocessable Entity", "status": 422, "code": "rotation.not_member", "request_id": "r-1"})
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "exk_t", "t")
	_, err := c.CreateRotation(context.Background(), "ops", Rotation{Slug: "p"})
	if err == nil || calls != 1 {
		t.Fatalf("%v after %d calls", err, calls)
	}
	for _, want := range []string{"POST /api/v1/teams/ops/rotations: 422 rotation.not_member", "not a member of the team", "[request r-1]"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q lacks %q", err, want)
		}
	}
	if NotFound(err) {
		t.Error("not a 404")
	}
}

// What the API reads but doesn't take is not sent.
func TestRotationsAreSentWithoutReadOnlyFields(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.Header.Get("If-Match") != `"7"` {
			t.Errorf("If-Match %q", r.Header.Get("If-Match"))
		}
		_, _ = io.WriteString(w, `{"version":"8","slug":"p","name":"P","timezone":"UTC","layers":[]}`)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "exk_t", "t")
	r := Rotation{Version: "7", Slug: "p", Handset: &Handset{NumberMasked: "+••••42", MediaChain: []HandsetStep{{Medium: "sms", Wait: "0m"}}}}
	out, err := c.ReplaceRotation(context.Background(), "ops", r, r.Version)
	if err != nil || out.Version != "8" {
		t.Fatal(out, err)
	}
	if _, ok := body["version"]; ok {
		t.Error("version sent")
	}
	if _, ok := body["handset"].(map[string]any)["number_masked"]; ok {
		t.Error("number_masked sent")
	}
	if r.Handset.NumberMasked == "" {
		t.Error("the caller's rotation changed")
	}
}

func TestPersonLookupNeedsExactlyOne(t *testing.T) {
	items := `[]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("email") != "a@example.com" {
			t.Errorf("query %q", r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, `{"items":`+items+`,"next_cursor":null}`)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "exk_t", "t")
	if _, err := c.FindPerson(context.Background(), "a@example.com"); err == nil || !strings.Contains(err.Error(), "first login") {
		t.Errorf("none: %v", err)
	}
	items = `[{"id":"1","display_name":"A","email":"a@example.com"},{"id":"2","display_name":"A","email":"a@example.com"}]`
	if _, err := c.FindPerson(context.Background(), "a@example.com"); err == nil || !strings.Contains(err.Error(), "2 people") {
		t.Errorf("two: %v", err)
	}
	items = `[{"id":"1","display_name":"A","email":"a@example.com"}]`
	if p, err := c.FindPerson(context.Background(), "a@example.com"); err != nil || p.ID != "1" {
		t.Errorf("one: %v %v", p, err)
	}
}

func TestNewWithCARejectsMissingOrInvalidPEM(t *testing.T) {
	if _, err := NewWithCA("https://acme.excubio.example", "exk_x", "t", "/nonexistent/ca.pem"); err == nil {
		t.Fatal("expected error for missing ca_cert_file")
	}
	bad := filepath.Join(t.TempDir(), "bad.pem")
	if err := os.WriteFile(bad, []byte("not-a-cert"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewWithCA("https://acme.excubio.example", "exk_x", "t", bad); err == nil {
		t.Fatal("expected error for invalid PEM ca_cert_file")
	}
}

func TestServiceAccountImportRejectsOtherUserKinds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		kind := strings.TrimPrefix(r.URL.Path, "/api/v1/users/")
		_ = json.NewEncoder(w).Encode(map[string]string{"kind": kind})
	}))
	defer srv.Close()
	c, err := New(srv.URL, "exk_test", "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"service", "oidc", "local", "unknown"} {
		if _, err := c.GetServiceAccount(t.Context(), kind); (err == nil) != (kind == "service") {
			t.Errorf("kind %s: %v", kind, err)
		}
	}
}
