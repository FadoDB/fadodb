package command

import (
	"context"
	"fmt"
	"io"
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
func (k oneFolder) at(name string) string      { return filepath.Join(k.dir, name+".fado") }
func (k oneFolder) Make(_ context.Context, name string, fill func(string) error) error {
	return fill(k.at(name))
}
func (k oneFolder) Look(name string) store.SandboxLook {
	_, err := os.Stat(k.at(name))
	return store.SandboxLook{Asleep: true, Size: 1, Missing: err != nil}
}
func (k oneFolder) Enter(_ context.Context, name, person string) (*store.SandboxEntry, error) {
	return &store.SandboxEntry{URL: k.Address(name) + "/auth/enter?ticket=" + person, Ends: 60}, nil
}
func (k oneFolder) Documents(context.Context, string) ([]store.RemovedClass, error) {
	return []store.RemovedClass{{Name: "Expense", Documents: 3}}, nil
}
func (k oneFolder) Send(context.Context, string, store.SandboxCaller, string, []byte) ([]byte, error) {
	return nil, &store.Error{Code: store.CodeStorage, Message: "no sandbox of this test is served"}
}
func (k oneFolder) Held(ctx context.Context, name string) (h *store.SandboxHeld, err error) {
	return h, k.opened(name, func(side *store.SandboxSide) error { h, err = side.Held(ctx); return err })
}
func (k oneFolder) File(context.Context, string, string) (io.ReadCloser, error) {
	return nil, &store.Error{Code: store.CodeStorage, Message: "no sandbox of this test has a file"}
}
func (k oneFolder) Took(ctx context.Context, name string, origins []store.SandboxOrigin) error {
	return k.opened(name, func(side *store.SandboxSide) error { return side.Took(ctx, origins) })
}
func (k oneFolder) opened(name string, do func(*store.SandboxSide) error) error {
	o := store.Options{Users: true, Now: func() time.Time { return clock }}
	o.Outbox.Manual = true
	s, err := store.Open(k.at(name), o)
	if err != nil {
		return err
	}
	defer s.Close()
	side, _ := s.SandboxSide()
	return do(side)
}
func (k oneFolder) Serves(store.ItsServer)                            {}
func (k oneFolder) Remove(_ context.Context, name string) error       { return os.Remove(k.at(name)) }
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
		{olga, "preview_remove", `{"app": "Expenses", "class": "Expense"}`, store.CodeBadValue, ""},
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

// What was changed in a sandbox comes to the server by the two commands of
// an import, with the sandbox named in place of a package (ADR-0137, item
// 16), and what is newer on the server comes into the sandbox by the same
// two there.
func TestTheCommandsOfAnImportFromASandbox(t *testing.T) {
	k := oneFolder{t.TempDir()}
	options := func(o store.Options) store.Options {
		o.Users, o.Now, o.Outbox.Manual = true, func() time.Time { return clock }, true
		return o
	}
	s, err := store.Open(filepath.Join(t.TempDir(), "acme.fado"), options(store.Options{Sandboxes: k}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	dan := store.Principal{ID: "dan", Kind: store.ActorPerson, System: []string{store.GroupDesigners}}
	limits := `{"definition": {"name": "Limits", "sandbox_rows": true, "columns": {"team": "text", "most": "int"%s}, "key": ["team"], "access": {"read": "TRUE", "write": "%s"}}}`
	run(t, s, dan, "define_table", fmt.Sprintf(limits, "", "TRUE"))
	run(t, s, dan, "import_rows", `{"table": "Limits", "rows": [{"team": "it", "most": 2000}]}`)
	run(t, s, dan, "make_sandbox", `{"name": "second-approval"}`)
	box, err := store.Open(k.at("second-approval"), options(store.Options{Server: itsServer{s}}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { box.Close() })
	run(t, box, dan, "import_rows", `{"table": "Limits", "rows": [{"team": "it", "most": 3000}, {"team": "sales", "most": 5000}]}`)
	run(t, box, dan, "define_class", `{"definition": {"name": "Note", "variables": {"text": {"type": "text"}}}}`)

	got := string(mustJSON(run(t, s, dan, "preview_import", `{"from_sandbox": "second-approval"}`)))
	for _, part := range []string{`"from":"second-approval"`, `"refused":false`, `"groups":[]`, `"kind":"rows","name":"Limits"`, `"rows":{"changed":1,"here":1,"new":1,"there":2}`, `"status":"changed"`, `"brings":{"at":` + itoa(clock.Unix()) + `,"by":"dan","version":1},"kind":"class","name":"Note"`, `"taken":true`, `"take":"class:Note#`} {
		if !strings.Contains(got, part) {
			t.Errorf("preview_import answers no %s:\n%s", part, got)
		}
	}
	for _, not := range []string{`"app"`, `"def"`} {
		if strings.Contains(got, not) {
			t.Errorf("preview_import answers %s:\n%s", not, got)
		}
	}
	// The class alone, by the name the list gives it, and typed by hand.
	run(t, s, dan, "import_app", `{"from_sandbox": "second-approval", "take": ["class:Note"]}`)
	if _, ok := s.Class("Note"); !ok {
		t.Error("the class did not come")
	}
	if rows := fmt.Sprint(run(t, s, dan, "table_rows", `{"table": "Limits"}`)); strings.Contains(rows, "3000") {
		t.Errorf("rows nobody took came: %s", rows)
	}
	// What is newer here comes into the sandbox.
	run(t, s, dan, "define_table", fmt.Sprintf(limits, `, "since": "date"`, "TRUE"))
	run(t, box, dan, "import_app", `{"from_server": true, "take": ["table:Limits"]}`)
	if got := fmt.Sprint(run(t, box, dan, "definitions", `{"what": "table", "name": "Limits"}`)); !strings.Contains(got, "server:acme") {
		t.Errorf("the versions of the table in the sandbox: %s", got)
	}
	// A rule only a content administrator passes, with the reason the
	// command takes.
	run(t, s, dan, "define_table", fmt.Sprintf(limits, `, "since": "date"`, "FALSE"))
	both := store.Principal{ID: "olga", Kind: store.ActorPerson, System: []string{store.GroupDesigners, store.GroupContentAdministrators}}
	rows := `{"from_sandbox": "second-approval", "take": ["rows:Limits"]`
	refused(t, s, both, "import_app", rows+`}`)
	run(t, s, both, "import_app", rows+`, "reason": "the limits of January"}`)

	for _, c := range []struct {
		on         *store.Store
		object     string
		code, path string
	}{
		{s, `{}`, store.CodeBadValue, ""},
		{s, `{"from_server": false}`, store.CodeBadValue, ""},
		{s, `{"package": {"hash": "00"}, "from_sandbox": "second-approval"}`, store.CodeBadValue, "/from_sandbox"},
		{s, `{"from_sandbox": "second-approval", "from_server": true}`, store.CodeBadValue, "/from_server"},
		{s, `{"from_sandbox": "second-approval", "data": true}`, store.CodeBadValue, "/data"},
		{s, `{"package": {"hash": "00"}, "take": []}`, store.CodeBadValue, "/take"},
		{s, `{"from_sandbox": "second-approval", "take": [1]}`, CodeBadJSON, "/take/0"},
		{s, `{"from_sandbox": "second-approval", "take": ["class:Memo"]}`, store.CodeBadValue, "/take/0"},
		{s, `{"from_sandbox": "second-approval", "take": ["rows:Limits#000000000000"]}`, store.CodeStaleVersion, "/take/0"},
		{s, `{"from_sandbox": "third"}`, store.CodeUnknownSandbox, "/from_sandbox"},
		{s, `{"from_server": true}`, store.CodeNotSupported, "/from_server"},
		{box, `{"from_sandbox": "second-approval"}`, store.CodeNotSupported, "/from_sandbox"},
	} {
		for _, name := range []string{"preview_import", "import_app"} {
			if e := refused(t, c.on, dan, name, c.object); e.Code != c.code || e.Path != c.path {
				t.Errorf("%s %s: refused with %s at %q, want %s at %q: %s", name, c.object, e.Code, e.Path, c.code, c.path, e.Message)
			}
		}
	}
	// The log of refusals says which sandbox it was.
	if got := string(mustJSON(run(t, s, store.Principal{ID: "olga", Kind: store.ActorPerson, System: []string{store.GroupAdministrators}}, "refusals", `{"command": "import_app"}`))); !strings.Contains(got, `"name":"third"`) {
		t.Errorf("the refusals: %s", got)
	}
}

// itsServer is a server as a sandbox of a test asks it.
type itsServer struct{ s *store.Store }

func (i itsServer) Held(ctx context.Context) (*store.SandboxHeld, error) { return i.s.Held(ctx) }
func (i itsServer) File(ctx context.Context, hash string) (io.ReadCloser, error) {
	return i.s.HeldFile(ctx, hash)
}

// sent is what a sandbox of the test was sent last, and what it answers.
type sent struct {
	oneFolder
	name, command, object string
	by                    store.SandboxCaller
	answer                string
	err                   error
}

func (k *sent) Send(_ context.Context, name string, by store.SandboxCaller, command string, object []byte) ([]byte, error) {
	k.name, k.by, k.command, k.object = name, by, command, string(object)
	if k.answer == "" {
		return nil, k.err
	}
	return []byte(k.answer), k.err
}

// A command that names a sandbox is handed on to it, whatever command it
// is, without the member that says so (ADR-0137, item 13). What the
// sandbox answers is the answer, and what it refuses is in its log and
// not in the server's.
func TestACommandMeantForASandbox(t *testing.T) {
	k := &sent{oneFolder: oneFolder{t.TempDir()}}
	o := store.Options{Users: true, Now: func() time.Time { return clock }, Sandboxes: k}
	o.Outbox.Manual = true
	s, err := store.Open(filepath.Join(t.TempDir(), "acme.fado"), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	olga := store.Principal{ID: "olga", Kind: store.ActorPerson, System: []string{store.GroupAdministrators}}
	dan := store.Principal{ID: "dan", Kind: store.ActorPerson, System: []string{store.GroupDesigners}}
	ann := store.Principal{ID: "ann", Kind: store.ActorPerson}
	run(t, s, dan, "make_sandbox", `{"name": "second-approval"}`)

	k.answer = `{"document":{"id":"E-1"}}`
	for _, c := range []struct{ name, object, handed string }{
		{"create", `{"class": "Expense", "values": {"what": "Train", "sandbox": "x"}, "sandbox": "second-approval"}`, `{"class":"Expense","values":{"what": "Train", "sandbox": "x"}}`},
		{"create", `{"sandbox": "second-approval", "key": "k-1", "id": null, "class": "Exp\u0065nse"}`, `{"class":"Exp\u0065nse","key":"k-1"}`},
		{"whoami", `{"sandbox": "second-approval"}`, `{}`},
		{"create_user", `{"id": "test-ann", "kind": "person", "sandbox": "second-approval"}`, `{"id":"test-ann","kind":"person"}`},
		{"preview_remove", `{"class": "Expense", "sandbox": "second-approval"}`, `{"class":"Expense"}`},
		{"transition", `{"class": "Expense", "id": "E-1", "transition": "approve", "for": "ann", "sandbox": "second-approval"}`, `{"class":"Expense","id":"E-1","transition":"approve","for":"ann"}`},
	} {
		answer, note, err := ExecNoted(context.Background(), s, dan, c.name, []byte(c.object))
		if err != nil || string(answer) != k.answer || note != (Note{Sandbox: "second-approval"}) {
			t.Errorf("%s %s: %s, %+v, %v", c.name, c.object, answer, note, err)
		}
		if k.name != "second-approval" || k.command != c.name || k.object != c.handed || k.by != (store.SandboxCaller{ID: "dan"}) {
			t.Errorf("%s %s\nis handed on as %s %s to %s by %+v\nwant %s", c.name, c.object, k.command, k.object, k.name, k.by, c.handed)
		}
	}

	// What is played as a person made there says so to the sandbox too,
	// and the caller is who they are.
	answer, note, err := ExecNoted(context.Background(), s, dan, "transition", []byte(`{"class": "Expense", "id": "E-1", "as": "test-ann", "transition": "approve", "sandbox": "second-approval"}`))
	if err != nil || string(answer) != k.answer || note != (Note{Sandbox: "second-approval", As: "test-ann"}) || k.by != (store.SandboxCaller{ID: "dan"}) || k.object != `{"class":"Expense","id":"E-1","transition":"approve","as":"test-ann"}` {
		t.Errorf("a step played as Test Ann: %s, %+v, %v, handed on by %+v as %s", answer, note, err, k.by, k.object)
	}
	if run(t, s, dan, "whoami", `{"sandbox": "second-approval", "as": null}`); k.object != `{}` {
		t.Errorf("an as of null is handed on as %s", k.object)
	}
	if run(t, s, dan, "whoami", `{"sandbox": "second-approval", "as": "test-ann"}`); k.object != `{"as":"test-ann"}` {
		t.Errorf("an as alone is handed on as %s", k.object)
	}

	// A refusal of the sandbox is answered as it is.
	k.err = &store.Error{Code: store.CodeForbidden, Message: "dan may not", Path: "/access/create"}
	k.answer = `{"error":{"code":"forbidden","message":"dan may not","path":"/access/create"}}`
	if e := refused(t, s, dan, "create", `{"class": "Expense", "sandbox": "second-approval"}`); e.Message != "dan may not" {
		t.Errorf("the refusal of the sandbox: %+v", e)
	}
	kept := func() string {
		t.Helper()
		return string(mustJSON(run(t, s, olga, "refusals", `{"limit": 50}`)))
	}
	if got := kept(); strings.Contains(got, `"command":"create"`) {
		t.Errorf("the server keeps what its sandbox refused: %s", got)
	}

	// What the server does not hand on, the sandbox never sees.
	k.command = ""
	for _, c := range []struct {
		by                       store.Principal
		name, object, code, path string
	}{
		{ann, "create", `{"class": "Expense", "sandbox": "second-approval"}`, store.CodeForbidden, "/system/designers"},
		{dan, "create", `{"class": "Expense", "sandbox": "third"}`, store.CodeUnknownSandbox, "/sandbox"},
		{dan, "create", `{"class": "Expense", "sandbox": ""}`, store.CodeUnknownSandbox, "/sandbox"},
		{dan, "create", `{"class": "Expense", "sandbox": 7}`, CodeBadJSON, "/sandbox"},
		{dan, "create", `{"class": "Expense", "sandbox": "second-approval", "sandbox": "second-approval"}`, CodeBadJSON, "/sandbox"},
		{dan, "create", `{"class": "Expense", "sandbox": "second-approval", "vlaues": {}}`, CodeBadJSON, "/vlaues"},
		{dan, "create", `{"values": {}, "sandbox": "second-approval"}`, CodeBadJSON, "/class"},
		{dan, "create", `{"class": "Expense", "Sandbox": "second-approval"}`, CodeBadJSON, "/Sandbox"},
		{dan, "subscribe", `{"sandbox": "second-approval"}`, CodeBadJSON, "/sandbox"},
		{dan, "create", `{"class": "Expense", "as": "test-ann"}`, CodeBadJSON, "/as"},
		{dan, "create", `{"class": "Expense", "as": "test-ann", "sandbox": null}`, CodeBadJSON, "/as"},
		{dan, "create", `{"class": "Expense", "sandbox": "second-approval", "as": ""}`, CodeBadJSON, "/as"},
		{dan, "create", `{"class": "Expense", "sandbox": "second-approval", "as": ["test-ann"]}`, CodeBadJSON, "/as"},
		{dan, "create", `{"class": "Expense", "sandbox": "second-approval", "as": "test-ann", "as": "test-bob"}`, CodeBadJSON, "/as"},
		{dan, "preview_remove", `{"sandbox": "second-approval", "as": "test-ann"}`, CodeBadJSON, "/as"},
		{dan, "subscribe", `{"as": "test-ann"}`, CodeBadJSON, "/as"},
		{ann, "whoami", `{"sandbox": "second-approval", "as": "test-ann"}`, store.CodeForbidden, "/system/designers"},
	} {
		if e := refused(t, s, c.by, c.name, c.object); e.Code != c.code || e.Path != c.path {
			t.Errorf("%s %s by %s: refused with %s at %q, want %s at %q: %s", c.name, c.object, c.by.ID, e.Code, e.Path, c.code, c.path, e.Message)
		}
	}
	if k.command != "" {
		t.Errorf("the sandbox was handed %s %s", k.command, k.object)
	}
	// Of each the server keeps which sandbox it named, and nothing of what
	// it would have done there.
	if got := kept(); strings.Count(got, `"command":"create"`) != 3 || !strings.Contains(got, `"name":"third"`) || strings.Contains(got, "Expense") {
		t.Errorf("the refusals of the server: %s", got)
	}

	// Alone, the member of preview_remove is the sandbox to be removed; and
	// one that is null is none.
	if got := fmt.Sprint(run(t, s, dan, "preview_remove", `{"sandbox": "second-approval"}`)); !strings.Contains(got, "documents:3") {
		t.Errorf("preview_remove of the sandbox answers %s", got)
	}
	if got := fmt.Sprint(run(t, s, dan, "list_apps", `{"sandbox": null}`)); k.command != "" || !strings.Contains(got, "apps") {
		t.Errorf("a command with a sandbox of null: %s", got)
	}

	// No answer came: the server says so, and keeps no refusal.
	k.answer, k.err = "", context.DeadlineExceeded
	if answer, note, err := ExecNoted(context.Background(), s, dan, "create", []byte(`{"class": "Expense", "sandbox": "second-approval"}`)); err != context.DeadlineExceeded || !strings.Contains(string(answer), `"code":"internal"`) || note != (Note{}) {
		t.Errorf("no answer from the sandbox: %s, %+v, %v", answer, note, err)
	}
}

// Every command but a stream says in its schema that it takes the name of
// a sandbox, where the server makes them, and keeps its own members.
func TestTheSchemaWithASandbox(t *testing.T) {
	for _, c := range Commands() {
		plain, with := c.Schema()["properties"].(map[string]any), c.SandboxSchema()["properties"].(map[string]any)
		member, takes := with[InSandbox].(map[string]any)
		if takes == c.Stream {
			t.Errorf("%s takes a sandbox: %v, and is a stream: %v", c.Name, takes, c.Stream)
		}
		if _, own := plain[PlayedAs]; own {
			t.Errorf("%s has a member %s of its own", c.Name, PlayedAs)
		}
		if as, _ := with[PlayedAs].(map[string]any); (as != nil) != takes || takes && (as["type"] != "string" || as["description"] != playedAsDoes) {
			t.Errorf("%s says of whom it is played as %v", c.Name, as)
		}
		if _, own := plain[InSandbox]; own != (c.Name == "preview_remove") {
			t.Errorf("%s has a member %s of its own: ExecNoted takes it for the one to carry the command out in", c.Name, InSandbox)
		}
		if takes && (member["type"] != "string" || !strings.Contains(member["description"].(string), inSandboxDoes)) {
			t.Errorf("%s says of its sandbox %v", c.Name, member)
		}
		for name := range plain {
			if with[name] == nil {
				t.Errorf("%s lost its member %s", c.Name, name)
			}
		}
	}
}
