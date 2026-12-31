package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/secret"
)

// The server writes a secret into its directory of secrets, whole and for
// its own user alone, where it reads it at the next request, and never one
// the environment gives (ADR-0126, item 2).
func TestSecretsSet(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	env := map[string]string{secret.Variable("bank", "env_key"): "from the operator"}
	kept := &secrets{dir: dir, env: func(k string) (string, bool) { v, ok := env[k]; return v, ok }}

	if err := kept.set(ctx, "Bank", "Signing_Key", "whsec_one"); err != nil {
		t.Fatal(err)
	}
	if got, err := kept.find(ctx, "bank", "signing_key"); err != nil || got != "whsec_one" {
		t.Errorf("read back: %q, %v", got, err)
	}
	file := filepath.Join(dir, "bank", "signing_key")
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("the file: %v, %v", info.Mode(), err)
		}
		if info, err := os.Stat(filepath.Join(dir, "bank")); err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("the connection's directory: %v, %v", info.Mode(), err)
		}
	}
	// In place of the old one, whole, and nothing left beside it.
	if err := kept.set(ctx, "bank", "signing_key", "whsec_two"); err != nil {
		t.Fatal(err)
	}
	if got, _ := kept.find(ctx, "bank", "signing_key"); got != "whsec_two" {
		t.Errorf("after a second set: %q", got)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "bank")); len(left) != 1 {
		t.Errorf("the connection's directory holds %d files", len(left))
	}
	// The environment's is the operator's.
	if err := kept.set(ctx, "bank", "env_key", "x"); !errors.Is(err, secret.ErrHeldInEnvironment) {
		t.Errorf("a secret of the environment: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bank", "env_key")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("it was written all the same: %v", err)
	}
	// A name that is none is never a path.
	if err := kept.set(ctx, "../etc", "passwd", "x"); err == nil {
		t.Error("a connection that is no name was written")
	}
}

// The organisation's own secret of a connection is kept beside the
// operator's, in a folder no connection can be named: neither shadows the
// other, whatever the environment gives (ADR-0134, items 1 and 2).
func TestTheOwnSecrets(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	env := map[string]string{secret.Variable("claude", "key"): "the-operators"}
	kept := &secrets{dir: dir, env: func(k string) (string, bool) { v, ok := env[k]; return v, ok }}
	const unset = "the organisation's own secret is not set; an administrator sets it with set_secret"
	if _, err := kept.own(ctx, "claude", "key"); err == nil || err.Error() != unset {
		t.Errorf("before it is set: %v", err)
	}
	if err := kept.setOwn(ctx, "Claude", "Key", "our-own"); err != nil {
		t.Fatal(err)
	}
	if got, err := kept.own(ctx, "claude", "key"); err != nil || got != "our-own" {
		t.Errorf("set: %q, %v", got, err)
	}
	if got, err := kept.find(ctx, "claude", "key"); err != nil || got != "the-operators" {
		t.Errorf("the operator's: %q, %v", got, err)
	}
	if runtime.GOOS != "windows" {
		for _, at := range []string{".own", filepath.Join(".own", "claude")} {
			if info, err := os.Stat(filepath.Join(dir, at)); err != nil || info.Mode().Perm() != 0o700 {
				t.Errorf("%s: %v, %v", at, info, err)
			}
		}
		if info, err := os.Stat(filepath.Join(dir, ".own", "claude", "key")); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("the file: %v, %v", info, err)
		}
	}
	// No definition reaches it as a secret of the server's.
	if _, err := kept.find(ctx, ".own", "claude"); err == nil {
		t.Error("the folder of the own secrets was read as a connection")
	}
	if err := kept.setOwn(ctx, "../etc", "passwd", "x"); err == nil {
		t.Error("a connection that is no name was written")
	}
	// An empty file is none, and without a directory there is no place.
	if err := os.WriteFile(filepath.Join(dir, ".own", "claude", "key"), []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := kept.own(ctx, "claude", "key"); err == nil || err.Error() != unset {
		t.Errorf("an empty file: %v", err)
	}
	bare := &secrets{env: kept.env}
	if _, err := bare.own(ctx, "claude", "key"); err == nil {
		t.Error("an own secret without a directory")
	}
	if err := bare.setOwn(ctx, "claude", "key", "x"); err == nil {
		t.Error("an own secret was written without a directory")
	}
}

