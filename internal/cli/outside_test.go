package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/internal/command"
	"github.com/FadoDB/fadodb/internal/testdef"
)

// theOutsideStory makes a database with the story of testdef in it, a
// company's people and an agent that answers its customers, and answers
// its path and the agent's key.
func theOutsideStory(t *testing.T) (path, key string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "acme.fado")
	db, err := fado.Open(path, fado.Options{Users: true, Outbox: leavesTheQueue})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	people := map[string]fado.Principal{
		"machine":              {System: []string{fado.GroupAdministrators}},
		testdef.OutsideAdmin:   {ID: testdef.OutsideAdmin, Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}},
		testdef.OutsideHandler: {ID: testdef.OutsideHandler, Kind: fado.ActorPerson, Groups: []string{testdef.OutsideGroup}},
		testdef.OutsideAgent:   {ID: testdef.OutsideAgent, Kind: fado.ActorAgent, Groups: []string{testdef.OutsideDesk}, Outside: true},
	}
	for _, step := range testdef.OutsideStory(time.Now().UTC().Add(time.Hour).Format("2006-01-02 15:04:05")) {
		if _, err := db.Exec(ctx, people[step.By], step.Command, []byte(step.Object)); err != nil {
			t.Fatalf("%s %s: %v", step.Command, step.Object, err)
		}
	}
	made, err := db.CreateKey(ctx, testdef.OutsideAgent, "test", "", fado.As(people["machine"]))
	if err != nil {
		t.Fatal(err)
	}
	return path, made.Secret
}

