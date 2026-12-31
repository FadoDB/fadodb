package cli

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/internal/secret"
)

// secrets finds the secrets of the connections for the server (ADR-0059,
// item 5), as package secret does for every program that opens a
// database. A secret is never in the settings, in a definition or on the
// command line. The secret token of the connection slack is in one of
// two places:
//
//   - the file slack/token in the directory given with --secrets-dir;
//   - the environment, as FADODB_SECRET_SLACK__TOKEN.
//
// The file is looked for first. Both are read again for every request,
// so a secret is changed without a restart.
type secrets struct {
	// dir is the directory of secrets, "" when none was given.
	dir string
	// env reads a variable of the environment; os.LookupEnv.
	env func(string) (string, bool)
}

// maxSecret is the longest secret the server reads from a file.
const maxSecret = secret.Max

// secretFile is where the secret of a connection is in the directory of
// secrets, and secretVariable the variable of the environment that
// holds it.
func secretFile(connection, name string) string     { return secret.File(connection, name) }
func secretVariable(connection, name string) string { return secret.Variable(connection, name) }

// find answers the secret of a connection, as fado.Options.Secrets asks
// it at every request, in words that name no directory of the machine
// and never a value.
func (s *secrets) find(ctx context.Context, connection, name string) (string, error) {
	f := secret.Finder{Dir: s.dir, Env: s.env, Holder: "server"}
	return f.Find(ctx, connection, name)
}

// set writes a secret of a connection into the directory of secrets, for
// set_secret (ADR-0126, item 2): never one the environment gives, which
// is the operator's and which the file would shadow.
func (s *secrets) set(_ context.Context, connection, name, value string) error {
	if value, held := s.env(secret.Variable(connection, name)); held && value != "" {
		return secret.ErrHeldInEnvironment
	}
	return secret.Write(s.dir, connection, name, value)
}

// own answers the organisation's own secret of a connection the operator
// lends its secrets for, and setOwn writes it, for set_secret (ADR-0134,
// items 1 and 2). It is apart from what find gives, so neither shadows
// the other.
func (s *secrets) own(_ context.Context, connection, name string) (string, error) {
	return secret.ReadOwn(s.dir, connection, name)
}

func (s *secrets) setOwn(_ context.Context, connection, name, value string) error {
	return secret.WriteOwn(s.dir, connection, name, value)
}

func (s *secrets) removeOwn(_ context.Context, connection, name string) error {
	return secret.RemoveOwn(s.dir, connection, name)
}

// sendToSelf sends the message of a test of an inlet to the server's own
// public address (ADR-0126, item 4), and answers the status and the body
// of the answer. It is the server calling itself through the way a
// sender comes in, so the outbound rules, which keep the server's own
// addresses out, are not asked.
func sendToSelf(base string, timeout time.Duration) func(ctx context.Context, path string, headers map[string]string, body []byte) (int, []byte, error) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	client := &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	base = strings.TrimRight(base, "/")
	return func(ctx context.Context, path string, headers map[string]string, body []byte) (int, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(body))
		if err != nil {
			return 0, nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		answer, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return resp.StatusCode, answer, err
	}
}