// A served database whose operator lends its key for a model, from the
// first question to the counts (ADR-0134): the organisation sets its own
// key and chooses it, without a restart, and reads what was used.
func TestAServedDatabaseWithALentKey(t *testing.T) {
	var mu sync.Mutex
	var went []string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		went = append(went, r.Header.Get("X-Key"))
		mu.Unlock()
		if r.Header.Get("X-Key") == "refused-by-the-model" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `{"model": "large", "usage": {"input_tokens": 100, "output_tokens": 7}}`)
	}))
	defer model.Close()
	dir := t.TempDir()
	path := filepath.Join(dir, "acme.fado")
	if code, _, said := tool("init", path); code != 0 {
		t.Fatal(said)
	}
	if code, _, said := tool("user", "add", "olga", "--kind", "person", "--system", "administrators", "--system", "designers", "--db", path); code != 0 {
		t.Fatal(said)
	}
	_, key, _ := tool("key", "new", "olga", "--db", path)
	key = strings.TrimSpace(key)
	settings, vault := filepath.Join(dir, "settings.json"), filepath.Join(dir, "secrets")
	if err := secret.Write(vault, "model", "key", "the-operators"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"outbound": {"connections": {"model": ["`+model.URL+`"]}, "lent": ["model"],
 "usage": {"model": {"what": "model", "counts": {"tokens_in": "usage.input_tokens", "tokens_out": "usage.output_tokens"}, "limit": 0.6913579,
  "cost": {"name": "points", "per": 1000000000, "rates": [{"what": "large", "each": {"tokens_in": 0, "tokens_out": 98765432}}, {"what": "*", "each": {"tokens_in": 0, "tokens_out": 0}}]}}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{path, "--listen", "127.0.0.1:0", "--settings", settings, "--secrets-dir", vault}
	addr, log, stop := serving(t, args...)
	client := &http.Client{Timeout: 10 * time.Second}
	send := func(command, object string, want ...string) string {
		t.Helper()
		_, body := ask(t, client, "POST", "http://"+addr+"/v1/"+command, key, object)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s %s answers %s, want %s in it", command, object, body, w)
			}
		}
		return body
	}
	if !strings.Contains(log.String(), "its secrets are lent for model; what is used is counted over model, and what it costs over model\n") {
		t.Errorf("the server says:\n%s", log)
	}
	send("define_action", `{"definition": {"name": "model.ask", "connection": {"name": "model", "secrets": ["key"]},
 "request": {"url": "\"`+model.URL+`/ask\"", "headers": {"X-Key": "SECRET(\"key\")"}}}}`, `"version":1`)
	const try = `{"action": "model.ask"}`
	send("try_action", try, `"ok":true`)
	send("set_connection", `{"connection": "model", "secrets": "own"}`, `"code":"secret_unavailable"`)
	send("set_secret", `{"connection": "model", "secret": "key", "value": "our-own"}`, `{}`)
	send("set_connection", `{"connection": "model", "secrets": "own"}`, `"secrets":"own"`)
	send("try_action", try, `"ok":true`)
	send("usage", `{"by": ["secrets", "what"]}`, `{"by":{"secrets":"own","what":"large"},"calls":1,"counts":{"tokens_in":100,"tokens_out":7}}`,
		`{"by":{"secrets":"server","what":"large"},"calls":1,"counts":{"points":0.691358024,"tokens_in":100,"tokens_out":7}}`)
	// The limit the settings give for the server's secrets was reached by
	// that one reply; the own ones have none (ADR-0138).
	if list := send("list_connections", `{}`, `"cost":"points"`, `"limits":{"server":{"amount":0.6913579,"of":["points"],"used":0.691358024,"reached":true}}`); strings.Contains(list, "98765432") {
		t.Errorf("list_connections tells a rate: %s", list)
	}
	send("set_connection", `{"connection": "model", "secrets": "server"}`, `"secrets":"server"`)
	send("try_action", try, `"code":"limit_reached"`)
	send("set_connection", `{"connection": "model", "secrets": "own"}`, `"secrets":"own"`)
	// A key the model refuses fails the action, and is counted nowhere.
	send("set_secret", `{"connection": "model", "secret": "key", "value": "refused-by-the-model"}`, `{}`)
	send("try_action", try, `"code":"refused"`)
	send("usage", `{}`, `"calls":2`)
	// Taken away, the file is gone, and the operator's stays (ADR-0147,
	// items 8 to 10).
	const away = `{"connection": "model", "secret": "key"}`
	send("remove_secret", away, `"code":"conflict"`)
	send("set_connection", `{"connection": "model", "secrets": "server"}`, `"secrets":"server"`)
	send("remove_secret", away, `{}`)
	if _, err := os.Stat(filepath.Join(vault, ".own", "model", "key")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the own key taken away is still there: %v", err)
	}
	send("set_secret", `{"connection": "model", "secret": "key", "value": "refused-by-the-model"}`, `{}`)
	send("set_connection", `{"connection": "model", "secrets": "own"}`, `"secrets":"own"`)
	mu.Lock()
	if got := strings.Join(went, " "); got != "the-operators our-own refused-by-the-model" {
		t.Errorf("the requests went with %s", got)
	}
	mu.Unlock()
	if data, err := os.ReadFile(filepath.Join(vault, "model", "key")); err != nil || string(data) != "the-operators" {
		t.Errorf("the operator's key is now %q, %v", data, err)
	}
	// Started again without the own key, as from a backup, it says so and
	// sends nothing with the operator's.
	stop()
	if err := os.RemoveAll(filepath.Join(vault, ".own")); err != nil {
		t.Fatal(err)
	}
	addr, log, _ = serving(t, args...)
	if !strings.Contains(log.String(), "the action model.ask reads the secret key of the connection model, and the organisation's own secret is not set") {
		t.Errorf("the server says:\n%s", log)
	}
	send("try_action", try, `"code":"secret_unavailable"`)
	if mu.Lock(); len(went) != 3 {
		t.Errorf("a request went with %s", went[len(went)-1])
	}
	mu.Unlock()
	for _, value := range []string{"the-operators", "our-own", "refused-by-the-model", "98765432", "0.6913579"} {
		if strings.Contains(log.String(), value) {
			t.Errorf("a secret or a rate is in the server's log:\n%s", log)
		}
	}
}

