package client

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestServiceAccountToken(t *testing.T) {
	const id = "00000000-0000-0000-0000-000000000001"
	expires, selector := "2030-01-01T00:00:00Z", "team=ops"
	var revoked bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Idempotency-Key") != "" || r.Header.Get("Authorization") == "" {
			t.Error("unexpected token request headers")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/tokens":
			var body map[string]any
			want := map[string]any{"service_account": id, "name": "bot", "roles": []any{"viewer"}, "selector": selector, "expires_at": expires}
			if json.NewDecoder(r.Body).Decode(&body) != nil || !reflect.DeepEqual(body, want) {
				t.Error("wrong service account token request")
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "token": "one-time", "created_at": "2026-01-01T00:00:00Z"})
		case "DELETE /api/v1/tokens/" + id:
			revoked = true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "exk_test", "test")
	out, err := c.CreateServiceAccountToken(t.Context(), ServiceAccountTokenRequest{
		ServiceAccount: id, Name: "bot", Roles: []string{"viewer"}, Selector: &selector, ExpiresAt: &expires,
	})
	if err != nil || out.ID != id || out.Token != "one-time" || out.CreatedAt != "2026-01-01T00:00:00Z" {
		t.Fatal("invalid mint response")
	}
	if err := c.RevokeServiceAccountToken(t.Context(), out.ID); err != nil || !revoked {
		t.Fatal("revocation failed", err)
	}
}

func TestGetServiceAccountToken(t *testing.T) {
	const sa = "00000000-0000-0000-0000-000000000001"
	const tok1 = "00000000-0000-0000-0000-000000000011"
	const tok2 = "00000000-0000-0000-0000-000000000012"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/tokens" || r.URL.Query().Get("user") != sa || r.URL.Query().Get("revoked") != "false" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.URL.Query().Get("cursor") == "" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items":       []map[string]any{{"id": tok1, "user_id": sa, "name": "first", "roles": []string{"viewer"}, "created_at": "2026-01-01T00:00:00Z"}},
				"next_cursor": "page-2",
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items":       []map[string]any{{"id": tok2, "user_id": sa, "name": "second", "roles": []string{"responder"}, "created_at": "2026-01-02T00:00:00Z"}},
			"next_cursor": nil,
		})
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "exk_test", "test")
	got, err := c.GetServiceAccountToken(t.Context(), sa, tok2)
	if err != nil || got.ID != tok2 || got.Name != "second" || !reflect.DeepEqual(got.Roles, []string{"responder"}) {
		t.Fatalf("unexpected token: %+v %v", got, err)
	}
	if _, err := c.GetServiceAccountToken(t.Context(), sa, "00000000-0000-0000-0000-000000000099"); !NotFound(err) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestServiceAccountTokenProblems(t *testing.T) {
	for code, status := range map[string]int{
		"auth.forbidden": 403, "object.not_found": 404, "user.not_service_account": 422, "token.roles": 422, "service.unavailable": 503,
	} {
		t.Run(code, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"code":"`+code+`","request_id":"r-1"}`)
			}))
			defer srv.Close()
			c, _ := New(srv.URL, "exk_test", "test")
			c.Backoff = 0
			_, err := c.CreateServiceAccountToken(t.Context(), ServiceAccountTokenRequest{ServiceAccount: "00000000-0000-0000-0000-000000000001", Name: "bot", Scopes: []string{"metrics"}})
			var problem *Error
			if calls != 1 || !errors.As(err, &problem) || problem.Status != status || problem.Code != code || !strings.Contains(err.Error(), "[request r-1]") {
				t.Errorf("got %v after %d calls", err, calls)
			}
		})
	}
}
