package store

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The case of ADR-0137: Acme's server makes its own sandboxes. Its
// designers are Dan and Olga, who administers it too; Ann files expenses
// and designs nothing. The screens of an app are documents of the class
// Screen, which says so with design_of; the rates come along, the
// vendors do not.
const (
	acmeScreen = `{"name": "Screen", "title": "heading", "design_of": "app",
 "variables": {"app": {"type": "text"}, "heading": {"type": "text"}, "picture": {"type": "object", "schema": "File"}},
 "states": {"initial": "draft", "list": ["draft", "published"]},
 "transitions": [{"name": "publish", "from": "draft", "to": "published"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`
	acmeNote = `{"name": "Note", "variables": {"text": {"type": "text"}}, "states": {"initial": "kept", "list": ["kept"]},
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`
	acmeRates   = `{"name": "Rates", "app": "Expenses", "sandbox_rows": true, "columns": {"currency": "text", "rate": "decimal(4)"}, "key": ["currency"], "access": {"read": "TRUE", "write": "TRUE"}}`
	acmeVendors = `{"name": "Vendors", "columns": {"tax_id": "text", "name": "text"}, "key": ["tax_id"], "access": {"read": "TRUE", "write": "TRUE"}}`
	acmeEmpty   = `{"name": "Projects", "columns": {"code": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}`
	acmePay     = `{"name": "bank.pay", "connection": {"name": "bank", "secrets": ["token"]}, "params": {"amount": "text"},
 "request": {"method": "POST", "url": "\"https://bank.example/pay\"", "headers": {"Authorization": "\"Bearer \" & SECRET(\"token\")"}, "body": "\"amount=\" & amount"}}`
	acmeExpense = `{"name": "Expense", "app": "Expenses", "title": "what",
 "variables": {"what": {"type": "text"}, "total": {"type": "money", "scale": 2}, "where": {"type": "object", "schema": "Depot"}, "note": {"type": "ref", "class": "Note"}},
 "states": {"initial": "filed", "list": ["filed", "paid"], "final": ["paid"]},
 "transitions": [{"name": "pay", "from": "filed", "to": "paid"}],
 "rules": [{"on": "transition", "name": "pay", "do": [{"action": "bank.pay", "args": {"amount": "TEXT(total)"}}]}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"pay": "INGROUP(\"finance\")"}}}`
)

var (
	sbDan  = Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupDesigners}}
	sbOlga = Principal{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners}}
	sbAnn  = Principal{ID: "ann", Kind: ActorPerson, Groups: []string{"finance"}}
)

// hereKeeper keeps the sandboxes of a test in this process: a folder
// each, opened when it is asked something.
type hereKeeper struct {
	t       *testing.T
	folder  string
	made    map[string]int
	most    int
	clock   *still
	people  func() []SandboxMember
	changed func() int64
	fails   error
	// server is the server the sandboxes are of, and deaf says they do not
	// hear what it took.
	server ItsServer
	deaf   bool
	// also is what else a sandbox is opened with.
	also func(*Options)
}

func (k *hereKeeper) Most() int                  { return k.most }
func (k *hereKeeper) Of() string                 { return "acme" }
func (k *hereKeeper) Address(name string) string { return "https://" + name + "-acme.fado.example" }

// path is where the database of a sandbox is: a new place each time one
// is made, since on Postgres what was at the old one stays.
func (k *hereKeeper) path(name string) string {
	return filepath.Join(k.folder, name, strconv.Itoa(k.made[name])+".fado")
}

func (k *hereKeeper) Make(_ context.Context, name string, fill func(string) error) error {
	k.made[name]++
	if err := os.MkdirAll(filepath.Dir(k.path(name)), 0o700); err != nil {
		return err
	}
	err := fill(k.path(name))
	if err == nil {
		err = k.fails
	}
	if err != nil {
		os.RemoveAll(filepath.Dir(k.path(name)))
	}
	return err
}

func (k *hereKeeper) Look(name string) SandboxLook {
	if _, err := os.Stat(filepath.Dir(k.path(name))); err != nil {
		return SandboxLook{Asleep: true, Missing: true}
	}
	// A store of these tests may stand on Postgres, where a database is
	// no file: its size is then said to be 1.
	look := SandboxLook{Asleep: true, Size: 1}
	if fi, err := os.Stat(k.path(name)); err == nil {
		look.Size = fi.Size()
	}
	return look
}

