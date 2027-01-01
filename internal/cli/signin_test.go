package cli

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/internal/signon/signontest"
)

// browser is a person's browser in a test: it keeps cookies, follows
// the server's redirects and says which site a form comes from.
type browser struct {
	t      *testing.T
	client *http.Client
	base   string
	origin string
}

func newBrowser(t *testing.T, base string) *browser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &browser{t: t, client: &http.Client{Jar: jar, Timeout: 10 * time.Second}, base: base, origin: base}
}

func (b *browser) get(path string) (int, string) {
	b.t.Helper()
	resp, err := b.client.Get(b.base + path)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	text, _ := readAll(resp)
	return resp.StatusCode, text
}

func (b *browser) post(path string, form url.Values) (int, string) {
	b.t.Helper()
	req, err := http.NewRequest(http.MethodPost, b.base+path, strings.NewReader(form.Encode()))
	if err != nil {
		b.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", b.origin)
	resp, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	text, _ := readAll(resp)
	return resp.StatusCode, text
}

// command sends a command as a page of the server does: with the
// session the browser keeps.
func (b *browser) command(name, body string) (int, string) {
	b.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, b.base+"/v1/"+name, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", b.origin)
	resp, err := b.client.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer resp.Body.Close()
	text, _ := readAll(resp)
	return resp.StatusCode, text
}

func readAll(resp *http.Response) (string, error) {
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			return sb.String(), nil
		}
	}
}

// fenceAfter is the fenced block that follows a marker of a chapter.
func fenceAfter(t *testing.T, text, marker string) string {
	t.Helper()
	_, rest, found := strings.Cut(text, marker+"\n")
	if !found {
		t.Fatalf("the chapter has no %s", marker)
	}
	_, rest, _ = strings.Cut(rest, "\n")
	body, _, _ := strings.Cut(rest, "\n```")
	return body
}

// lastCode is the code of the last request to a page or a command, as
// the server's log of requests says it.
func lastCode(t *testing.T, said *buffer) string {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(said.String()), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var line struct {
			Command string `json:"command"`
			Code    string `json:"code"`
		}
		if json.Unmarshal([]byte(lines[i]), &line) == nil && line.Command != "" {
			return line.Code
		}
	}
	return ""
}

