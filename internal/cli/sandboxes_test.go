package cli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/internal/store"
)

// The case of ADR-0137 at a server: Acme's server is started with
// sandboxes in its settings, Dan opens the one it has from its first day
// and tries an expense there, and Ann's expenses are where they were.

// acmeToServe makes Acme's database with an app of it, and answers its
// path and the keys of Olga and Dan.
func acmeToServe(t *testing.T) (path, olga, dan string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "acme.fado")
	db, err := fado.Open(path, fado.Options{Users: true, Outbox: leavesTheQueue,
		Actions: map[string]fado.ActionFunc{"bank.note": func(context.Context, *fado.ActionCall) (fado.Values, error) { return nil, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	both := []string{fado.GroupAdministrators, fado.GroupDesigners}
	as := fado.As(fado.Principal{System: both})
	for _, u := range []fado.User{{ID: "olga", Kind: "person", System: both}, {ID: "dan", Kind: "person", Name: "Dan", System: []string{fado.GroupDesigners}}, {ID: "ann", Kind: "person"}} {
		if _, err := db.CreateUser(ctx, u, as); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.DefineApp(ctx, []byte(`{"name": "Expenses", "label": "Expenses"}`), as); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DefineAction(ctx, []byte(`{"name": "bank.note"}`), as); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DefineClass(ctx, []byte(`{"name": "Expense", "app": "Expenses", "title": "what", "variables": {"what": {"type": "text"}},
 "states": {"initial": "filed", "list": ["filed", "paid"]}, "transitions": [{"name": "pay", "from": "filed", "to": "paid"}],
 "rules": [{"on": "transition", "name": "pay", "do": [{"action": "bank.note"}]}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`), as); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Create(ctx, "Expense", fado.Values{"what": "Ann's taxi"}, fado.As(fado.Principal{ID: "ann", Kind: "person"})); err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, id := range []string{"olga", "dan"} {
		key, err := db.CreateKey(ctx, id, "test", "", as)
		if err != nil {
			t.Fatal(err)
		}
		keys[id] = key.Secret
	}
	return path, keys["olga"], keys["dan"]
}

func settingsFile(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// theSandboxes asks a server for its sandboxes until it has as many as
// are wanted.
func theSandboxes(t *testing.T, addr, key string, want int) *fado.SandboxList {
	t.Helper()
	list := &fado.SandboxList{}
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		status, body := ask(t, http.DefaultClient, "POST", "http://"+addr+"/v1/list_sandboxes", key, "{}")
		if status != 200 {
			t.Fatalf("list_sandboxes: %d %s", status, body)
		}
		if err := json.Unmarshal([]byte(body), list); err != nil {
			t.Fatal(err)
		}
		if len(list.Sandboxes) == want {
			return list
		}
	}
	t.Fatalf("the server has %d sandboxes, want %d", len(list.Sandboxes), want)
	return nil
}

// inSandbox is a browser whose every host is the server, as the names of
// the sandboxes are.
func inSandbox(t *testing.T, addr, base string) *browser {
	t.Helper()
	b := newBrowser(t, base)
	b.client.Transport = &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}}
	t.Cleanup(b.client.CloseIdleConnections)
	return b
}

// opens opens a sandbox for the person of a key, in a browser of their
// own.
func opens(t *testing.T, addr, key, name string) (*browser, string) {
	t.Helper()
	status, body := ask(t, http.DefaultClient, "POST", "http://"+addr+"/v1/open_sandbox", key, `{"name": "`+name+`"}`)
	var entry fado.SandboxEntry
	if err := json.Unmarshal([]byte(body), &entry); status != 200 || err != nil {
		t.Fatalf("open_sandbox: %d %s", status, body)
	}
	base, path, _ := strings.Cut(entry.URL, "/auth/")
	b := inSandbox(t, addr, base)
	// The page sends them on by itself: to the page of the sandbox the
	// address names, and to the first one when it names another site.
	to, goesTo := "/expenses.html", "/expenses.html"
	if name != "sandbox" {
		to, goesTo = "//elsewhere.example/", "/"
	}
	if status, page := b.get("/auth/" + path + "&next=" + url.QueryEscape(to)); status != 200 || !strings.Contains(page, "You are signed in as") || !strings.Contains(page, `<a class="btn main" href="`+goesTo+`">`) || !strings.Contains(page, `url=`+goesTo+`"`) {
		t.Fatalf("the way into %s: %d %s", name, status, page)
	}
	return b, "/auth/" + path
}

func TestAServerMakesItsOwnSandboxes(t *testing.T) {
	path, olga, dan := acmeToServe(t)
	face := aFace(t, t.TempDir())
	t.Setenv("FADODB_SECRET_BANK__TOKEN", "the bank's token")
	addr, said, stop := serving(t, path, "--listen", "127.0.0.1:0", "--pages", face, "--settings", settingsFile(t, `{
  "outbound": {"connections": {"bank": ["bank.example"]}}, "sandboxes": {"most": 2}}`))
	_, port, _ := net.SplitHostPort(addr)

	// The one every server has is made by itself, and wakes when Dan
	// opens it.
	list := theSandboxes(t, addr, dan, 1)
	box := list.Sandboxes[0]
	if list.Most != 2 || box.Name != "sandbox" || !box.Default || !box.Asleep || box.URL != "http://sandbox.localhost:"+port || box.MadeBy != "" || box.Size == 0 {
		t.Errorf("the first sandbox: %+v, of at most %d", box, list.Most)
	}
	b, entry := opens(t, addr, dan, "sandbox")
	if status, page := b.get("/"); status != 200 || !strings.Contains(page, "The face of Acme") {
		t.Errorf("the pages of the sandbox: %d %s", status, page)
	}
	if status, body := b.command("whoami", `{}`); status != 200 || !strings.Contains(body, `"sandbox":{"of":"acme"}`) || !strings.Contains(body, `"id":"dan"`) || !strings.Contains(body, `"system_groups":["administrators","designers"]`) {
		t.Errorf("who Dan is there: %d %s", status, body)
	}
	if status, _ := inSandbox(t, addr, b.base).get(entry); status != 401 {
		t.Errorf("the way in used again: %d", status)
	}
	if theSandboxes(t, addr, dan, 1).Sandboxes[0].Asleep {
		t.Error("a sandbox Dan is in is said to be asleep")
	}

	// Dan tries an expense there. It reaches neither the server nor the
	// bank.
	if status, body := b.command("create", `{"class": "Expense", "values": {"what": "a test"}, "id": "t1"}`); status != 200 {
		t.Fatalf("an expense in the sandbox: %d %s", status, body)
	}
	if status, body := b.command("count", `{"class": "Expense"}`); status != 200 || !strings.Contains(body, `"count":1`) {
		t.Errorf("the expenses of the sandbox: %d %s", status, body)
	}
	if status, body := ask(t, http.DefaultClient, "POST", "http://"+addr+"/v1/count", dan, `{"class": "Expense"}`); status != 200 || !strings.Contains(body, `"count":1`) {
		t.Errorf("the expenses of the server: %d %s", status, body)
	}
	if status, body := ask(t, http.DefaultClient, "POST", "http://"+addr+"/v1/get", dan, `{"class": "Expense", "id": "t1"}`); status != 404 {
		t.Errorf("the test expense on the server: %d %s", status, body)
	}
	pay := `{"definition": {"name": "bank.pay", "connection": {"name": "bank", "secrets": ["token"]}, "request": {"method": "POST", "url": "\"https://bank.example/pay\"", "headers": {"Authorization": "SECRET(\"token\")"}, "body": "\"now\""}}}`
	if status, body := b.command("define_action", pay); status != 200 {
		t.Fatalf("an action defined in the sandbox: %d %s", status, body)
	}
	if status, body := b.command("try_action", `{"action": "bank.pay"}`); !strings.Contains(body, "outbound_off") || !strings.Contains(body, "a sandbox sends nothing outside") {
		t.Errorf("the action tried in the sandbox: %d %s", status, body)
	}
	if status, body := b.command("list_actions", `{}`); status != 200 || strings.Contains(body, `"there":true`) {
		t.Errorf("a secret of the server is in the sandbox: %d %s", status, body)
	}

	// A change is told as it comes, through the server.
	req, _ := http.NewRequest("POST", b.base+"/v1/subscribe", strings.NewReader(`{"classes": ["Expense"]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", b.base)
	stream, err := b.client.Do(req)
	if err != nil || stream.StatusCode != 200 {
		t.Fatalf("the changes of the sandbox: %v %v", stream, err)
	}
	defer stream.Body.Close()
	told := make(chan string, 1)
	go func() {
		for lines := bufio.NewScanner(stream.Body); lines.Scan(); {
			if strings.Contains(lines.Text(), "t2") {
				told <- lines.Text()
				return
			}
		}
	}()
	if status, body := b.command("create", `{"class": "Expense", "values": {"what": "another"}, "id": "t2"}`); status != 200 {
		t.Fatalf("another expense: %d %s", status, body)
	}
	select {
	case <-told:
	case <-time.After(5 * time.Second):
		t.Error("the change was not told through the server")
	}

	// Dan makes another, and Olga takes it away.
	server := func(key, command, object string) (int, string) {
		t.Helper()
		return ask(t, http.DefaultClient, "POST", "http://"+addr+"/v1/"+command, key, object)
	}
	if status, body := server(dan, "make_sandbox", `{"name": "second-approval"}`); status != 200 || !strings.Contains(body, `"made_by":"dan"`) || !strings.Contains(body, "http://second-approval.localhost:"+port) {
		t.Errorf("another sandbox: %d %s", status, body)
	}
	if status, body := server(dan, "make_sandbox", `{"name": "third"}`); status != 422 || !strings.Contains(body, "2 of 2 sandboxes: remove one first") {
		t.Errorf("a third of two: %d %s", status, body)
	}
	second, _ := opens(t, addr, dan, "second-approval")
	if status, body := second.command("create", `{"class": "Expense", "values": {"what": "with an approval"}}`); status != 200 {
		t.Errorf("an expense in the second: %d %s", status, body)
	}
	if status, body := server(olga, "preview_remove", `{"sandbox": "second-approval"}`); status != 200 || !strings.Contains(body, `{"name":"Expense","documents":1}`) {
		t.Errorf("what goes with the second: %d %s", status, body)
	}
	if status, body := server(olga, "remove_sandbox", `{"name": "second-approval"}`); status != 200 || !strings.Contains(body, `{"name":"Expense","documents":1}`) {
		t.Errorf("the removal: %d %s", status, body)
	}
	if status, _ := second.get("/"); status != 404 {
		t.Errorf("the address of one that was removed: %d", status)
	}
	if status, _ := inSandbox(t, addr, "http://nobody.localhost:"+port).get("/v1/health"); status != 404 {
		t.Errorf("the address of one that never was: %d", status)
	}
	folder := strings.TrimSuffix(path, ".fado") + "-sandboxes"
	if left, err := os.ReadDir(folder); err != nil || len(left) != 1 || left[0].Name() != "sandbox" {
		t.Errorf("the folder of the sandboxes: %v, %v", left, err)
	}

	// Dan leaves the designers of the server, and what Dan has open in
	// the sandbox ends.
	if status, body := server(olga, "set_user", `{"id": "dan", "system_groups": []}`); status != 200 {
		t.Fatalf("Dan leaves the designers: %d %s", status, body)
	}
	if status, body := b.command("whoami", `{}`); status != 401 {
		t.Errorf("Dan in the sandbox after leaving the designers: %d %s", status, body)
	}
	if status, _ := server(dan, "list_sandboxes", `{}`); status != 403 {
		t.Errorf("the list for Dan, who designs no more: %d", status)
	}

	// The server ends its sandboxes with itself.
	if code := stop(); code != 0 {
		t.Errorf("the server ended with %d", code)
	}
	lines := said.String()
	for _, want := range []string{"at most 2, each at http://NAME.localhost:" + port, "it made the sandbox sandbox of acme, at http://sandbox.localhost:" + port, `{"sandbox":"sandbox","time":`} {
		if !strings.Contains(lines, want) {
			t.Errorf("the server did not say %q:\n%s", want, lines)
		}
	}
	if strings.Contains(lines, "ticket=") || strings.Contains(lines, "fadot_") {
		t.Errorf("the log holds a way in:\n%s", lines)
	}
	db, err := fado.Open(filepath.Join(folder, "sandbox", "sandbox.fado"), fado.Options{Users: true, Alone: "the test"})
	if err != nil {
		t.Fatalf("the sandbox after the server: %v", err)
	}
	db.Close()

	// Started again, the server has the sandbox it had.
	addr, said, _ = serving(t, path, "--listen", "127.0.0.1:0", "--settings", settingsFile(t, `{"sandboxes": {"most": 2}}`))
	again, _ := opens(t, addr, olga, "sandbox")
	if status, body := again.command("count", `{"class": "Expense"}`); status != 200 || !strings.Contains(body, `"count":2`) {
		t.Errorf("the expenses of the sandbox, the server started again: %d %s", status, body)
	}
	if strings.Contains(said.String(), "it made the sandbox") {
		t.Errorf("the server made it again:\n%s", said)
	}
}

// A sandbox answers as soon as it can, while the end of the request may
// still be on its way to it. The reply is passed on at once, and the
// rest of the request reaches the sandbox: neither cuts the other short.
func TestASandboxAnswersBeforeTheRequestEnds(t *testing.T) {
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		both := http.NewResponseController(w)
		_ = both.EnableFullDuplex()
		first := make([]byte, len("first "))
		_, _ = io.ReadFull(r.Body, first)
		_, _ = io.WriteString(w, "open\n")
		_ = both.Flush()
		rest, err := io.ReadAll(r.Body)
		_, _ = fmt.Fprintf(w, "%s%s, %v\n", first, rest, err)
	}))
	defer box.Close()
	k, err := newSandboxKeeper(filepath.Join(t.TempDir(), "acme.fado"), &settings{sandboxes: &sandboxSetting{most: 1}}, "", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k.pass(w, r, &sandboxRun{addr: box.Listener.Addr().String()})
	}))
	defer front.Close()

	conn, err := net.Dial("tcp", front.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(conn, "POST /v1/subscribe HTTP/1.1\r\nHost: sandbox.localhost\r\nContent-Length: 12\r\n\r\nfirst ")
	reply, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("the reply was held back until the request ended: %v", err)
	}
	defer reply.Body.Close()
	lines := bufio.NewReader(reply.Body)
	if line, err := lines.ReadString('\n'); line != "open\n" {
		t.Fatalf("the reply begins with %q, %v", line, err)
	}
	_, _ = io.WriteString(conn, "second")
	if line, err := lines.ReadString('\n'); line != "first second, <nil>\n" {
		t.Errorf("the reply goes on with %q, %v", line, err)
	}
}

// Dan works on the server and says of a command which sandbox it is meant
// for (ADR-0137, item 13): it is carried out there as Dan, with what Dan
// may do there, and the server's own expenses stay as they were.
func TestACommandOfTheServerInItsSandbox(t *testing.T) {
	path, olga, dan := acmeToServe(t)
	addr, said, _ := serving(t, path, "--listen", "127.0.0.1:0", "--settings", settingsFile(t, `{"sandboxes": {"most": 1}}`))
	_, port, _ := net.SplitHostPort(addr)
	theSandboxes(t, addr, dan, 1)
	server := func(key, command, object string) (int, string) {
		t.Helper()
		return ask(t, http.DefaultClient, "POST", "http://"+addr+"/v1/"+command, key, object)
	}
	is := func(what string, status int, body string, want int, holds ...string) {
		t.Helper()
		if status != want {
			t.Errorf("%s: %d %s, want %d", what, status, body, want)
		}
		for _, text := range holds {
			if !strings.Contains(body, text) {
				t.Errorf("%s: %s, without %s", what, body, text)
			}
		}
	}

	// The sandbox sleeps, and the first command wakes it.
	status, body := server(dan, "create", `{"class": "Expense", "id": "t1", "values": {"what": "Train to Łódź"}, "sandbox": "sandbox"}`)
	is("an expense in the sandbox", status, body, 200, `"id":"t1"`, `"created_by":"dan"`, "Train to Łódź")
	status, body = server(dan, "whoami", `{"sandbox": "sandbox"}`)
	is("who Dan is there", status, body, 200, `"sandbox":{"of":"acme"}`, `"system_groups":["administrators","designers"]`)
	status, body = server(dan, "create_user", `{"id": "test-ann", "kind": "person", "sandbox": "sandbox"}`)
	is("a test person made there", status, body, 200, `"id":"test-ann"`)
	status, body = server(dan, "create_user", `{"id": "test-ann", "kind": "person"}`)
	is("a person made on the server by Dan, who administers it not", status, body, 403)
	status, body = server(dan, "count", `{"class": "Expense", "sandbox": "sandbox"}`)
	is("the expenses of the sandbox", status, body, 200, `"count":1`)
	status, body = server(dan, "get", `{"class": "Expense", "id": "t1"}`)
	is("the test expense on the server", status, body, 404)

	// What changed there is waited for there.
	status, body = server(dan, "wait_for_changes", `{"classes": ["Expense"], "seconds": 0, "sandbox": "sandbox"}`)
	is("the end of the sandbox's log", status, body, 200, `"after":`)
	var end struct{ After string }
	if err := json.Unmarshal([]byte(body), &end); err != nil {
		t.Fatal(err)
	}
	waited := make(chan string, 1)
	go func() {
		_, body := ask(t, http.DefaultClient, "POST", "http://"+addr+"/v1/wait_for_changes", dan, `{"classes": ["Expense"], "seconds": 20, "after": "`+end.After+`", "sandbox": "sandbox"}`)
		waited <- body
	}()
	status, body = server(dan, "transition", `{"class": "Expense", "id": "t1", "transition": "pay", "sandbox": "sandbox"}`)
	is("the test expense is paid", status, body, 200, `"state":"paid"`)
	select {
	case body := <-waited:
		if !strings.Contains(body, `"doc_id":"t1"`) {
			t.Errorf("the change waited for: %s", body)
		}
	case <-time.After(10 * time.Second):
		t.Error("nobody was told of the change in the sandbox")
	}

	// A refusal is the sandbox's, with its status, and in its log.
	status, body = server(dan, "transition", `{"class": "Expense", "id": "t1", "transition": "pay", "sandbox": "sandbox"}`)
	is("an expense paid twice", status, body, 409, `"code":"wrong_state"`)
	status, body = server(dan, "define_class", `{"definition": {"name": "Broken", "variables": {"x": {"formula": "NOPE()"}}}, "sandbox": "sandbox"}`)
	is("a class that is refused there", status, body, 422, `"code":"bad_definition"`, `"diagnostics":[`)
	status, body = server(dan, "refusals", `{"limit": 10, "sandbox": "sandbox"}`)
	is("the refusals of the sandbox", status, body, 200, `"code":"wrong_state"`)
	status, body = server(olga, "refusals", `{"limit": 10}`)
	if is("the refusals of the server", status, body, 200, `"code":"forbidden"`); strings.Contains(body, "wrong_state") {
		t.Errorf("the server keeps a refusal of its sandbox: %s", body)
	}

	// Many at once, as a page or an agent sends them.
	var all sync.WaitGroup
	for i := range 40 {
		all.Go(func() {
			if status, body := ask(t, http.DefaultClient, "POST", "http://"+addr+"/v1/create", dan, fmt.Sprintf(`{"class": "Expense", "id": "m%d", "values": {"what": "one of many"}, "sandbox": "sandbox"}`, i)); status != 200 {
				t.Errorf("one of forty: %d %s", status, body)
			}
			if status, body := ask(t, http.DefaultClient, "POST", "http://"+addr+"/v1/get", dan, fmt.Sprintf(`{"class": "Expense", "id": "m%d", "sandbox": "sandbox"}`, i)); status != 200 {
				t.Errorf("one of forty read: %d %s", status, body)
			}
		})
	}
	all.Wait()
	status, body = server(dan, "count", `{"class": "Expense", "sandbox": "sandbox"}`)
	is("the expenses of the sandbox after forty more", status, body, 200, `"count":41`)

	// Nobody but its server says at the sandbox who sends a command.
	outside := inSandbox(t, addr, "http://sandbox.localhost:"+port)
	for _, secret := range []string{"", "a guess", rand.Text()} {
		req, _ := http.NewRequest("POST", outside.base+"/v1/whoami", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", serverScheme+secret)
		req.Header.Set(serverCaller, `{"id":"olga"}`)
		reply, err := outside.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		reply.Body.Close()
		if reply.StatusCode != 401 {
			t.Errorf("somebody who says it is the server, with the secret %q: %d", secret, reply.StatusCode)
		}
	}

	// Olga disables Dan there: the sandbox lets Dan in no more, and says so.
	status, body = server(olga, "set_user", `{"id": "dan", "disabled": true, "sandbox": "sandbox"}`)
	is("Dan is disabled in the sandbox", status, body, 200)
	status, body = server(dan, "whoami", `{"sandbox": "sandbox"}`)
	is("Dan in the sandbox after that", status, body, 403, `"code":"forbidden"`, "the sandbox sandbox does not let dan in")
	status, body = server(dan, "whoami", `{}`)
	is("Dan on the server after that", status, body, 200)

	lines := said.String()
	for _, want := range []string{
		`"command":"create","user":"dan","to_sandbox":"sandbox","status":200`,
		`"command":"create","user":"dan","status":200`,
		`"command":"transition","user":"dan","to_sandbox":"sandbox","status":409,"code":"wrong_state"`,
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("the log does not hold %s:\n%s", want, lines)
		}
	}
	if strings.Contains(lines, serverScheme) || strings.Contains(lines, "Łódź") {
		t.Errorf("the log holds what it must not:\n%s", lines)
	}
}

// Dan tries a class where nobody decides on what they filed themselves
// (ADR-0137, item 23): the expense is Dan's, and Test Ann, whom Dan made
// in the sandbox, approves it. Olga reads there who did what, and who
// played whom.
func TestAStepPlayedInASandbox(t *testing.T) {
	path, olga, dan := acmeToServe(t)
	addr, said, _ := serving(t, path, "--listen", "127.0.0.1:0", "--settings", settingsFile(t, `{"sandboxes": {"most": 1}}`))
	theSandboxes(t, addr, dan, 1)
	send := func(what, key, command, object string, want int, holds ...string) string {
		t.Helper()
		status, body := ask(t, http.DefaultClient, "POST", "http://"+addr+"/v1/"+command, key, object)
		if status != want {
			t.Errorf("%s: %d %s, want %d", what, status, body, want)
		}
		for _, text := range holds {
			if !strings.Contains(body, text) {
				t.Errorf("%s: %s, without %s", what, body, text)
			}
		}
		return body
	}
	const there = `, "sandbox": "sandbox"}`
	const asAnn = `, "sandbox": "sandbox", "as": "test-ann"}`

	send("the class", dan, "define_class", `{"definition": {"name": "Trip", "variables": {"where": {"type": "text"}}, "states": {"initial": "filed", "list": ["filed", "approved"]},
		"transitions": [{"name": "approve", "from": "filed", "to": "approved"}],
		"access": {"read": "TRUE", "create": "TRUE", "update": "FALSE", "delete": "FALSE", "transition": {"approve": "AND(INGROUP(\"managers\"), CREATEDBY() <> USER())"}}}`+there, 200)
	send("Test Ann before she is made", dan, "whoami", `{`+asAnn[2:], 404, `"code":"unknown_user"`, `"path":"/as"`)
	send("Test Ann", dan, "create_user", `{"id": "test-ann", "kind": "person", "groups": ["managers"]`+there, 200)
	send("who she is", dan, "whoami", `{`+asAnn[2:], 200, `"id":"test-ann"`, `"groups":["managers"]`)
	send("Dan files a trip", dan, "create", `{"class": "Trip", "id": "t1", "values": {"where": "Lisbon"}`+there, 200, `"created_by":"dan"`)
	send("Dan approves it", dan, "transition", `{"class": "Trip", "id": "t1", "transition": "approve"`+there, 403, `"code":"forbidden"`)
	send("Test Ann changes it, which nobody may", dan, "set", `{"class": "Trip", "id": "t1", "values": {"where": "Oslo"}`+asAnn, 403, `test-ann may not`)
	send("Test Ann approves it", dan, "transition", `{"class": "Trip", "id": "t1", "transition": "approve"`+asAnn, 200, `"state":"approved"`)
	send("Ann of the server, played", dan, "whoami", `{"sandbox": "sandbox", "as": "ann"}`, 403, "ann is a person of the server, and nobody plays one", `"path":"/as"`)
	send("Dan plays her outside a sandbox", dan, "whoami", `{"as": "test-ann"}`, 400, `"path":"/as"`)

	send("the events of the trip", dan, "events", `{"class": "Trip", "id": "t1"`+there, 200, `"actor_id":"test-ann","actor_kind":"person","played_by":"dan"`)
	page := send("the log of the sandbox", olga, "log", `{"class": "Trip", "id": "t1"`+there, 200)
	var log struct {
		Entries []fado.LogEntry
	}
	if err := json.Unmarshal([]byte(page), &log); err != nil {
		t.Fatal(err)
	}
	lines := map[string]bool{}
	for _, e := range log.Entries {
		lines[strings.Join([]string{e.Log, e.By, e.As, e.What, e.Outcome, e.Code}, " ")] = true
	}
	for _, want := range []string{"events dan  create done ", "refusals dan  approve refused forbidden", "refusals test-ann  set refused forbidden", "events test-ann  approve done ",
		"played dan test-ann set done ", "played dan test-ann approve done "} {
		if !lines[want] {
			t.Errorf("the log of the sandbox does not hold %q:\n%s", want, page)
		}
	}
	if len(lines) != 6 {
		t.Errorf("the log of the trip has %d lines: %s", len(lines), page)
	}
	send("the log of the server", olga, "log", `{"logs": ["played"]}`, 200, `"entries":[]`)
	// What the server refused it keeps itself.
	send("the refusals of the server", olga, "refusals", `{"limit": 10}`, 200, `"path":"/as"`, `"name":"sandbox"`)
	if want := `"command":"transition","user":"dan","to_sandbox":"sandbox","played_as":"test-ann","status":200`; !strings.Contains(said.String(), want) {
		t.Errorf("the lines of the server do not hold %s:\n%s", want, said.String())
	}
}

// What the server says when a sandbox does not answer it as a sandbox
// does: that its time was up, or that nobody knows what became of the
// command.
func TestASandboxThatDoesNotAnswer(t *testing.T) {
	var does atomic.Pointer[http.HandlerFunc] // one whose caller left may still be at work
	answers := func(as http.HandlerFunc) { does.Store(&as) }
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { (*does.Load())(w, r) }))
	defer box.Close()
	k, err := newSandboxKeeper(filepath.Join(t.TempDir(), "acme.fado"), &settings{sandboxes: &sandboxSetting{most: 1}}, "", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	k.People(func() int64 { return 0 }, func() []store.SandboxMember { return nil })
	k.box("sandbox").runs.Store(&sandboxRun{addr: box.Listener.Addr().String(), secret: "the secret", gone: make(chan struct{})})
	send := func(ctx context.Context) ([]byte, error) {
		return k.Send(ctx, "sandbox", store.SandboxCaller{ID: "dan~agent", Name: "Łuć's\nagent", For: "dan"}, "create", []byte(`{"class":"Expense"}`))
	}

	answers(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, _ = fmt.Fprintf(w, "%s %s %s %s %s\n", r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get(serverCaller), body)
	})
	if got, err := send(t.Context()); err != nil || string(got) != `POST /v1/create Fado-Server the secret {"id":"dan~agent","name":"Łuć's\nagent","for":"dan"} {"class":"Expense"}` {
		t.Errorf("what a sandbox is sent: %s, %v", got, err)
	}
	for what, c := range map[string]struct {
		does http.HandlerFunc
		says string
	}{
		"one that breaks off": {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, "no answer came from the sandbox sandbox"},
		"one that breaks off in its answer": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "100")
			_, _ = io.WriteString(w, `{"document":`)
		}, "no answer came from the sandbox sandbox"},
		"one that says nothing a sandbox says": {func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "bad gateway", http.StatusBadGateway) }, "with the status 502 and no refusal"},
	} {
		answers(c.does)
		got, err := send(t.Context())
		if got != nil || fado.ErrorCode(err) != "storage" || !strings.Contains(err.Error(), c.says) || !strings.Contains(err.Error(), "read what it would have changed") {
			t.Errorf("%s: %s, %v", what, got, err)
		}
	}
	answers(func(_ http.ResponseWriter, r *http.Request) {
		// Read to its end, as a door does: the caller who leaves is seen then.
		_, _ = io.ReadAll(r.Body)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if got, err := send(ctx); got != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("one that takes longer than a command may: %s, %v", got, err)
	}
	if k.box("sandbox").inUse.Load() != 0 {
		t.Error("the sandbox is held in use by commands that ended")
	}
}

// A sandbox nobody uses is asleep, and wakes for whoever opens it; what
// somebody follows keeps it awake.
func TestASandboxSleeps(t *testing.T) {
	idle, look := sandboxIdle, sandboxLook
	sandboxIdle, sandboxLook = 30*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { sandboxIdle, sandboxLook = idle, look })
	path, _, dan := acmeToServe(t)
	addr, _, stop := serving(t, path, "--listen", "127.0.0.1:0", "--settings", settingsFile(t, `{"sandboxes": {"most": 1}}`))
	defer stop()
	theSandboxes(t, addr, dan, 1)
	b, _ := opens(t, addr, dan, "sandbox")
	asleep := func(want bool) bool {
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if theSandboxes(t, addr, dan, 1).Sandboxes[0].Asleep == want {
				return true
			}
		}
		return false
	}
	if !asleep(true) {
		t.Fatal("a sandbox nobody uses does not sleep")
	}
	if status, body := b.command("whoami", `{}`); status != 200 {
		t.Errorf("Dan comes back: %d %s", status, body)
	}
	ctx, leave := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "POST", b.base+"/v1/subscribe", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", b.base)
	stream, err := b.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	time.Sleep(10 * sandboxIdle)
	if theSandboxes(t, addr, dan, 1).Sandboxes[0].Asleep {
		t.Error("a sandbox somebody follows sleeps")
	}
	leave()
	if !asleep(true) {
		t.Error("it does not sleep after they left")
	}
}

// The list says of a sandbox that runs that it is awake, also in the
// moment the server is busy with it: when it tells it who the people are,
// or looks whether anybody still uses it.
func TestABusySandboxIsNotCalledAsleep(t *testing.T) {
	k, err := newSandboxKeeper(filepath.Join(t.TempDir(), "acme.fado"), &settings{sandboxes: &sandboxSetting{most: 1}}, "", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(k.at("sandbox"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(k.file("sandbox"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	b, run := k.box("sandbox"), &sandboxRun{gone: make(chan struct{})}
	b.runs.Store(run)
	b.mu.Lock()
	defer b.mu.Unlock()
	if look := k.Look("sandbox"); look.Asleep || look.Missing {
		t.Errorf("a sandbox that runs, while the server is busy with it: %+v", look)
	}
	close(run.gone)
	if look := k.Look("sandbox"); !look.Asleep {
		t.Errorf("a sandbox whose program ended: %+v", look)
	}
}

// The addresses of the sandboxes, as the settings write them.
func TestTheAddressesOfSandboxes(t *testing.T) {
	h, err := newSandboxHosts("https://{name}-acme.fado.example", "https://acme.fado.example")
	if err != nil || h.address("second") != "https://second-acme.fado.example" {
		t.Fatalf("the address: %v %v", h, err)
	}
	for host, want := range map[string]string{
		"second-acme.fado.example": "second", "Second-ACME.fado.example:443": "second", "acme.fado.example": "", "-acme.fado.example": "",
		"fado.example": "", "second-acme.fado.example.evil.example": "", "127.0.0.1:8080": "", "": "",
	} {
		if got := h.name(host); got != want {
			t.Errorf("the sandbox at %q: %q, want %q", host, got, want)
		}
	}
	// The server's own address is never a sandbox's, though it has the form.
	h, err = newSandboxHosts("https://{name}.fado.example", "https://acme.fado.example")
	if err != nil || h.name("acme.fado.example") != "" || h.name("second.fado.example") != "second" {
		t.Errorf("the server among its sandboxes: %+v, %v", h, err)
	}
	for _, form := range []string{"", "https://acme.fado.example", "https://{name}", "https://{name}acme.fado.example", "ftp://{name}.fado.example", "https://{name}.fado.example/app",
		"https://{name}.{name}.example", "https://acme.example:{name}", "{name}.fado.example", "https://{name}.localhost:x"} {
		if h, err := newSandboxHosts(form, ""); err == nil {
			t.Errorf("%q is taken: %+v", form, h)
		}
	}
}

// What the settings may say of sandboxes, and what stops a server that
// could not serve them.
func TestTheSettingsOfSandboxes(t *testing.T) {
	s, err := parseSettings([]byte(`{"sandboxes": {"most": 3, "folder": "/srv/fado/acme/sandboxes", "url": "https://{name}-acme.fado.example"}}`))
	if err != nil || !reflect.DeepEqual(s.sandboxes, &sandboxSetting{3, "/srv/fado/acme/sandboxes", "https://{name}-acme.fado.example"}) {
		t.Fatalf("the settings: %+v, %v", s, err)
	}
	for text, want := range map[string]string{
		`{"sandboxes": {}}`:                                          "sandboxes needs most",
		`{"sandboxes": {"most": 0}}`:                                 "from 1 to 100, and here it is 0",
		`{"sandboxes": {"most": 101}}`:                               "from 1 to 100",
		`{"sandboxes": {"most": "3"}}`:                               "from 1 to 100",
		`{"sandboxes": {"most": 3, "folder": 7}}`:                    "sandboxes.folder",
		`{"sandboxes": {"most": 3, "url": "https://acme.example"}}`:  "{name} once",
		`{"sandboxes": {"most": 3, "outbound": {"connections":{}}}}`: "outbound",
	} {
		if _, err := parseSettings([]byte(text)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", text, err, want)
		}
	}
	path, _, _ := acmeToServe(t)
	if code, _, said := tool("serve", path, "--settings", settingsFile(t, `{"url": "https://acme.fado.example", "sandboxes": {"most": 3}}`)); code != 2 || !strings.Contains(said, "give sandboxes.url") {
		t.Errorf("a server reached from elsewhere, with no address for its sandboxes: %d %s", code, said)
	}
	if code, _, said := tool("serve", path, "--listen", ":0", "--plain-http", "--settings", settingsFile(t, `{"sandboxes": {"most": 3}}`)); code != 2 || !strings.Contains(said, "give sandboxes.url") {
		t.Errorf("a server that listens beyond this machine: %d %s", code, said)
	}
}

// The program of a sandbox gets nothing of the server's secrets, and
// says so to whoever starts it by hand.
func TestTheProgramOfASandbox(t *testing.T) {
	got := sandboxEnv([]string{"HOME=/home/acme", "FADODB_SECRET_BANK__TOKEN=x", "PGPASSWORD=y", "TZ=UTC", "ANTHROPIC_API_KEY=z"})
	if !reflect.DeepEqual(got, []string{"HOME=/home/acme", "TZ=UTC"}) {
		t.Errorf("the environment of a sandbox: %v", got)
	}
	var out strings.Builder
	if code := runSandboxProgram(strings.NewReader(""), &out, &out); code != 1 || !strings.Contains(out.String(), "it is started by a server") {
		t.Errorf("started by hand: %d %s", code, out.String())
	}
	path, _, _ := acmeToServe(t)
	setup, _ := json.Marshal(sandboxSetup{Name: "x", File: path, URL: "http://x.localhost:1"})
	out.Reset()
	if code := runSandboxProgram(strings.NewReader(string(setup)+"\n"), &out, &out); code != 1 || !strings.Contains(out.String(), "is no sandbox") {
		t.Errorf("told to serve what is no sandbox: %d %s", code, out.String())
	}
	if e := new(fado.Error); !errors.As(nothingSent(), &e) {
		t.Error("what a sandbox does not send is no refusal of the engine")
	}
}

// The chapter on serving, "The sandboxes of a server", played against a
// server: its settings, what the server says, a sandbox made from a
// terminal, what is in it and what is said at the limit.
func TestTheChapterOnTheSandboxes(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "..", "docs", "manual", "serving-a-database.md"))
	if err != nil {
		t.Fatal(err)
	}
	chapter := strings.ReplaceAll(string(text), "\r\n", "\n")
	path, _, dan := acmeToServe(t)
	db, err := fado.Open(path, fado.Options{Users: true, Outbox: leavesTheQueue})
	if err != nil {
		t.Fatal(err)
	}
	as := fado.As(fado.Principal{System: []string{fado.GroupAdministrators, fado.GroupDesigners}})
	if _, err := db.DefineTable(t.Context(), []byte(`{"name": "Vendors", "columns": {"code": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}`), as); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ImportRows(t.Context(), "Vendors", []fado.Values{{"code": "globex"}}, as); err != nil {
		t.Fatal(err)
	}
	db.Close()

	addr, said, _ := serving(t, path, "--listen", "127.0.0.1:0", "--settings", settingsFile(t, fenceAfter(t, chapter, "<!-- the settings of sandboxes -->")))
	theSandboxes(t, addr, dan, 1)
	_, port, _ := net.SplitHostPort(addr)
	here := func(s string) string { return strings.ReplaceAll(s, port, "8080") }
	folder := filepath.Join(filepath.Dir(path), "acme-sandboxes")
	lines := strings.Split(strings.TrimSpace(fenceAfter(t, chapter, "<!-- what it says of the sandboxes -->")), "\n")
	for _, line := range lines {
		var got string
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && !strings.Contains(got, line); time.Sleep(10 * time.Millisecond) {
			got = strings.ReplaceAll(here(said.String()), folder, "acme-sandboxes")
		}
		if !strings.Contains(got, line) {
			t.Errorf("the chapter says %q, and the server\n%s", line, got)
		}
	}

	t.Setenv("FADODB_URL", "http://"+addr)
	t.Setenv("FADODB_KEY", dan)
	typed := strings.TrimSpace(fenceAfter(t, chapter, "<!-- a sandbox is made -->"))
	object := typed[strings.Index(typed, "'")+1 : len(typed)-1]
	code, out, wrong := tool("exec", strings.Fields(typed)[2], object)
	if code != 0 {
		t.Fatalf("%s: %d %s", typed, code, wrong)
	}
	var shown, got struct{ Sandbox map[string]any }
	if err := json.Unmarshal([]byte(between(between(chapter, "<!-- a sandbox is made -->", "<!-- what a sandbox"), "```jsonc\n", "\n```")), &shown); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(here(out)), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for member, want := range shown.Sandbox {
		if have := got.Sandbox[member]; member != "made_at" && member != "size" && !reflect.DeepEqual(have, want) {
			t.Errorf("the chapter answers %s: %v, and the server %v", member, want, have)
		}
	}
	if len(got.Sandbox) != len(shown.Sandbox) {
		t.Errorf("the server answers %v, and the chapter shows %v", got.Sandbox, shown.Sandbox)
	}
	exec := func(typed string) (int, string, string) {
		t.Helper()
		code, out, wrong := tool("exec", strings.Fields(typed)[2], typed[strings.Index(typed, "'")+1:strings.LastIndex(typed, "'")])
		var line bytes.Buffer
		if err := json.Compact(&line, []byte(out+wrong)); err != nil {
			t.Errorf("%s: %v: %s%s", typed, err, out, wrong)
		}
		return code, line.String(), wrong
	}
	if code, out, wrong := exec(fenceAfter(t, chapter, "<!-- a command for a sandbox -->")); code != 0 || !strings.Contains(out, `"created_by":"dan"`) {
		t.Errorf("the command for the sandbox: %d %s%s", code, out, wrong)
	}
	typed = strings.TrimSpace(fenceAfter(t, chapter, "<!-- the server has none -->"))
	want := between(between(chapter, "<!-- the server has none -->", "This is how an agent works"), "```jsonc\n", "\n```")
	if code, out, _ := exec(typed); code == 0 || out != want {
		t.Errorf("%s: %d %s, and the chapter says %s", typed, code, out, want)
	}
	if code, out, wrong := exec(strings.TrimSuffix(typed, "}'") + `, "sandbox": "second-approval"}'`); code != 0 || !strings.Contains(out, `"id":"t1"`) {
		t.Errorf("the expense in the sandbox: %d %s%s", code, out, wrong)
	}
	for _, mark := range []string{"<!-- a test person -->", "<!-- a step played as them -->"} {
		if code, out, wrong := exec(strings.TrimSpace(fenceAfter(t, chapter, mark))); code != 0 {
			t.Errorf("%s: %d %s%s", mark, code, out, wrong)
		}
	}
	var events struct{ Events []map[string]any }
	if code, out, wrong := tool("exec", "events", `{"class": "Expense", "id": "t1", "sandbox": "second-approval"}`); code != 0 || json.Unmarshal([]byte(out), &events) != nil {
		t.Fatalf("the events of the expense: %d %s%s", code, out, wrong)
	}
	var tells map[string]any
	if err := json.Unmarshal([]byte(fenceAfter(t, chapter, "<!-- the event of a played step -->")), &tells); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(events.Events, func(ev map[string]any) bool {
		for member, want := range tells {
			if ev[member] != want {
				return false
			}
		}
		return true
	}) {
		t.Errorf("the chapter tells of the event %v, and there are %v", tells, events.Events)
	}
	if code, _, wrong := tool("exec", "make_sandbox", `{"name": "third"}`); code == 0 || !strings.Contains(wrong, strings.TrimSpace(fenceAfter(t, chapter, "<!-- at the limit of sandboxes -->"))) {
		t.Errorf("at the limit: %d %s", code, wrong)
	}
}