// open opens a sandbox as the program that serves it does.
func (k *hereKeeper) open(name string) *Store {
	k.t.Helper()
	o := Options{Users: true, Now: k.clock.Now, CheckpointEvery: time.Hour, Outbox: OutboxOptions{Manual: true}, Server: itsServer{k.t, k.server}}
	if k.also != nil {
		k.also(&o)
	}
	s, err := Open(k.path(name), o)
	if err != nil {
		k.t.Fatal(err)
	}
	k.t.Cleanup(func() { s.Close() })
	return s
}

func (k *hereKeeper) side(name string) (*Store, *SandboxSide) {
	k.t.Helper()
	s := k.open(name)
	side, ok := s.SandboxSide()
	if !ok {
		k.t.Fatalf("%s says it is no sandbox", name)
	}
	if err := side.Members(context.Background(), k.people()); err != nil {
		k.t.Fatal(err)
	}
	return s, side
}

func (k *hereKeeper) Enter(_ context.Context, name, person string) (*SandboxEntry, error) {
	s, side := k.side(name)
	defer s.Close()
	text, ends, err := side.Ticket(person)
	if err != nil {
		return nil, err
	}
	return &SandboxEntry{URL: k.Address(name) + "/auth/enter?ticket=" + text, Ends: ends}, nil
}

func (k *hereKeeper) Documents(ctx context.Context, name string) ([]RemovedClass, error) {
	s, side := k.side(name)
	defer s.Close()
	return side.Documents(ctx)
}

// Send answers whom the command runs as in the sandbox, and what it was:
// the commands themselves are another package's.
func (k *hereKeeper) Send(ctx context.Context, name string, by SandboxCaller, command string, object []byte) ([]byte, error) {
	s, side := k.side(name)
	defer s.Close()
	p, err := side.Caller(ctx, by)
	if err != nil {
		return nil, err
	}
	who, _, err := s.Whoami(ctx, As(p))
	if err != nil {
		return nil, err
	}
	said := map[string]any{"command": command, "object": string(object), "id": p.ID, "name": who.Name, "kind": p.Kind, "for": p.For, "groups": p.Groups, "system": p.System}
	return json.Marshal(said)
}

func (k *hereKeeper) Held(ctx context.Context, name string) (*SandboxHeld, error) {
	s := k.open(name)
	defer s.Close()
	h, err := s.Held(ctx)
	if err != nil {
		return nil, err
	}
	return overThePipe(k.t, h), nil
}

func (k *hereKeeper) File(ctx context.Context, name, hash string) (io.ReadCloser, error) {
	s := k.open(name)
	defer s.Close()
	return readWhole(s.HeldFile(ctx, hash))
}

func (k *hereKeeper) Took(ctx context.Context, name string, origins []SandboxOrigin) error {
	if k.deaf {
		return errors.New("the sandbox does not hear")
	}
	s, side := k.side(name)
	defer s.Close()
	return side.Took(ctx, origins)
}

// overThePipe is what comes out at the other end of the pipe between the
// two programs, which is JSON.
func overThePipe[T any](t *testing.T, v *T) *T {
	t.Helper()
	text, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	out := new(T)
	if err := json.Unmarshal(text, out); err != nil {
		t.Fatal(err)
	}
	return out
}

func readWhole(r io.ReadCloser, err error) (io.ReadCloser, error) {
	if err != nil {
		return nil, err
	}
	defer r.Close()
	text, err := io.ReadAll(r)
	return io.NopCloser(strings.NewReader(string(text))), err
}

// itsServer is how a sandbox of these tests asks its server.
type itsServer struct {
	t *testing.T
	s ItsServer
}

func (i itsServer) Held(ctx context.Context) (*SandboxHeld, error) {
	h, err := i.s.Held(ctx)
	if err != nil {
		return nil, err
	}
	return overThePipe(i.t, h), nil
}

func (i itsServer) File(ctx context.Context, hash string) (io.ReadCloser, error) {
	return readWhole(i.s.File(ctx, hash))
}

func (k *hereKeeper) Remove(_ context.Context, name string) error {
	return os.RemoveAll(filepath.Dir(k.path(name)))
}

func (k *hereKeeper) People(changed func() int64, people func() []SandboxMember) {
	k.changed, k.people = changed, people
}