// An outside user at a server (ADR-0151): what the test of the commands
// holds of Exec holds at every door. Every command sent over HTTP with
// the agent's key is answered or refused as the table says; the stream
// names nobody; the bundle's address is closed with its command; the
// door for agents at the server, and the one an agent's program starts,
// list the tools such a user may use and no other, and a closed command
// called all the same is refused by the database in the words of the
// list.
func TestAnOutsideUserAtAServer(t *testing.T) {
	path, key := theOutsideStory(t)
	addr, _, _ := serving(t, path, "--listen", "127.0.0.1:0")
	base := "http://" + addr
	web := &http.Client{Timeout: 10 * time.Second}
	held := func(text string) []string {
		var found []string
		for _, planted := range testdef.OutsidePlanted {
			if strings.Contains(text, planted) {
				found = append(found, planted)
			}
		}
		return found
	}
	closed := func(what string, status int, body string) {
		t.Helper()
		var out struct {
			Error *fado.Error `json:"error"`
		}
		if status != http.StatusForbidden || json.Unmarshal([]byte(body), &out) != nil || out.Error == nil ||
			out.Error.Code != "forbidden" || out.Error.Message != command.OutsideClosed || out.Error.Hint != "" || out.Error.Path != "" {
			t.Errorf("%s is closed to an outside user, and answered %d %s", what, status, body)
		}
	}

	// Every command, over HTTP.
	asked := map[string]bool{}
	for _, sample := range testdef.OutsideSamples {
		c, _ := command.Lookup(sample.Command)
		asked[c.Name] = true
		if c.Stream {
			continue
		}
		status, body := ask(t, web, "POST", base+"/v1/"+c.Name, key, sample.Object)
		if found := held(body); len(found) > 0 {
			t.Errorf("%s %s holds %s", c.Name, sample.Object, strings.Join(found, ", "))
		}
		if !c.Outside {
			closed(c.Name, status, body)
		} else if status != http.StatusOK {
			t.Errorf("%s %s is open to an outside user, and answered %d %s", c.Name, sample.Object, status, body)
		}
	}
	for _, c := range command.Commands() {
		if asked[c.Name] {
			continue
		}
		if c.Outside {
			t.Errorf("%s is open to an outside user and testdef.OutsideSamples has no object to ask it with", c.Name)
			continue
		}
		status, body := ask(t, web, "POST", base+"/v1/"+c.Name, key, `{}`)
		closed(c.Name, status, body)
	}

	// The addresses that are no command.
	status, body := ask(t, web, "GET", base+"/v1/bundle?class=Complaint", key, "")
	closed("the bundle's address", status, body)
	// The counts, the package of an app and a blob by its hash were
	// never for a user without a system group: each refuses as before.
	for _, address := range []string{"/v1/metrics", "/v1/export_app?app=Service", "/v1/blob?hash=" + strings.Repeat("0", 64)} {
		if status, body := ask(t, web, "GET", base+address, key, ""); status == http.StatusOK || !strings.Contains(body, `"error"`) || len(held(body)) > 0 {
			t.Errorf("GET %s answered an outside user %d %s", address, status, body)
		}
	}

	// The stream, as the agent hears it as itself.
	for _, sample := range testdef.OutsideSamples {
		if sample.Command != "subscribe" {
			continue
		}
		req, err := http.NewRequest("POST", base+"/v1/subscribe", strings.NewReader(sample.Object))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		resp, err := http.DefaultClient.Do(req.WithContext(ctx))
		if err != nil {
			cancel()
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("the stream answered an outside user %d", resp.StatusCode)
		}
		// The notice was made and changed: two events. The comment on it
		// is none the agent hears of, so once both are told the stream is
		// given a moment more, and says nothing.
		events, lines := 0, bufio.NewScanner(resp.Body)
		for lines.Scan() {
			line := lines.Text()
			if found := held(line); len(found) > 0 {
				t.Errorf("the stream holds %s: %s", strings.Join(found, ", "), line)
			}
			if strings.HasPrefix(line, "data:") {
				events++
				if strings.Contains(line, `"kind":"commented"`) {
					t.Errorf("the stream tells an outside user of a comment: %s", line)
				}
				if events == 2 {
					time.AfterFunc(500*time.Millisecond, cancel)
				}
			}
		}
		cancel()
		resp.Body.Close()
		if events != 2 {
			t.Errorf("the agent's stream told it of %d events of the notice, want 2", events)
		}
	}

	// The tools an outside user may use: every command the table opens
	// to it but the stream, and nothing else.
	var want []string
	for _, c := range command.Commands() {
		if c.Outside && !c.Stream {
			want = append(want, c.Name)
		}
	}
	sort.Strings(want)
	listed := func(reply string) []string {
		t.Helper()
		var out struct {
			Result struct {
				Tools []struct{ Name string }
			}
		}
		if err := json.Unmarshal([]byte(reply), &out); err != nil {
			t.Fatalf("the list of tools: %v\n%s", err, reply)
		}
		names := make([]string, len(out.Result.Tools))
		for i, tool := range out.Result.Tools {
			names[i] = tool.Name
		}
		sort.Strings(names)
		return names
	}
	toDoor := func(body string) string {
		t.Helper()
		req, err := http.NewRequest("POST", base+"/mcp", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		resp, err := web.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text, _ := io.ReadAll(resp.Body)
		if found := held(string(text)); len(found) > 0 {
			t.Errorf("the door for agents holds %s: %s", strings.Join(found, ", "), text)
		}
		return string(text)
	}
	const list = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	if got := listed(toDoor(list)); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("the door at the server lists an outside user\n  %v\nwant\n  %v", got, want)
	}
	// A closed command called all the same goes to the database, which
	// refuses it in the words of the list; a tool of the door's own that
	// is not for such a caller is no tool.
	if reply := toDoor(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_users","arguments":{}}}`); !strings.Contains(reply, command.OutsideClosed) || !strings.Contains(reply, `"isError":true`) {
		t.Errorf("list_users called at the door by an outside user: %s", reply)
	}
	for _, tool := range []string{"guide", "show_document", "show_flow"} {
		if reply := toDoor(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"` + tool + `","arguments":{}}}`); !strings.Contains(reply, "Unknown tool: "+tool) {
			t.Errorf("%s called at the door by an outside user: %s", tool, reply)
		}
	}
	if reply := toDoor(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get","arguments":{"class":"Notice","id":"N-1"}}}`); !strings.Contains(reply, "The carrier is on strike") {
		t.Errorf("get called at the door by an outside user: %s", reply)
	}

	// The door an agent's program starts asks whose key it has, and
	// lists the same.
	t.Setenv("FADODB_URL", base)
	t.Setenv("FADODB_KEY", key)
	code, wrote, said := door(nil, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"_meta":`+modernMeta+`}}`)
	if code != exitDone || said != "" || len(wrote) != 1 {
		t.Fatalf("the door ended with %d, wrote %d lines and said %q", code, len(wrote), said)
	}
	if got := listed(wrote[0]); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("the door an agent's program starts lists an outside user\n  %v\nwant\n  %v", got, want)
	}
}
