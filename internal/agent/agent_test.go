package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestReadSettings(t *testing.T) {
	work := `{"class": "Errand", "state": "answered", "reads": "reply", "turns": "turns", "claim": "claim", "on": "go_on", "rest": "rest"`
	good := `{"server": "https://fado.acme.example/", "client": "agent", "listen": "127.0.0.1:8090", "work": [` + work + `}]}`
	set, err := ReadSettings([]byte(good))
	if err != nil {
		t.Fatal(err)
	}
	if set.Server != "https://fado.acme.example" {
		t.Errorf("the server is kept as %q", set.Server)
	}
	if w := set.Work[0]; w.For != ForCreator || w.Writes != WritesSandbox || w.MostSteps != DefaultMostSteps {
		t.Errorf("what was left out became %q, %q and %d", w.For, w.Writes, w.MostSteps)
	}
	if !set.Work[0].runs("delete") {
		t.Error("work that names no commands runs every one the door offers")
	}

	for _, c := range []struct{ name, text, says string }{
		{"no JSON", `server: x`, "no JSON object"},
		{"two objects", good + good, "more than one"},
		{"a member it does not have", `{"server": "https://a.example", "key": "k", "work": [` + work + `}]}`, "no JSON object"},
		{"no server", `{"work": [` + work + `}]}`, "server:"},
		{"a server with a path", `{"server": "https://a.example/mcp", "client": "agent", "listen": ":1", "work": [` + work + `}]}`, "no path"},
		{"no work", `{"server": "https://a.example", "work": []}`, "name no work"},
		{"a member of work left out", `{"server": "https://a.example", "client": "agent", "listen": ":1", "work": [{"class": "Errand"}]}`, "work[0].state"},
		{"for somebody else", `{"server": "https://a.example", "work": [` + work + `, "for": "olga"}]}`, "work[0].for"},
		{"writes somewhere else", `{"server": "https://a.example", "client": "agent", "listen": ":1", "work": [` + work + `, "writes": "production"}]}`, "work[0].writes"},
		{"steps below one", `{"server": "https://a.example", "client": "agent", "listen": ":1", "work": [` + work + `, "most_steps": -1}]}`, "most_steps"},
		{"a state named twice", `{"server": "https://a.example", "client": "agent", "listen": ":1", "work": [` + work + `}, ` + work + `}]}`, "named twice"},
		{"no client", `{"server": "https://a.example", "listen": ":1", "work": [` + work + `}]}`, "client:"},
		{"nowhere to listen", `{"server": "https://a.example", "client": "agent", "work": [` + work + `}]}`, "listen:"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ReadSettings([]byte(c.text)); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("it says %v, not something of %q", err, c.says)
			}
		})
	}
	// Work for nobody needs neither a client nor an address.
	if _, err := ReadSettings([]byte(`{"server": "http://127.0.0.1:8080", "work": [` + work + `, "for": "nobody", "commands": ["get", "count"]}]}`)); err != nil {
		t.Errorf("work for nobody: %v", err)
	}
}

func TestResultsAreCutToARow(t *testing.T) {
	long := strings.Repeat("ż", 5000)
	quoted, _ := json.Marshal(map[string]string{"text": long})
	results := []result{
		answered("get", string(quoted), false),
		answered("count", `{"count":1}`, false),
		answered("create", `{"error":{"code":"forbidden","message":"no","path":"/access/create"}}`, true),
	}
	whole := wordsOf(results, 60000)
	if !strings.Contains(whole, long) || strings.Contains(whole, `"cut"`) {
		t.Error("results that fit were cut")
	}
	cut := wordsOf(results, 3000)
	if n := utf8.RuneCountInString(cut); n > 3000 {
		t.Errorf("the row has %d signs, more than the 3000 it may", n)
	}
	var read []result
	if err := json.Unmarshal([]byte(cut), &read); err != nil {
		t.Fatalf("a cut row is no JSON: %v\n%s", err, cut)
	}
	if !read[0].Cut || read[0].Length <= 5000 || read[1].Cut || string(read[1].Answer) != `{"count":1}` {
		t.Errorf("the long answer is not marked as cut, or the short one is: %+v", read)
	}
	if read[2].OK || !strings.Contains(string(read[2].Error), `"path":"/access/create"`) {
		t.Errorf("the refusal lost its place: %s", read[2].Error)
	}
	// An answer that is no JSON is kept as a text.
	if got := answered("guide", "plain words", false); string(got.Answer) != `"plain words"` || !got.OK {
		t.Errorf("plain words became %s", got.Answer)
	}
}

func TestStepsAndKeys(t *testing.T) {
	turns := []row{{"person", "a"}, {whoAgent, "b"}, {whoResults, "c"}, {whoAgent, "d"}, {whoResults, "e"}, {whoAgent, "f"}}
	if n := stepsSince(turns); n != 2 {
		t.Errorf("%d steps since the person spoke, not 2", n)
	}
	if n := stepsSince(append(turns, row{"person", "again"})); n != 0 {
		t.Errorf("%d steps since the person spoke again, not 0", n)
	}
	a, b := keyOf("Errand", "E-1", 3, 0), keyOf("Errand", "E-1", 3, 1)
	if a == b || a != keyOf("Errand", "E-1", 3, 0) || a == keyOf("Errand", "E-1", 4, 0) {
		t.Error("a key is not one for each document, version and place")
	}
	if got := string(withKey(json.RawMessage(`{"class":"Errand"}`), "k1")); !strings.Contains(got, `"key":"k1"`) {
		t.Errorf("the key was not put in: %s", got)
	}
	if got := string(withKey(json.RawMessage(`{"class":"Errand","key":"its own"}`), "k1")); strings.Contains(got, "k1") {
		t.Errorf("a block's own key was replaced: %s", got)
	}
}