// The chapter on signing in, played against a server: what the server
// says when it starts, a command from a page of the server with the
// session a passkey began, the log of sign-ins and the sessions, a
// database that had passwords, and every refusal of the chapter's
// table. Its passkeys and invitations are played row by row in
// TestTheChapterOnPasskeys.
func TestTheChapterOnSigningIn(t *testing.T) {
	chapter, err := os.ReadFile(filepath.Join("..", "..", "docs", "manual", "signing-in.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(chapter), "\r\n", "\n")
	path := filepath.Join(t.TempDir(), "acme.fado")

	// Olga on the machine, line by line.
	var key string
	for _, line := range strings.Split(fenceAfter(t, text, "<!-- olga invited on the machine -->"), "\n") {
		args := strings.Fields(strings.ReplaceAll(line, "acme.fado", path))
		if len(args) < 2 || args[0] != "fadodb" {
			t.Fatalf("a line of the chapter: %q", line)
		}
		if args[1] == "serve" {
			continue
		}
		code, out, said := tool(args[1:]...)
		if code != 0 {
			t.Fatalf("%s: %d %s", line, code, said)
		}
		if args[1]+" "+args[2] == "key new" {
			key = strings.TrimSpace(out)
		}
	}
	addr, said, _ := serving(t, "--listen", "127.0.0.1:0", path)
	base := "http://" + addr
	for _, line := range []string{"people sign in at " + base + "/auth/signin", "agents connect at " + base + "/mcp"} {
		if !strings.Contains(said.String(), "fadodb serve: "+line) {
			t.Errorf("the server does not say %q:\n%s", line, said)
		}
	}
	for _, line := range []string{"fadodb serve: people sign in at http://127.0.0.1:8080/auth/signin", "fadodb serve: agents connect at http://127.0.0.1:8080/mcp"} {
		if !strings.Contains(text, line) {
			t.Errorf("the chapter does not show the line %q", line)
		}
	}

	// Olga adds her passkey with an invitation; so does Ann, whom Olga
	// made with her key.
	olga := newBrowser(t, base)
	enter(t, olga, key, "olga")
	client := &http.Client{Timeout: 10 * time.Second}
	if code, body := ask(t, client, "POST", base+"/v1/create_user", key, `{"id": "ann", "kind": "person", "groups": ["finance"]}`); code != 200 {
		t.Fatalf("create_user: %d %s", code, body)
	}
	ann := newBrowser(t, base)
	phone := enter(t, ann, key, "ann")

	// Ann signs in on a second browser with the same passkey; removing
	// the passkey ends both sessions, which it began.
	other := newBrowser(t, base)
	if code, page, _ := signInWith(t, other, phone); code != 200 || !strings.Contains(page, "signed in as <strong>ann</strong>") {
		t.Fatalf("Ann signs in on a second browser: %d\n%s", code, page)
	}
	if code, body := ask(t, client, "POST", base+"/v1/list_sessions", key, `{"user": "ann"}`); code != 200 || strings.Count(body, `"way":"passkey"`) != 2 {
		t.Errorf("the sessions of Ann: %d %s", code, body)
	}

	// A command from a page of the server, with the session.
	if !strings.Contains(text, "<!-- ann asks who she is -->\n```\nPOST /v1/whoami") {
		t.Error("the chapter does not show Ann's command")
	}
	if code, body := ann.command("whoami", "{}"); code != 200 || !strings.Contains(body, `"id":"ann"`) {
		t.Errorf("Ann asks who she is: %d %s", code, body)
	}
	if code, body := ask(t, client, "POST", base+"/v1/sign_ins", key, `{"user": "ann"}`); code != 200 || strings.Count(body, `"way":"passkey"`) != 2 || strings.Contains(body, `"way":"password"`) {
		t.Errorf("the sign-ins of Ann: %d %s", code, body)
	}

	// A database that had passwords, row by row: what a person who has
	// no passkey meets. The store's own test holds the tables of such a
	// database (TestADatabaseWithPasswordsInIt).
	if code, body := ask(t, client, "POST", base+"/v1/create_user", key, `{"id": "jan", "kind": "person", "groups": ["finance"]}`); code != 200 {
		t.Fatalf("create_user: %d %s", code, body)
	}
	jan := newBrowser(t, base)
	for _, row := range tableAfter(t, text, "<!-- a database that had passwords -->") {
		var got string
		switch row[0] {
		case "Jan, who has no passkey yet, opens the sign-in page":
			_, page := jan.get("/auth/signin")
			if strings.Contains(page, `data-passkey="use"`) && !strings.Contains(page, "<input id=") && !strings.Contains(page, `type="password"`) {
				got = "the page offers a passkey, and nothing to type"
			}
		case "Jan's id and a password are sent to the sign-in page":
			code, _ := jan.post("/auth/signin", url.Values{"user": {"jan"}, "password": {"jan's long password"}})
			got = "refused, " + lastCode(t, said)
			if code != http.StatusUnauthorized {
				got += ", status " + http.StatusText(code)
			}
		case "the page a link to set a password opened, /auth/password", "the page that asked for the six digits, /auth/code":
			at := row[0][strings.LastIndex(row[0], " ")+1:]
			for _, how := range []func() (int, string){
				func() (int, string) { return jan.get(at) },
				func() (int, string) {
					return jan.post(at, url.Values{"link": {"x"}, "password": {"jan's long password"}})
				},
			} {
				if code, page := how(); code == http.StatusNotFound && strings.Contains(page, "There is no page here") {
					got = "there is no page there"
				} else {
					got = "a page, status " + strconv.Itoa(code)
					break
				}
			}
		case "Olga makes Jan an invitation, and Jan adds a passkey with it":
			enter(t, jan, key, "jan")
			if _, account := jan.get("/auth/account"); strings.Contains(account, "signed in as <strong>jan</strong>") {
				got = "Jan is signed in"
			}
		default:
			t.Fatalf("the test does not know the row %q", row[0])
		}
		if got != row[1] {
			t.Errorf("%s: %s, the chapter says %s", row[0], got, row[1])
		}
	}
	// What went with passwords is no command, and no form of the
	// terminal.
	for _, gone := range []string{"create_password_link", "clear_second_step"} {
		if !strings.Contains(text, "`"+gone+"`") {
			t.Errorf("the chapter does not say that %s went", gone)
		}
		if code, body := ask(t, client, "POST", base+"/v1/"+gone, key, `{"user": "jan"}`); code != http.StatusNotFound || codeIn(body) != "unknown_command" {
			t.Errorf("%s: %d %s", gone, code, body)
		}
	}

	// Each refusal of the table.
	stranger := newBrowser(t, base)
	var wrongWords string
	said401 := regexp.MustCompile(`role="alert">([^<]+)<`)
	for _, row := range tableAfter(t, text, "<!-- refused -->") {
		var got string
		switch row[0] {
		case "an answer that is no passkey's":
			code, page := stranger.post("/auth/signin", url.Values{"do": {"passkey"}, "response": {`{"type":"public-key"}`}})
			wrongWords = said401.FindStringSubmatch(page)[1]
			got = "refused, " + lastCode(t, said)
			if code != http.StatusUnauthorized {
				got += ", status " + http.StatusText(code)
			}
		case "a passkey of Ann's that signs wrongly, as a guess at it would":
			guess := *phone
			guess.BreakSignature = true
			_, page, _ := signInWith(t, stranger, &guess)
			got = "refused, " + lastCode(t, said)
			if m := said401.FindStringSubmatch(page); m != nil && m[1] == wrongWords {
				got += ", in the same words"
			}
		case "a sixth sign-in of Ann's within a quarter of an hour, after five that failed":
			guess := *phone
			guess.BreakSignature = true
			for i := 0; i < 4; i++ {
				signInWith(t, stranger, &guess)
			}
			signInWith(t, stranger, phone)
			got = "refused, " + lastCode(t, said) + ", for a while that grows"
		case "a command with a session, from another site":
			ann.origin = "https://evil.example"
			code, body := ann.command("whoami", "{}")
			ann.origin = base
			got = "refused, " + codeIn(body)
			if code != http.StatusUnauthorized {
				got += ", status " + http.StatusText(code)
			}
		case "a form of the pages sent from another site":
			ann.origin = "https://evil.example"
			code, _ := ann.post("/auth/signout", url.Values{})
			ann.origin = base
			got = "refused, with the status " + strconv.Itoa(code)
		default:
			t.Fatalf("the test does not know the row %q", row[0])
		}
		if got != row[1] {
			t.Errorf("%s: %s, the chapter says %s", row[0], got, row[1])
		}
	}
	// Ann's session holds after the form from another site.
	if code, _ := ann.command("whoami", "{}"); code != 200 {
		t.Errorf("Ann's session after a form from another site: %d", code)
	}
	// Olga removes Ann's passkey: the sessions it began end.
	_, listed := ask(t, client, "POST", base+"/v1/list_passkeys", key, `{"user": "ann"}`)
	var keys struct {
		Passkeys []struct{ ID string } `json:"passkeys"`
	}
	if json.Unmarshal([]byte(listed), &keys); len(keys.Passkeys) != 1 {
		t.Fatalf("Ann's passkeys: %s", listed)
	}
	if code, body := ask(t, client, "POST", base+"/v1/remove_passkey", key, `{"passkey": "`+keys.Passkeys[0].ID+`"}`); code != 200 {
		t.Fatalf("remove_passkey: %d %s", code, body)
	}
	for who, b := range map[string]*browser{"the session her invitation began": ann, "the session on her second browser": other} {
		if code, _ := b.command("whoami", "{}"); code != http.StatusUnauthorized {
			t.Errorf("%s after her passkey was removed: %d", who, code)
		}
	}

	// The commands of the chapter are the engine's.
	for _, row := range tableAfter(t, text, "<!-- the commands -->") {
		for _, name := range strings.Split(row[0], ", ") {
			found := false
			for _, c := range fado.Commands() {
				found = found || c.Name == name
			}
			if !found {
				t.Errorf("the chapter names %s, which is no command", name)
			}
		}
	}
	// The settings of the chapter are taken.
	s, err := parseSettings([]byte(fenceAfter(t, text, "<!-- the settings -->")))
	if err != nil || s.url != "https://fado.acme.example" || s.sessions.Idle != 4*time.Hour || s.sessions.Max != 7*24*time.Hour || s.grants != 14*24*time.Hour ||
		fmt.Sprint(s.proxies) != "[127.0.0.1/32]" {
		t.Errorf("the chapter's settings: %v %+v", err, s)
	}
}

// A sign-in through a proxy on the machine (ADR-0088, item 8): with the
// proxies of the settings, a failed sign-in is recorded at the address
// the proxy read, and not at the proxy's, nor at what the caller wrote
// in the header.
func TestASignInBehindAProxy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "acme.fado")
	settings := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settings, []byte(`{"proxies": ["127.0.0.1", "::1"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", path}, {"user", "add", "olga", "--kind", "person", "--system", "administrators", "--db", path}} {
		if code, _, said := tool(args...); code != 0 {
			t.Fatalf("%v: %s", args, said)
		}
	}
	code, out, said := tool("key", "new", "olga", "--label", "laptop", "--db", path)
	if code != 0 {
		t.Fatal(said)
	}
	key := strings.TrimSpace(out)
	addr, _, _ := serving(t, "--listen", "127.0.0.1:0", "--settings", settings, path)
	base := "http://" + addr
	client := &http.Client{Timeout: 10 * time.Second}

	form := url.Values{"do": {"passkey"}, "response": {`{"type":"public-key"}`}}
	req, err := http.NewRequest(http.MethodPost, base+"/auth/signin", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", base)
	// The caller wrote 192.0.2.1; the proxy added the address it saw.
	req.Header.Set("X-Forwarded-For", "192.0.2.1, 203.0.113.7")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("an answer that is no passkey's: %d", resp.StatusCode)
	}
	code, body := ask(t, client, "POST", base+"/v1/sign_ins", key, `{}`)
	if code != 200 || !strings.Contains(body, `"address":"203.0.113.7"`) || strings.Contains(body, "192.0.2.1") || strings.Contains(body, "127.0.0.1") {
		t.Errorf("the sign-ins of Olga: %d %s", code, body)
	}
}

func codeIn(body string) string {
	var answer struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	json.Unmarshal([]byte(body), &answer)
	return answer.Error.Code
}

// tableAfter reads the rows of the table that follows a marker of a
// chapter, the code marks taken off.
func tableAfter(t *testing.T, text, marker string) [][]string {
	t.Helper()
	_, rest, found := strings.Cut(text, marker+"\n")
	if !found {
		t.Fatalf("the chapter has no %s", marker)
	}
	body, _, _ := strings.Cut(rest, "\n\n")
	var out [][]string
	for i, line := range strings.Split(strings.TrimSpace(body), "\n") {
		if i < 2 {
			continue
		}
		var cells []string
		for _, cell := range strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|") {
			cells = append(cells, strings.ReplaceAll(strings.TrimSpace(cell), "`", ""))
		}
		out = append(out, cells)
	}
	return out
}

