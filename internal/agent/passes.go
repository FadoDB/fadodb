package agent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// A pass is renewed this long before it ends, so that a command sent
// with it does not find it ended on the way.
const renewBefore = 2 * time.Minute

// errGrantEnded says the person's grant holds no more: they ended it,
// it was left unused past its days, or its client was removed.
var errGrantEnded = errors.New("the grant has ended")

// pass is what a person gave the runner: to act as their agent, until
// they end it.
type pass struct {
	// Person is who allowed the runner, and Agent the user the server
	// made for it, such as dan~agent.
	Person string `json:"person"`
	Agent  string `json:"agent"`
	// Access is the pass a request is sent with, and Expires when it
	// ends.
	Access  string    `json:"access"`
	Expires time.Time `json:"expires"`
	// Renew is the pass that renews it. The server takes it once.
	Renew string `json:"renew"`
}

// passes keeps each person's pass as a file of a directory closed to
// every other user of the machine (ADR-0130, item 6).
type passes struct {
	dir string
	mu  sync.Mutex
}

// openPasses makes the directory when it is not there.
func openPasses(dir string) (*passes, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("the runner has no directory for the passes people give it")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("the directory of the passes: %w", err)
	}
	return &passes{dir: dir}, nil
}

// file is where a person's pass is kept. An id is written so that it
// is one name of a file whatever signs it holds.
func (p *passes) file(person string) string {
	return filepath.Join(p.dir, url.PathEscape(person)+".json")
}

// all reads every pass kept, by person.
func (p *passes) all() ([]pass, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	entries, err := os.ReadDir(p.dir)
	if err != nil {
		return nil, fmt.Errorf("the directory of the passes: %w", err)
	}
	var out []pass
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		text, err := os.ReadFile(filepath.Join(p.dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("the pass in %s: %w", e.Name(), err)
		}
		var one pass
		if json.Unmarshal(text, &one) != nil || one.Person == "" || one.Renew == "" {
			// A file that is no pass is left alone and worked around.
			continue
		}
		out = append(out, one)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Person < out[j].Person })
	return out, nil
}

// save keeps a pass in place of the person's last one. The new file is
// written whole beside the old one and then takes its name, so that a
// runner stopped in the middle keeps one of the two.
func (p *passes) save(one pass) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	text, err := json.Marshal(one)
	if err != nil {
		return err
	}
	name := p.file(one.Person)
	tmp, err := os.CreateTemp(p.dir, ".pass-*")
	if err != nil {
		return fmt.Errorf("the pass of %s: %w", one.Person, err)
	}
	_, werr := tmp.Write(text)
	cerr := tmp.Close()
	if werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), 0o600)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), name)
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("the pass of %s: %w", one.Person, werr)
	}
	return nil
}

// drop removes a person's pass.
func (p *passes) drop(person string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	err := os.Remove(p.file(person))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("the pass of %s: %w", person, err)
	}
	return nil
}

// granter is the server's side of a grant: where a person allows the
// runner, and where the runner is given passes.
type granter struct {
	// base is the server's address; client the id the runner was added
	// under; redirect where the server sends the person's browser back.
	base, client, redirect string
	web                    *http.Client
}

// given is what the server answers at the address of the passes.
type given struct {
	Access    string `json:"access_token"`
	ExpiresIn int    `json:"expires_in"`
	Renew     string `json:"refresh_token"`
}

// proof makes the secret of one request to be allowed and what the
// server is shown of it (PKCE, S256).
func proof() (verifier, challenge string, err error) {
	verifier, err = random()
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

// random answers 43 signs nobody can guess.
func random() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// page is the address of the server's page where the person allows the
// runner.
func (g granter) page(state, challenge string) string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {g.client},
		"redirect_uri":          {g.redirect},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"state":                 {state},
		"resource":              {g.base + doorAddress},
	}
	return g.base + "/auth/authorize?" + q.Encode()
}

// exchange gives the server the code the person's allowing made, and
// is given the passes.
func (g granter) exchange(ctx context.Context, code, verifier string) (given, error) {
	return g.token(ctx, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {g.redirect},
		"client_id":     {g.client},
		"code_verifier": {verifier},
		"resource":      {g.base + doorAddress},
	})
}

// renew gives the server the pass that renews, and is given new ones.
func (g granter) renew(ctx context.Context, renew string) (given, error) {
	return g.token(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {renew},
		"client_id":     {g.client},
		"resource":      {g.base + doorAddress},
	})
}

// token asks at the address of the passes.
func (g granter) token(ctx context.Context, form url.Values) (given, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.base+"/auth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return given{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := g.web.Do(req)
	if err != nil {
		return given{}, fmt.Errorf("the server at %s did not answer: %w", g.base, err)
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return given{}, fmt.Errorf("the answer of %s broke off: %w", g.base, err)
	}
	if resp.StatusCode != http.StatusOK {
		var refused struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		_ = json.Unmarshal(text, &refused)
		if refused.Error == "invalid_grant" {
			return given{}, errGrantEnded
		}
		return given{}, fmt.Errorf("the server gave no pass (status %d %s): %s", resp.StatusCode, refused.Error, refused.Description)
	}
	var got given
	if err := json.Unmarshal(text, &got); err != nil || got.Access == "" || got.Renew == "" {
		return given{}, fmt.Errorf("what answered at %s/auth/token gave no pass", g.base)
	}
	return got, nil
}

// holder holds one person's pass and renews it in time.
type holder struct {
	mu     sync.Mutex
	held   pass
	grant  granter
	kept   *passes
	now    func() time.Time
	ended  bool
	onEnd  func(person string)
	person string
}

// bearer answers the pass the next request is sent with, renewed when
// it is about to end. The new passes are kept before they are used:
// the server takes a renewing pass once, so one lost would end the
// grant.
func (h *holder) bearer(ctx context.Context) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ended {
		return "", errNotLetIn
	}
	if h.now().Add(renewBefore).Before(h.held.Expires) {
		return h.held.Access, nil
	}
	got, err := h.grant.renew(ctx, h.held.Renew)
	if errors.Is(err, errGrantEnded) {
		h.end()
		return "", errNotLetIn
	}
	if err != nil {
		return "", err
	}
	h.held.Access, h.held.Renew = got.Access, got.Renew
	h.held.Expires = h.now().Add(time.Duration(got.ExpiresIn) * time.Second)
	if err := h.kept.save(h.held); err != nil {
		return "", err
	}
	return h.held.Access, nil
}

// refused is told that the door did not take the pass: the grant has
// ended on the server.
func (h *holder) refused() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.ended {
		h.end()
	}
}

// end forgets the pass. The caller holds the lock.
func (h *holder) end() {
	h.ended = true
	_ = h.kept.drop(h.person)
	if h.onEnd != nil {
		h.onEnd(h.person)
	}
}
