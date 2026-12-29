package command

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/store"
)

// oneFolder keeps the sandboxes of a test in one folder and serves none.
type oneFolder struct{ dir string }

func (k oneFolder) Most() int                  { return 2 }
func (k oneFolder) Of() string                 { return "acme" }
func (k oneFolder) Address(name string) string { return "https://" + name + "-acme.fado.example" }
func (k oneFolder) file(name string) string    { return filepath.Join(k.dir, name+".fado") }
func (k oneFolder) Make(_ context.Context, name string, fill func(string) error) error {
	return fill(k.file(name))
}
func (k oneFolder) Look(name string) store.SandboxLook {
	_, err := os.Stat(k.file(name))
	return store.SandboxLook{Asleep: true, Size: 1, Missing: err != nil}
}
func (k oneFolder) Enter(_ context.Context, name, person string) (*store.SandboxEntry, error) {
	return &store.SandboxEntry{URL: k.Address(name) + "/auth/enter?ticket=" + person, Ends: 60}, nil
}
func (k oneFolder) Documents(context.Context, string) ([]store.RemovedClass, error) {
	return []store.RemovedClass{{Name: "Expense", Documents: 3}}, nil
}
func (k oneFolder) Remove(_ context.Context, name string) error       { return os.Remove(k.file(name)) }
func (k oneFolder) People(func() int64, func() []store.SandboxMember) {}

// The sandboxes of a server (ADR-0137), command by command: Dan, a
// designer, makes one and opens it, and Olga, the administrator, takes
// it away.
func TestTheCommandsOfSandboxes(t *testing.T) {
	o := store.Options{Users: true, Now: func() time.Time { return clock }, Sandboxes: oneFolder{t.TempDir()}}
	o.Outbox.Manual = true
	s, err := store.Open(filepath.Join(t.TempDir(), "acme.fado"), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	olga := store.Principal{ID: "olga", Kind: store.ActorPerson, System: []string{store.GroupAdministrators}}
	dan := store.Principal{ID: "dan", Kind: store.ActorPerson, System: []string{store.GroupDesigners}}
	ann := store.Principal{ID: "ann", Kind: store.ActorPerson}

	if got := string(mustJSON(run(t, s, dan, "list_sandboxes", `{}`))); got != `{"most":2,"sandboxes":[]}` {
		t.Errorf("list_sandboxes before any answers %s", got)
	}
	want := `{"asleep":true,"empty_tables":[],"made_at":` + itoa(clock.Unix()) + `,"made_by":"dan","name":"second-approval","size":1,"url":"https://second-approval-acme.fado.example"}`
	if got := string(mustJSON(run(t, s, dan, "make_sandbox", `{"name": "second-approval"}`))); got != `{"sandbox":`+want+`}` {
		t.Errorf("make_sandbox answers\n%s\nwant\n%s", got, want)
	}
	if got := string(mustJSON(run(t, s, dan, "list_sandboxes", `{}`))); got != `{"most":2,"sandboxes":[`+want+`]}` {
		t.Errorf("list_sandboxes answers\n%s\nwant\n%s", got, want)
	}
	if got := string(mustJSON(run(t, s, dan, "open_sandbox", `{"name": "second-approval"}`))); got != `{"ends":60,"url":"https://second-approval-acme.fado.example/auth/enter?ticket=dan"}` {
		t.Errorf("open_sandbox answers %s", got)
	}
	for _, c := range []struct {
		by           store.Principal
		name, object string
		code, path   string
	}{
		{ann, "make_sandbox", `{"name": "x"}`, store.CodeForbidden, "/system/designers"},
		{ann, "list_sandboxes", `{}`, store.CodeForbidden, "/system/designers"},
		{ann, "open_sandbox", `{"name": "second-approval"}`, store.CodeForbidden, "/system/designers"},
		{dan, "remove_sandbox", `{"name": "second-approval"}`, store.CodeForbidden, "/system/administrators"},
		{dan, "make_sandbox", `{"name": "Second approval"}`, store.CodeBadValue, "/name"},
		{dan, "make_sandbox", `{"name": "second-approval"}`, store.CodeDuplicate, "/name"},
		{dan, "make_sandbox", `{"name": "x", "at": "2026-01-01"}`, store.CodeNotAllowed, ""},
		{olga, "remove_sandbox", `{"name": "third"}`, store.CodeUnknownSandbox, "/name"},
		{olga, "open_sandbox", `{"name": "third"}`, store.CodeUnknownSandbox, "/name"},
		{olga, "preview_remove", `{"sandbox": "third"}`, store.CodeUnknownSandbox, "/name"},
		{olga, "preview_remove", `{"sandbox": "second-approval", "class": "Expense"}`, store.CodeBadValue, ""},
	} {
		if e := refused(t, s, c.by, c.name, c.object); e.Code != c.code || e.Path != c.path {
			t.Errorf("%s %s by %s: refused with %s at %q, want %s at %q: %s", c.name, c.object, c.by.ID, e.Code, e.Path, c.code, c.path, e.Message)
		}
	}
	for _, name := range []string{"preview_remove", "remove_sandbox"} {
		member := map[string]string{"preview_remove": "sandbox", "remove_sandbox": "name"}[name]
		if got := fmt.Sprint(run(t, s, olga, name, `{"`+member+`": "second-approval"}`)); got != "map[removal:map[classes:[map[documents:3 name:Expense]]]]" {
			t.Errorf("%s answers %s", name, got)
		}
	}
	// What was refused is in the log of refusals (ADR-0136).
	if got := string(mustJSON(run(t, s, olga, "refusals", `{"limit": 50}`))); !strings.Contains(got, `"command":"make_sandbox"`) || !strings.Contains(got, `"command":"remove_sandbox"`) {
		t.Errorf("the refusals: %s", got)
	}
}