// The chapter's company sign-on, played against a server and a provider
// of OpenID Connect that the test runs: the settings of the chapter
// with the provider's address, the secret from the environment, Ewa
// added with her e-mail, and every row of its table.
func TestTheChapterOnACompanysSignOn(t *testing.T) {
	chapter, err := os.ReadFile(filepath.Join("..", "..", "docs", "manual", "signing-in.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(chapter), "\r\n", "\n")
	provider := signontest.New()
	defer provider.Close()

	// The chapter's settings, with the address of this provider and no
	// url: the server is on this machine.
	told, err := parseSettings([]byte(fenceAfter(t, text, "<!-- a company's sign-on -->")))
	if err != nil || len(told.signon) != 1 || told.signon[0].Name != "microsoft" || !told.signon[0].CompanyEmails || told.url != "https://fado.acme.example" {
		t.Fatalf("the chapter's settings: %v %+v", err, told)
	}
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	written, _ := json.Marshal(map[string]any{"signon": map[string]any{"microsoft": map[string]any{
		"label": told.signon[0].Label, "issuer": provider.Issuer, "client_id": provider.ClientID, "company_emails": false}}})
	if err := os.WriteFile(settings, written, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FADODB_SECRET_MICROSOFT__CLIENT_SECRET", provider.Secret)
	path := filepath.Join(dir, "acme.fado")
	for _, args := range [][]string{
		{"init", path},
		{"user", "add", "olga", "--kind", "person", "--system", "administrators", "--db", path},
	} {
		if code, _, said := tool(args...); code != 0 {
			t.Fatalf("%v: %s", args, said)
		}
	}
	_, key, _ := tool("key", "new", "olga", "--db", path)
	key = strings.TrimSpace(key)
	addr, said, _ := serving(t, "--listen", "127.0.0.1:0", "--settings", settings, path)
	base := "http://" + addr
	if strings.Contains(said.String(), "the sign-on microsoft reads the secret") {
		t.Errorf("the server says the sign-on has no secret:\n%s", said)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	create := strings.TrimPrefix(strings.TrimSpace(between(text, "**Olga adds Ewa first**, with her company e-mail:\n\n```\n", "\n```")), "fadodb exec create_user ")
	if code, body := ask(t, client, "POST", base+"/v1/create_user", key, strings.Trim(create, "'")); code != 200 || !strings.Contains(body, `"email":"ewa@acme.example"`) {
		t.Fatalf("Olga adds Ewa: %d %s", code, body)
	}

	// The page offers the button.
	ewa := newBrowser(t, base)
	if _, page := ewa.get("/auth/signin"); !strings.Contains(page, ">Sign in with Microsoft</button>") {
		t.Fatalf("the page offers no sign-on:\n%s", page)
	}
	signOn := func(b *browser) (int, string) {
		return b.post("/auth/signon", url.Values{"provider": {"microsoft"}, "next": {"/auth/account"}})
	}
	yes := true
	for _, row := range tableAfter(t, text, "<!-- signing on -->") {
		var got string
		switch row[0] {
		case "Ewa signs in with Microsoft the first time":
			provider.Person = signontest.Person{Subject: "oid-ewa", Email: "ewa@acme.example", Verified: &yes}
			_, page := signOn(ewa)
			_, account := ewa.get("/auth/account")
			if strings.Contains(page, `http-equiv="refresh" content="0; url=/auth/account"`) && strings.Contains(account, "signed in as <strong>ewa</strong>") {
				got = "she is signed in"
			}
			if _, body := ask(t, client, "POST", base+"/v1/user_changes", key, `{"id": "ewa"}`); strings.Contains(body, `"what":"signon_linked"`) {
				got += ", and her Microsoft account is tied to her user"
			}
		case "Ewa signs in again, her e-mail at Microsoft changed":
			provider.Person = signontest.Person{Subject: "oid-ewa", Email: "ewa.nowak@acme.example"}
			again := newBrowser(t, base)
			signOn(again)
			if _, account := again.get("/auth/account"); strings.Contains(account, "signed in as <strong>ewa</strong>") {
				got = "she is signed in: her account finds her"
			}
		case "Zed, who has no user, signs in with Microsoft", "another Microsoft account with Ewa's e-mail signs in":
			provider.Person = signontest.Person{Subject: "oid-zed", Email: "zed@acme.example", Verified: &yes}
			if strings.HasPrefix(row[0], "another") {
				provider.Person = signontest.Person{Subject: "oid-other", Email: "ewa@acme.example", Verified: &yes}
			}
			code, _ := signOn(newBrowser(t, base))
			got = "refused, " + lastCode(t, said)
			if code != http.StatusUnauthorized {
				got += ", status " + strconv.Itoa(code)
			}
			if strings.HasPrefix(row[0], "another") {
				got += ": her user is tied to her own"
			}
		case "Microsoft's answer comes to another browser than the one that began":
			provider.Person = signontest.Person{Subject: "oid-ewa", Email: "ewa@acme.example", Verified: &yes}
			began := newBrowser(t, base)
			began.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			req, _ := http.NewRequest(http.MethodPost, base+"/auth/signon", strings.NewReader("provider=microsoft"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", base)
			resp, err := began.client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			resp, err = began.client.Get(resp.Header.Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			callback := resp.Header.Get("Location")
			other := newBrowser(t, base)
			resp, err = other.client.Get(callback)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			got = "refused, " + lastCode(t, said)
		default:
			t.Fatalf("the test does not know the row %q", row[0])
		}
		if got != row[1] {
			t.Errorf("%s: %s, the chapter says %s", row[0], got, row[1])
		}
	}
	if _, body := ask(t, client, "POST", base+"/v1/sign_ins", key, `{"user": "ewa"}`); !strings.Contains(body, `"way":"signon"`) {
		t.Errorf("the sign-ins of Ewa: %s", body)
	}
}
