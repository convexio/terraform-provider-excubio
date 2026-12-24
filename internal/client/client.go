// Package client calls the Excubio Cloud and Hub APIs with a bearer token.
package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Client is one API: its URL and an API token (exk_…).
type Client struct {
	base      *url.URL
	token     string
	userAgent string
	http      *http.Client
	// Backoff is the wait before the first retry; it doubles up to 8 s.
	Backoff time.Duration
	// Attempts is how often a request is sent at most.
	Attempts int
}

// New returns a client for the tenant at endpoint (https://<slug>.<cloud
// host>). Host names under .localhost reach the loopback address
// (RFC 6761), as browsers do, so a local cloud's tenant hosts work without
// a resolver that knows them.
func New(endpoint, token, userAgent string) (*Client, error) {
	return NewWithCA(endpoint, token, userAgent, "")
}

// NewWithCA returns a client configured with an optional PEM CA certificate
// bundle appended to the system roots (for self-hosted enterprise PKI).
func NewWithCA(endpoint, token, userAgent, caCertFile string) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, errors.New("endpoint must be an http(s) URL")
	}
	if u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("endpoint must contain only the scheme and host")
	}
	if !strings.HasPrefix(token, "exk_") {
		return nil, errors.New("expected an Excubio API token (exk_…)")
	}
	transport, err := TransportWithCA(caCertFile)
	if err != nil {
		return nil, err
	}
	return &Client{
		base:      u,
		token:     token,
		userAgent: userAgent,
		http:      &http.Client{Transport: transport, Timeout: 60 * time.Second},
		Backoff:   time.Second,
		Attempts:  6,
	}, nil
}

// Transport is the HTTP transport of the client: host names under
// .localhost reach the loopback address.
func Transport() http.RoundTripper {
	t, _ := TransportWithCA("")
	return t
}

// TransportWithCA clones http.DefaultTransport with .localhost loopback
// resolution and an optional PEM CA certificate file appended to system roots.
func TransportWithCA(caCertFile string) (http.RoundTripper, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err == nil && strings.HasSuffix(strings.ToLower(host), ".localhost") {
			addr = net.JoinHostPort("127.0.0.1", port)
		}
		return dialer.DialContext(ctx, network, addr)
	}
	if strings.TrimSpace(caCertFile) != "" {
		pemBytes, err := os.ReadFile(strings.TrimSpace(caCertFile))
		if err != nil {
			return nil, fmt.Errorf("read ca_cert_file %q: %w", caCertFile, err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("ca_cert_file %q contains no valid PEM certificates", caCertFile)
		}
		if transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS13}
		}
		transport.TLSClientConfig.RootCAs = pool
	}
	return transport, nil
}

// Error is a problem the API answered with (Problem in the API document).
type Error struct {
	Method    string
	Path      string
	Status    int
	Code      string `json:"code"`
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	RequestID string `json:"request_id"`
}

func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s: %d", e.Method, e.Path, e.Status)
	if e.Code != "" {
		fmt.Fprintf(&b, " %s", e.Code)
	}
	if e.Detail != "" {
		fmt.Fprintf(&b, ": %s", e.Detail)
	} else if e.Title != "" {
		fmt.Fprintf(&b, " (%s)", e.Title)
	}
	if hint, ok := hints[e.Code]; ok {
		fmt.Fprintf(&b, "; %s", hint)
	}
	if e.RequestID != "" {
		fmt.Fprintf(&b, " [request %s]", e.RequestID)
	}
	return b.String()
}

// hints say what a code means where the bare code leaves it open
// (the Problem schema's x-enumDescriptions).
var hints = map[string]string{
	"auth.unauthenticated":      "the token is unknown, revoked or expired, or belongs to another tenant",
	"auth.forbidden":            "check the token's roles and scopes for this operation (docs/index.md)",
	"tenant.suspended":          "the tenant is suspended; management writes are refused",
	"tenant.limit_exceeded":     "the tenant's licence allows no more of these",
	"request.duplicate":         "the slug or name is taken (a decommissioned hub keeps its name)",
	"rotation.not_member":       "a person of a layer or of gap_fallback is not a member of the team",
	"rotation.unknown":          "an escalation target or the Watch rotation names no rotation",
	"rotation.in_use":           "a rotation is still referenced: by an escalation level, a hub's Watch rotation or an override",
	"rotation.version_conflict": "the rotation changed in the cloud since it was read; refresh and apply again",
	"team.reserved":             "the team excubio is the cloud's own",
	"contact.number_taken":      "the handset number is a person's verified number or another rotation's handset",
}

// NotFound reports whether err is the API's 404.
func NotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusNotFound
}

// Response is an answer's status, headers and body.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

func newKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "tf-" + hex.EncodeToString(b[:])
}

// Do sends a request and decodes a 2xx answer's JSON into out (unless nil).
// Writes carry one Idempotency-Key over all their attempts, so a repeat
// after a lost answer gets the first answer and changes nothing twice.
// 429, 503, idempotency.in_progress and failed connections are retried.
func (c *Client) Do(ctx context.Context, method, path string, query url.Values, headers map[string]string, in, out any) (*Response, error) {
	key := ""
	if method != http.MethodGet {
		key = newKey()
	}
	return c.do(ctx, method, path, query, headers, in, out, key)
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, headers map[string]string, in, out any, key string) (*Response, error) {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return nil, err
		}
	}
	target := c.base.String() + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	wait := c.Backoff
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := c.http.Do(req)
		var r *Response
		retry := false
		if err != nil {
			retry = ctx.Err() == nil
		} else {
			data, rerr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
			_ = resp.Body.Close()
			if rerr != nil {
				err, retry = rerr, true
			} else {
				r = &Response{Status: resp.StatusCode, Header: resp.Header, Body: data}
				if resp.StatusCode >= 300 {
					e := &Error{Method: method, Path: path, Status: resp.StatusCode}
					_ = json.Unmarshal(data, e)
					err = e
					retry = resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable ||
						(resp.StatusCode == http.StatusConflict && e.Code == "idempotency.in_progress")
					if s, perr := strconv.Atoi(resp.Header.Get("Retry-After")); perr == nil && s > 0 && retry {
						wait = time.Duration(s) * time.Second
					}
				}
			}
		}
		if err == nil {
			if out != nil && len(r.Body) > 0 {
				if derr := json.Unmarshal(r.Body, out); derr != nil {
					return r, fmt.Errorf("%s %s: the answer doesn't read: %w", method, path, derr)
				}
			}
			return r, nil
		}
		if !retry || attempt >= c.Attempts || (method == http.MethodPost && key == "") {
			if _, ok := err.(*Error); !ok {
				err = fmt.Errorf("%s %s: %w", method, path, err)
			}
			return r, err
		}
		select {
		case <-ctx.Done():
			return r, ctx.Err()
		case <-time.After(wait):
		}
		wait = min(wait*2, 8*time.Second)
	}
}

// Get reads path into out.
func (c *Client) Get(ctx context.Context, path string, query url.Values, out any) error {
	_, err := c.Do(ctx, http.MethodGet, path, query, nil, nil, out)
	return err
}

// Seg escapes a path segment.
func Seg(s string) string {
	return url.PathEscape(s)
}
