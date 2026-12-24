package provider

// Acceptance tests (TF_ACC=1) run OpenTofu with the provider against a
// cloud: by default the cloud of the Excubio repository's UI tests
// (crates/ex-e2e ui-cloud: a throwaway Postgres from ex-testdb, the
// tenant acme with the people manager-1, responder-1 and admin-1 and the
// rotation ops/primary), whose every answer is checked against
// docs/api/cloud.yaml; the run fails when one breaks it. The provider
// uses a service-account token with the scope config that admin-1, a
// tenant admin, makes through a session.
//
// Environment: TF_ACC_TERRAFORM_PATH names the tofu binary (mise run
// test-terraform-provider takes packaging/tools.py's); EXCUBIO_UI_BIN_DIR
// a directory with a built ui-cloud (relative to the repository), else
// it is built with cargo unless EXCUBIO_UI_SKIP_BUILD is set. Another
// cloud: EXCUBIO_ENDPOINT, EXCUBIO_TOKEN (a token with the scope config) and
// EXCUBIO_TEST_PEOPLE (two e-mail addresses of the tenant's people, and
// the tenant has the rotation ops/primary).

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

var factories = map[string]func() (tfprotov6.ProviderServer, error){
	"excubio": providerserver.NewProtocol6WithError(New("test")()),
}

// acc is the cloud of the acceptance tests.
var acc struct {
	people  [2]string // e-mail addresses
	client  *client.Client
	control string
	stop    func()
}

func TestMain(m *testing.M) {
	if os.Getenv("TF_ACC") == "" {
		os.Exit(m.Run())
	}
	// OpenTofu names unqualified providers under its own registry.
	for k, v := range map[string]string{"TF_ACC_PROVIDER_HOST": "registry.opentofu.org", "TF_ACC_PROVIDER_NAMESPACE": "hashicorp"} {
		if os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
	if err := startCloud(); err != nil {
		fmt.Fprintln(os.Stderr, "acceptance tests:", err)
		os.Exit(1)
	}
	code := m.Run()
	if acc.control != "" {
		var failures []string
		if err := getJSON(acc.control+"/conformance", &failures); err != nil {
			fmt.Fprintln(os.Stderr, "conformance:", err)
			code = 1
		} else if len(failures) > 0 {
			fmt.Fprintf(os.Stderr, "Responses that break docs/api/cloud.yaml:\n%s\n", strings.Join(failures, "\n"))
			code = 1
		}
	}
	if acc.stop != nil {
		acc.stop()
	}
	os.Exit(code)
}

func getJSON(url string, out any) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

func startCloud() error {
	if os.Getenv(EnvEndpoint) != "" {
		people := strings.Split(os.Getenv("EXCUBIO_TEST_PEOPLE"), ",")
		if len(people) != 2 {
			return fmt.Errorf("EXCUBIO_TEST_PEOPLE names two e-mail addresses of the tenant's people")
		}
		acc.people = [2]string{people[0], people[1]}
		c, err := client.New(os.Getenv(EnvEndpoint), os.Getenv(EnvToken), "acceptance-test")
		acc.client = c
		return err
	}
	var h sandbox
	if err := h.start("ui-cloud"); err != nil {
		return err
	}
	acc.stop = h.stop
	acc.control = h.Control
	acc.people = [2]string{"manager-1@example.com", "responder-1@example.com"}
	token, err := h.token("value", map[string]any{"service_account": true, "scopes": []string{"config"}})
	if err != nil {
		acc.stop()
		return err
	}
	_ = os.Setenv(EnvEndpoint, h.URL)
	_ = os.Setenv(EnvToken, token)
	acc.client, err = client.New(h.URL, token, "acceptance-test")
	return err
}

type sandbox struct {
	URL, Control string
	stop         func()
}

func (h *sandbox) start(name string) error {
	root, err := filepath.Abs("../../../..")
	if err != nil {
		return err
	}
	bin := filepath.Join(root, "target", "debug", name)
	if d := os.Getenv("CARGO_TARGET_DIR"); d != "" {
		bin = filepath.Join(d, "debug", name)
	}
	if d := os.Getenv("EXCUBIO_UI_BIN_DIR"); d != "" {
		bin = filepath.Join(root, d, name)
	} else if os.Getenv("EXCUBIO_UI_SKIP_BUILD") == "" {
		build := exec.Command("cargo", "build", "-p", "ex-e2e", "--bin", name)
		build.Dir, build.Stdout, build.Stderr = root, os.Stderr, os.Stderr
		if err := build.Run(); err != nil {
			return fmt.Errorf("building %s: %w", name, err)
		}
	}
	cmd := exec.Command(bin)
	cmd.Dir, cmd.Stderr = root, os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	h.stop = func() {
		_ = stdin.Close()
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			_ = cmd.Process.Kill()
		}
	}
	line := make(chan string, 1)
	go func() {
		s := bufio.NewScanner(stdout)
		if s.Scan() {
			line <- s.Text()
		}
		close(line)
		_, _ = io.Copy(io.Discard, stdout)
	}()
	select {
	case l, ok := <-line:
		if !ok {
			h.stop()
			return fmt.Errorf("%s exited before it started", name)
		}
		if err := json.Unmarshal([]byte(l), h); err != nil {
			h.stop()
			return fmt.Errorf("reading %s startup: %w", name, err)
		}
	case <-time.After(180 * time.Second):
		h.stop()
		return fmt.Errorf("%s did not start within 180 s", name)
	}
	return nil
}

// Sign in as admin-1 and issue a token for the selected API.
func (h *sandbox) token(field string, request map[string]any) (string, error) {
	resp, err := http.Post(h.Control+"/session", "application/json", strings.NewReader(`{"subject":"admin-1"}`))
	if err != nil {
		return "", err
	}
	var s struct{ Cookie, Csrf string }
	err = json.NewDecoder(resp.Body).Decode(&s)
	_ = resp.Body.Close()
	if err != nil {
		return "", err
	}
	// The cloud's tenant host is under .localhost; the client's transport
	// reaches it on the loopback address.
	request["name"] = "acceptance tests"
	request["expires_at"] = time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	body, _ := json.Marshal(request)
	req, err := http.NewRequest(http.MethodPost, h.URL+"/api/v1/tokens", strings.NewReader(string(body)))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", "ex_session="+s.Cookie)
	req.Header.Set("X-CSRF-Token", s.Csrf)
	resp, err = (&http.Client{Transport: client.Transport()}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	// Cloud returns the credential in value and token metadata in token.
	// Hub returns the credential in token.
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("creating the test token: %d %w", resp.StatusCode, err)
	}
	token, _ := out[field].(string)
	if resp.StatusCode != http.StatusCreated || token == "" {
		return "", fmt.Errorf("creating the test token: %d, expected %s", resp.StatusCode, field)
	}
	return token, nil
}

func preCheck(t *testing.T) {
	if acc.client == nil {
		t.Fatal("no cloud for the acceptance tests")
	}
}