// A test of an inlet reaches the server's own public address: the path,
// the headers and the body arrive as sent, the status and the answer come
// back, and a redirect is not followed (ADR-0126, item 4).
func TestSendToSelf(t *testing.T) {
	var got struct{ path, sig, body string }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/in/moved" {
			http.Redirect(w, r, "https://elsewhere.example/", http.StatusFound)
			return
		}
		b, _ := io.ReadAll(r.Body)
		got.path, got.sig, got.body = r.URL.RequestURI(), r.Header.Get("Bank-Signature"), string(b)
		w.WriteHeader(http.StatusConflict)
		io.WriteString(w, `{"error":{"code":"wrong_state"}}`)
	}))
	defer srv.Close()
	send := sendToSelf(srv.URL+"/", 0)
	status, answer, err := send(context.Background(), "/v1/in/bank.paid?x=1", map[string]string{"Bank-Signature": "t=1,v1=ab"}, []byte(`{"id": 1}`))
	if err != nil || status != http.StatusConflict || string(answer) != `{"error":{"code":"wrong_state"}}` {
		t.Errorf("the answer: %d %s %v", status, answer, err)
	}
	if got.path != "/v1/in/bank.paid?x=1" || got.sig != "t=1,v1=ab" || got.body != `{"id": 1}` {
		t.Errorf("what arrived: %+v", got)
	}
	if status, _, err := send(context.Background(), "/v1/in/moved", nil, nil); err != nil || status != http.StatusFound {
		t.Errorf("a redirect: %d %v", status, err)
	}
}
