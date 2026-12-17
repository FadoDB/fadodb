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
	"testing"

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