// The sandbox a command names is read from its object, whatever else is
// in it, and anything that is no name is none.
func TestTheSandboxACommandNames(t *testing.T) {
	for args, want := range map[string]string{
		`{"class": "Errand", "sandbox": "trial"}`:              "trial",
		`{"sandbox": "tri\u0061l"}`:                            "trial",
		`{"class": "Errand"}`:                                  "",
		`{"class": "Errand", "values": {"sandbox": "a word"}}`: "",
		`{"sandbox": ""}`:                                      "",
		`{"sandbox": null}`:                                    "",
		`{"sandbox": 7}`:                                       "",
		`{"sandbox": ["trial"]}`:                               "",
		`["sandbox"]`:                                          "",
		``:                                                     "",
	} {
		if got := sandboxOf(json.RawMessage(args)); got != want {
			t.Errorf("the sandbox of %s: %q, want %q", args, got, want)
		}
	}
}

// whoami in a sandbox, as the manual shows it, is read as a sandbox;
// whoami anywhere else is not.
func TestWhoamiSaysASandbox(t *testing.T) {
	chapter, err := os.ReadFile(filepath.Join("..", "..", "docs", "manual", "apps.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, after, found := strings.Cut(strings.ReplaceAll(string(chapter), "\r\n", "\n"), "<!-- a sandbox, whoami -->\n```")
	if !found {
		t.Fatal("the chapter on apps has no whoami of a sandbox")
	}
	_, after, _ = strings.Cut(after, "\n")
	shown, _, _ := strings.Cut(after, "\n```")
	var in, out whoIs
	if err := json.Unmarshal([]byte(shown), &in); err != nil || !in.sandbox() {
		t.Errorf("the manual's whoami of a sandbox is not read as one: %v\n%s", err, shown)
	}
	if err := json.Unmarshal([]byte(`{"user": {"id": "dan~agent"}, "for": "dan"}`), &out); err != nil || out.sandbox() || out.For != "dan" {
		t.Errorf("whoami of a server that is no sandbox: %+v %v", out, err)
	}
}

// A pass is kept as one file closed to others, replaced whole, renewed
// before it ends, and forgotten when the server says the grant ended.
func TestPassesAreKeptAndRenewed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "passes")
	kept, err := openPasses(dir)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	one := pass{Person: "dan/../x", Agent: "dan~agent", Access: "fadoat_1", Renew: "fadort_1", Expires: clock.Add(time.Hour)}
	if err := kept.save(one); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || strings.ContainsAny(entries[0].Name(), `/\`) {
		t.Fatalf("a person's id did not become one name of a file: %v", entries)
	}
	if info, _ := entries[0].Info(); info.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Errorf("the pass is open to others: %v", info.Mode())
	}
	if all, err := kept.all(); err != nil || len(all) != 1 || all[0].Renew != "fadort_1" {
		t.Fatalf("the passes kept: %+v %v", all, err)
	}

	renewed, ended := 0, false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		req.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		if ended || req.Form.Get("grant_type") != "refresh_token" || req.Form.Get("client_id") != "agent" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error": "invalid_grant", "error_description": "the grant has ended"}`))
			return
		}
		renewed++
		w.Write([]byte(`{"access_token": "fadoat_2", "token_type": "Bearer", "expires_in": 3600, "refresh_token": "fadort_2"}`))
	}))
	defer server.Close()
	gone := ""
	h := &holder{held: one, kept: kept, person: one.Person, now: func() time.Time { return clock },
		grant: granter{base: server.URL, client: "agent", redirect: "http://127.0.0.1:1/agent/callback", web: server.Client()},
		onEnd: func(person string) { gone = person }}
	ctx := context.Background()
	if got, err := h.bearer(ctx); err != nil || got != "fadoat_1" || renewed != 0 {
		t.Fatalf("a pass that holds for an hour: %q %v, renewed %d times", got, err, renewed)
	}
	clock = clock.Add(59 * time.Minute)
	if got, err := h.bearer(ctx); err != nil || got != "fadoat_2" || renewed != 1 {
		t.Fatalf("a pass about to end: %q %v, renewed %d times", got, err, renewed)
	}
	if all, _ := kept.all(); len(all) != 1 || all[0].Renew != "fadort_2" || all[0].Access != "fadoat_2" {
		t.Errorf("the new passes were not kept in place of the old: %+v", all)
	}
	clock = clock.Add(2 * time.Hour)
	ended = true
	if _, err := h.bearer(ctx); err != errNotLetIn {
		t.Fatalf("a grant that ended: %v", err)
	}
	if all, _ := kept.all(); len(all) != 0 || gone != one.Person {
		t.Errorf("the pass of a grant that ended is still kept: %+v, told of %q", all, gone)
	}
	if _, err := h.bearer(ctx); err != errNotLetIn {
		t.Errorf("a holder whose grant ended asks the server again: %v", err)
	}
}

// The runner's pages send a person only to the server it works at.
func TestOnlyTheServersAddressesAreFollowed(t *testing.T) {
	r := &runner{set: Settings{Server: "https://fado.acme.example"}}
	for address, want := range map[string]bool{
		"https://fado.acme.example/studio.html?x=1": true,
		"https://fado.acme.example":                 true,
		"":                                          false,
		"/studio.html":                              false,
		"https://fado.acme.example.evil.example/": false,
		"https://user@fado.acme.example/":         false,
		"http://fado.acme.example/":               false,
		"javascript:alert(1)":                     false,
	} {
		if got := r.ours(address); got != want {
			t.Errorf("ours(%q) is %v", address, got)
		}
	}
}