func (k *hereKeeper) Serves(server ItsServer) { k.server = server }

// serverOfAcme is Acme's server with something of every kind defined.
func serverOfAcme(t *testing.T, most int) (*Store, *hereKeeper) {
	t.Helper()
	ctx := context.Background()
	clock := &still{now: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)}
	k := &hereKeeper{t: t, folder: t.TempDir(), most: most, clock: clock, made: map[string]int{}}
	s, err := Open(filepath.Join(t.TempDir(), "acme.fado"), Options{Users: true, Now: clock.Now, CheckpointEvery: time.Hour, Outbox: OutboxOptions{Manual: true}, Inbound: true, MaxText: 5000, TimeZone: "Europe/Warsaw", Sandboxes: k,
		Outbound: &fakeOutbound{connections: map[string][]string{"bank": {"bank.example"}}},
		Secrets:  func(context.Context, string, string) (string, error) { return bankSecret, nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	for _, u := range []User{
		{ID: "olga", Kind: ActorPerson, Name: "Olga", System: []string{GroupAdministrators, GroupDesigners}},
		{ID: "dan", Kind: ActorPerson, Name: "Dan", System: []string{GroupDesigners}, Groups: []string{"finance"}},
		{ID: "ann", Kind: ActorPerson, Groups: []string{"finance"}},
		{ID: "bank-in", Kind: ActorService, Groups: []string{"payments"}},
	} {
		if _, err := s.CreateUser(ctx, u, machine); err != nil {
			t.Fatal(err)
		}
	}
	as, label, pays := As(sbOlga), "Finance", "Pays."
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	must("schema", second(s.DefineSchema(ctx, []byte(`{"name": "Depot", "fields": {"city": "text"}}`), as)))
	must("app", second(s.DefineApp(ctx, []byte(expensesApp), as)))
	for _, def := range []string{acmeRates, acmeVendors, acmeEmpty} {
		must("table", second(s.DefineTable(ctx, []byte(def), as)))
	}
	must("action", second(s.DefineAction(ctx, []byte(acmePay), as)))
	for _, def := range []string{acmeScreen, acmeNote, acmeExpense, bankInvoice} {
		must("class", second(s.DefineClass(ctx, []byte(def), as)))
	}
	must("a second version", second(s.DefineClass(ctx, []byte(strings.Replace(acmeNote, `"variables"`, `"label": "Notes", "variables"`, 1)), as)))
	must("inlet", second(s.DefineInlet(ctx, []byte(bankPaid), as)))
	must("words", second(s.DefineWords(ctx, []byte(`{"class": "Expense", "language": "pl", "label": "Wydatek"}`), as)))
	must("group", second(s.SetGroup(ctx, "finance", GroupEdit{Label: &label, Description: &pays}, as)))
	must("rates", second(s.ImportRows(ctx, "Rates", []Values{{"currency": "EUR", "rate": "4.31"}, {"currency": "USD", "rate": "3.9"}}, as)))
	must("vendors", second(s.ImportRows(ctx, "Vendors", []Values{{"tax_id": "1", "name": "Globex"}}, as)))
	picture, err := s.PutBlob(ctx, "face.png", "image/png", strings.NewReader("the picture"), as)
	must("picture", err)
	must("screen", second(s.Create(ctx, "Screen", Values{"app": "Expenses", "heading": "File an expense", "picture": picture}, as, WithID("screen-1"))))
	must("publish", second(s.Transition(ctx, "Screen", "screen-1", "publish", nil, as)))
	must("record", second(s.Create(ctx, "DesignRecord", Values{"app": "Expenses", "kind": "note", "heading": "Who pays"}, As(sbDan))))
	must("expense", second(s.Create(ctx, "Expense", Values{"what": "a taxi", "total": "62.00 PLN"}, As(sbAnn))))
	return s, k
}

// Dan makes a sandbox: everything defined is in it, with the screens and
// the rates, and no document, no user and no row that nothing says goes
// along.
func TestASandboxHoldsEverythingDefined(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	made, err := s.MakeSandbox(ctx, "second-approval", As(sbDan))
	if err != nil {
		t.Fatal(err)
	}
	if made.Name != "second-approval" || made.URL != "https://second-approval-acme.fado.example" || made.MadeBy != "dan" || made.Default || made.Size == 0 || !reflect.DeepEqual(made.EmptyTables, []string{"Vendors"}) {
		t.Errorf("the sandbox made: %+v", made)
	}
	box := k.open("second-approval")
	if box.SandboxOf() != "acme" || box.TimeZone() != "Europe/Warsaw" || box.limits.MaxText != 5000 {
		t.Errorf("the sandbox is of %q, in %s, with texts of %d", box.SandboxOf(), box.TimeZone(), box.limits.MaxText)
	}
	for _, list := range []struct {
		what        string
		there, here []string
	}{{"apps", s.Apps(), box.Apps()}, {"classes", s.Classes(), box.Classes()}, {"tables", s.Tables(), box.Tables()}} {
		if !reflect.DeepEqual(list.there, list.here) {
			t.Errorf("the %s of the server and of the sandbox:\n%v\n%v", list.what, list.there, list.here)
		}
	}
	for _, name := range []string{"Screen", "Note", "Expense", "Invoice"} {
		there, here := s.classes[strings.ToUpper(name)].json, box.classes[strings.ToUpper(name)].json
		if string(withoutVersion(there)) != string(withoutVersion(here)) {
			t.Errorf("the class %s:\n%s\n%s", name, there, here)
		}
	}
	as := As(Principal{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners, GroupContentAdministrators}})
	screen, err := box.Get(ctx, "Screen", "screen-1", as)
	if err != nil || screen.State != "published" || screen.Title != "File an expense" {
		t.Fatalf("the screen in the sandbox: %+v, %v", screen, err)
	}
	r, _, err := box.OpenBlob(ctx, screen.Values["picture"].(map[string]any)["hash"].(string), as, Reason("the test looks at it"))
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := io.ReadAll(r); string(text) != "the picture" {
		t.Errorf("the picture in the sandbox: %q", text)
	}
	r.Close()
	var reason string
	if err := box.db.QueryRow("SELECT reason FROM events WHERE class = 'Screen'").Scan(&reason); err != nil || !strings.HasPrefix(reason, "imported from acme; created by olga") {
		t.Errorf("where the screen came from: %q, %v", reason, err)
	}
	for table, want := range map[string]int{"Rates": 2, "Vendors": 0, "Projects": 0} {
		if rows, err := box.TableRows(ctx, table, as); err != nil || len(rows) != want {
			t.Errorf("the rows of %s in the sandbox: %v, %v; want %d", table, rows, err, want)
		}
	}
	for class, want := range map[string]int64{"Expense": 0, "DesignRecord": 1} {
		if n, err := box.Count(ctx, Filter{Class: class}, as); err != nil || n != want {
			t.Errorf("the documents of %s in the sandbox: %d, %v; want %d", class, n, err, want)
		}
	}
	if users, err := box.Users(ctx, UserFilter{}, as); err != nil || len(users) != 0 {
		t.Errorf("the users of the sandbox: %+v, %v", users, err)
	}
	if g, err := box.GetGroup(ctx, "finance", as); err != nil || g.Label != "Finance" || g.Description != "Pays." {
		t.Errorf("finance in the sandbox: %+v, %v", g, err)
	}
	if _, ok := box.Inlet("bank.paid"); !ok {
		t.Error("the inlet is not in the sandbox")
	}
	if box.findWords("class", "Expense", "pl") == nil {
		t.Error("the Polish words of Expense are not in the sandbox")
	}
	// What came, with the version it had there.
	var version, all int
	if err := box.db.QueryRow("SELECT there FROM fado_sandbox_things WHERE what = 'class' AND name = 'Note'").Scan(&version); err != nil || version != 2 {
		t.Errorf("Note came at version %d, %v; want 2", version, err)
	}
	if err := box.db.QueryRow("SELECT count(*) FROM fado_sandbox_things").Scan(&all); err != nil || all != 18 {
		t.Errorf("%d things came, %v", all, err)
	}
	logIsClean(t, box, "the sandbox")
	// The server holds what it held.
	if n, err := s.Count(ctx, Filter{Class: "Expense"}, as); err != nil || n != 1 {
		t.Errorf("the expenses of the server: %d, %v", n, err)
	}
}

// Who may make, open and remove a sandbox, and how many there may be.
func TestWhoMakesASandbox(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 2)
	refusedWith(t, "a sandbox made by Ann", second(s.MakeSandbox(ctx, "mine", As(sbAnn))), CodeForbidden)
	refusedWith(t, "the list for Ann", second(s.Sandboxes(ctx, As(sbAnn))), CodeForbidden)
	for _, name := range []string{"", "Second", "second approval", "-x", "x-", "żaba", strings.Repeat("a", 31)} {
		refusedWith(t, "a sandbox named "+name, second(s.MakeSandbox(ctx, name, As(sbDan))), CodeBadValue)
	}
	for _, name := range []string{DefaultSandbox, "second"} {
		if _, err := s.MakeSandbox(ctx, name, As(sbDan)); err != nil {
			t.Fatal(err)
		}
	}
	if e := refusedWith(t, "a third of two", second(s.MakeSandbox(ctx, "third", As(sbOlga))), CodeNotAllowed); e.Message != "2 of 2 sandboxes: remove one first" {
		t.Errorf("at the limit: %s", e.Message)
	}
	refusedWith(t, "the same name again", second(s.MakeSandbox(ctx, "second", As(sbOlga))), CodeDuplicate)
	list, err := s.Sandboxes(ctx, As(sbDan))
	if err != nil || list.Most != 2 || len(list.Sandboxes) != 2 || !list.Sandboxes[0].Default || list.Sandboxes[1].Name != "second" || !list.Sandboxes[1].Asleep {
		t.Fatalf("the list: %+v, %v", list, err)
	}

	// Dan opens it; Dan's agent, a person who is not in it, and anybody
	// in one that is not there do not.
	entry, err := s.OpenSandbox(ctx, "second", As(sbDan))
	if err != nil || !strings.HasPrefix(entry.URL, "https://second-acme.fado.example/auth/enter?ticket=fadot_") {
		t.Fatalf("Dan's way in: %+v, %v", entry, err)
	}
	refusedWith(t, "the way in for Ann", second(s.OpenSandbox(ctx, "second", As(sbAnn))), CodeForbidden)
	refusedWith(t, "the way in for Dan's agent", second(s.OpenSandbox(ctx, "second", As(Principal{ID: "claude", Kind: ActorAgent, For: "dan", System: sbDan.System}))), CodeForbidden)
	refusedWith(t, "the way into nothing", second(s.OpenSandbox(ctx, "third", As(sbDan))), CodeUnknownSandbox)

	// Dan tries an expense there; Olga sees it before she removes it.
	box := k.open("second")
	if _, err := box.Create(ctx, "Expense", Values{"what": "a test"}, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	box.Close()
	if gone, err := s.PreviewRemove(ctx, RemovalOf{Sandbox: "second"}, As(sbOlga)); err != nil || gone.Blocked != nil || !removes(gone, "Expense", 1) {
		t.Errorf("what the removal takes: %+v, %v", gone, err)
	}
	if gone, err := s.PreviewRemove(ctx, RemovalOf{Sandbox: DefaultSandbox}, As(sbOlga)); err != nil || gone.Blocked == nil {
		t.Errorf("what the removal of the default one takes: %+v, %v", gone, err)
	}
	refusedWith(t, "a removal by Dan", second(s.RemoveSandbox(ctx, "second", As(sbDan))), CodeForbidden)
	refusedWith(t, "the removal of the default one", second(s.RemoveSandbox(ctx, DefaultSandbox, As(sbOlga))), CodeNotAllowed)
	if gone, err := s.RemoveSandbox(ctx, "second", As(sbOlga)); err != nil || !removes(gone, "Expense", 1) {
		t.Errorf("the removal: %+v, %v", gone, err)
	}
	refusedWith(t, "the removal again", second(s.RemoveSandbox(ctx, "second", As(sbOlga))), CodeUnknownSandbox)
	// Its name is free, and its place among the two.
	if _, err := s.MakeSandbox(ctx, "second", As(sbDan)); err != nil {
		t.Fatal(err)
	}
	var kept, removedBy string
	if err := s.db.QueryRow("SELECT made_by, removed_by FROM fado_sandboxes WHERE name = 'second' AND removed_at > 0").Scan(&kept, &removedBy); err != nil || kept != "dan" || removedBy != "olga" {
		t.Errorf("who made and removed the first: %s, %s, %v", kept, removedBy, err)
	}
	// One whose files are gone is said to be, and is made again.
	os.RemoveAll(filepath.Join(k.folder, "second"))
	if list, err = s.Sandboxes(ctx, As(sbDan)); err != nil || !list.Sandboxes[1].Missing {
		t.Errorf("one with no files: %+v, %v", list.Sandboxes[1], err)
	}
	if _, err := s.MakeSandbox(ctx, "second", As(sbDan)); err != nil {
		t.Errorf("one made again: %v", err)
	}
	// One that is not made leaves nothing.
	if _, err := s.RemoveSandbox(ctx, "second", As(sbOlga)); err != nil {
		t.Fatal(err)
	}
	k.fails = errors.New("the disk is full")
	if _, err := s.MakeSandbox(ctx, "second", As(sbDan)); err == nil {
		t.Error("a sandbox that could not be made was")
	}
	if list, err = s.Sandboxes(ctx, As(sbDan)); err != nil || len(list.Sandboxes) != 1 {
		t.Errorf("the list after a failure: %+v, %v", list, err)
	}
}

func removes(r *Removal, class string, documents int64) bool {
	if r == nil {
		return false
	}
	for _, c := range r.Classes {
		if c.Name == class {
			return c.Documents == documents
		}
	}
	return false
}

// A server that makes none says so, and so does a sandbox.
func TestAServerWithoutSandboxes(t *testing.T) {
	ctx := context.Background()
	s := openAcme(t, "acme")
	if list, err := s.Sandboxes(ctx, olgaDesigns); err != nil || list.Most != 0 || list.Sandboxes == nil || len(list.Sandboxes) != 0 {
		t.Errorf("the list: %+v, %v", list, err)
	}
	if e := refusedWith(t, "a sandbox", second(s.MakeSandbox(ctx, "sandbox", olgaDesigns)), CodeNotSupported); !strings.Contains(e.Hint, `"sandboxes"`) {
		t.Errorf("the hint: %s", e.Hint)
	}
	if _, ok := s.SandboxSide(); ok {
		t.Error("a server says it is a sandbox")
	}
	_, k := serverOfAcme(t, 1)
	if _, err := k.store(t).MakeSandbox(ctx, "sandbox", As(sbDan)); err == nil {
		t.Error("a sandbox made a sandbox")
	}
}

func (k *hereKeeper) store(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "box.fado"), Options{Users: true, SandboxOf: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// The people of the server in its sandbox: its designers and
// administrators, for as long as they are, let in by a ticket once.
func TestThePeopleOfTheServerInItsSandbox(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 1)
	if _, err := s.MakeSandbox(ctx, DefaultSandbox, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	box, side := k.side(DefaultSandbox)
	users := func() string {
		t.Helper()
		list, err := box.Users(ctx, UserFilter{}, As(sbOlga))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, u := range list {
			text, _ := json.Marshal(map[string]any{"id": u.ID, "groups": u.Groups, "system": u.System, "off": u.Disabled})
			out = append(out, string(text))
		}
		return strings.Join(out, "\n")
	}
	const both = `"system":["administrators","designers"]`
	want := `{"groups":["finance"],"id":"dan","off":false,` + both + "}\n" + `{"groups":[],"id":"olga","off":false,` + both + "}"
	if got := users(); got != want {
		t.Errorf("the users of the sandbox:\n%s\nwanted\n%s", got, want)
	}

	text, ends, err := side.Ticket("dan")
	if err != nil || ends != k.clock.now.Unix()+60 {
		t.Fatalf("the ticket: ends %d, %v", ends, err)
	}
	last := map[bool]string{true: "b", false: "a"}[strings.HasSuffix(text, "a")]
	for _, wrong := range []string{"", text + "x", text[:len(text)-1], text[:len(text)-1] + last} {
		refusedWith(t, "the ticket "+wrong, second(box.EnterWithTicket(ctx, wrong, "10.0.0.1", SessionLengths{})), CodeSignInRefused)
	}
	sess, err := box.EnterWithTicket(ctx, text, "10.0.0.1", SessionLengths{})
	if err != nil || sess.User != "dan" || sess.Way != WayServer {
		t.Fatalf("Dan's session: %+v, %v", sess, err)
	}
	p, _, err := box.SessionCaller(ctx, sess.Token)
	if err != nil || p.ID != "dan" || !p.in(GroupAdministrators) || !p.in(GroupDesigners) {
		t.Errorf("who Dan is there: %+v, %v", p, err)
	}
	refusedWith(t, "the ticket again", second(box.EnterWithTicket(ctx, text, "10.0.0.1", SessionLengths{})), CodeSignInRefused)
	late, _, err := side.Ticket("dan")
	if err != nil {
		t.Fatal(err)
	}
	k.clock.now = k.clock.now.Add(time.Minute)
	refusedWith(t, "a ticket a minute later", second(box.EnterWithTicket(ctx, late, "10.0.0.1", SessionLengths{})), CodeSignInRefused)
	if _, _, err := side.Ticket("ann"); code(err) != CodeUnknownUser {
		t.Errorf("a ticket for Ann: %v", err)
	}

	// Olga makes a test person there, and gives Dan another group there.
	if _, err := box.CreateUser(ctx, User{ID: "test-ann", Kind: ActorPerson, Groups: []string{"finance"}}, As(sbOlga)); err != nil {
		t.Fatal(err)
	}
	if _, err := box.SetUser(ctx, "dan", UserEdit{Groups: &[]string{"payments"}}, As(sbOlga)); err != nil {
		t.Fatal(err)
	}
	// Dan designs no more on the server: what Dan had open there ends.
	was := k.changed()
	if _, err := s.SetUser(ctx, "dan", UserEdit{System: &[]string{}}, As(sbOlga)); err != nil {
		t.Fatal(err)
	}
	if k.changed() == was {
		t.Error("the keeper is not told that the people changed")
	}
	if err := side.Members(ctx, k.people()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := box.SessionCaller(ctx, sess.Token); !errors.Is(err, ErrUnknownKey) {
		t.Errorf("Dan's session after Dan left the designers: %v", err)
	}
	want = `{"groups":["payments"],"id":"dan","off":true,` + both + "}\n" + `{"groups":[],"id":"olga","off":false,` + both + "}\n" + `{"groups":["finance"],"id":"test-ann","off":false,"system":[]}`
	if got := users(); got != want {
		t.Errorf("the users after:\n%s\nwanted\n%s", got, want)
	}
	// And is back when Dan designs again, with the groups Dan has there.
	if _, err := s.SetUser(ctx, "dan", UserEdit{System: &[]string{GroupDesigners}}, As(sbOlga)); err != nil {
		t.Fatal(err)
	}
	if err := side.Members(ctx, k.people()); err != nil {
		t.Fatal(err)
	}
	if got := users(); !strings.HasPrefix(got, `{"groups":["payments"],"id":"dan","off":false,`+both) {
		t.Errorf("the users after Dan is back:\n%s", got)
	}
}

// Dan, and the agent Dan connected, have a command carried out in a
// sandbox of the server (ADR-0137, items 13 and 14). There the agent is
// Dan's for as long as it is on the server, with what Dan may do there,
// and nobody allowed it a second time.
func TestACommandInASandbox(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 1)
	if _, err := s.MakeSandbox(ctx, DefaultSandbox, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	client, err := s.AddClient(ctx, Client{ID: "agent", Name: "The agent", RedirectURIs: []string{"http://127.0.0.1:1/back"}, Address: AddressAgents}, As(sbOlga))
	if err != nil {
		t.Fatal(err)
	}
	passes := map[string]*Passes{"dan": connect(t, s, *client, As(sbDan), time.Hour), "ann": connect(t, s, *client, As(sbAnn), time.Hour)}
	agentOf := func(person string) Principal {
		t.Helper()
		p, err := s.PassCaller(ctx, passes[person].Pass, AddressAgents)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	danAgent := agentOf("dan")
	send := func(p Principal, name string) (string, error) {
		answer, err := s.InSandbox(ctx, name, "", "create", []byte(`{"class":"Expense"}`), As(p))
		return string(answer), err
	}

	const there = `"command":"create"`
	const both = `"system":["administrators","designers"]}`
	for _, c := range []struct {
		by   Principal
		want string
	}{
		{sbDan, `{` + there + `,"for":"","groups":["finance"],"id":"dan","kind":"person","name":"Dan","object":"{\"class\":\"Expense\"}",` + both},
		{danAgent, `{` + there + `,"for":"dan","groups":["finance"],"id":"dan~agent","kind":"agent","name":"The agent for Dan","object":"{\"class\":\"Expense\"}",` + both},
	} {
		// The second time the agent is a user of the sandbox already.
		for range 2 {
			if got, err := send(c.by, DefaultSandbox); err != nil || got != c.want {
				t.Errorf("%s in the sandbox: %v\n%s\nwant\n%s", c.by.ID, err, got, c.want)
			}
		}
	}

	for _, c := range []struct {
		what       string
		by         Principal
		name       string
		code, path string
	}{
		{"Ann, who designs nothing", sbAnn, DefaultSandbox, CodeForbidden, "/system/designers"},
		{"Ann's agent", agentOf("ann"), DefaultSandbox, CodeForbidden, "/system/designers"},
		{"a service that designs", Principal{ID: "import", Kind: ActorService, System: []string{GroupDesigners}}, DefaultSandbox, CodeForbidden, ""},
		{"an agent with a key of its own", Principal{ID: "robot", Kind: ActorAgent, System: []string{GroupDesigners}}, DefaultSandbox, CodeForbidden, ""},
		{"somebody with no name", Principal{System: []string{GroupDesigners}}, DefaultSandbox, CodeForbidden, ""},
		{"a sandbox that is not there", sbDan, "second-approval", CodeUnknownSandbox, "/sandbox"},
		{"a sandbox with no name", danAgent, "", CodeUnknownSandbox, "/sandbox"},
	} {
		got, err := send(c.by, c.name)
		var e *Error
		if !errors.As(err, &e) || e.Code != c.code || e.Path != c.path || got != "" {
			t.Errorf("%s: %q, %v, want %s at %q", c.what, got, err, c.code, c.path)
		}
	}

	// Only what the server says lets the agent act for Dan: it holds in
	// the sandbox it was said to, and for that person alone.
	box, side := k.side(DefaultSandbox)
	p := Principal{ID: "dan~agent", Kind: ActorAgent, System: []string{GroupDesigners}, For: "dan"}
	if _, _, err := box.Whoami(ctx, As(p)); code(err) != CodeForbidden {
		t.Errorf("Dan's agent, of whom the server said nothing yet: %v", err)
	}
	if _, err := side.Caller(ctx, SandboxCaller{ID: "dan~agent", For: "dan"}); err != nil {
		t.Fatal(err)
	}
	if with, err := box.ActsWith(ctx, As(Principal{ID: "dan~agent", Kind: ActorAgent, Groups: []string{"finance"}, System: []string{GroupAdministrators, GroupDesigners}, For: "dan"})); err != nil || !strings.Contains(with.Meaning, "acts with dan's groups") {
		t.Errorf("what it is told that it acts with: %+v, %v", with, err)
	}
	p.For = "olga"
	if _, _, err := box.Whoami(ctx, As(p)); code(err) != CodeForbidden {
		t.Errorf("Dan's agent, acting for Olga: %v", err)
	}
	if _, ok := s.SandboxSide(); ok {
		t.Error("the server itself takes the word of another for who calls")
	}
	s.subs.vouch("robot", "dan")
	if _, _, err := s.Whoami(ctx, As(Principal{ID: "robot", Kind: ActorAgent, For: "dan"})); code(err) != CodeForbidden || s.connectedAgent("robot", "dan") {
		t.Errorf("an agent vouched for in a database that is no sandbox: %v", err)
	}

	// Whoever is not in the sandbox, or is disabled there, is not let in.
	off := true
	if _, err := box.SetUser(ctx, "dan~agent", UserEdit{Disabled: &off}, As(sbOlga)); err != nil {
		t.Fatal(err)
	}
	for _, by := range []SandboxCaller{{ID: "ann"}, {ID: "ann~agent", For: "ann"}, {ID: "dan~agent", For: "dan"}, {}} {
		if p, err := side.Caller(ctx, by); !errors.Is(err, ErrUnknownKey) || p.ID != "" {
			t.Errorf("%+v is let in as %+v, %v", by, p, err)
		}
	}
	if p, err := side.Caller(ctx, SandboxCaller{ID: "dan"}); err != nil || p.ID != "dan" {
		t.Errorf("Dan, whose agent was disabled there: %+v, %v", p, err)
	}

	// The commands of the server stay the server's: nothing it holds says
	// that the agent worked in the sandbox but its line of the log.
	if docs, err := s.Count(ctx, Filter{Class: "Expense"}, As(sbDan)); err != nil || docs != 1 {
		t.Errorf("the expenses of the server: %d, %v", docs, err)
	}
}
