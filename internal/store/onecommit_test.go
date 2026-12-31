package store

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// An import of an app is one transaction (ADR-0108, item 11): the storage
// is made to fail at each statement of the import in turn, from its
// BEGIN to its COMMIT, one statement a run, and after each run the
// database is as it was, every table and view of it, and so is what the
// store holds of it, and the log's seals hold. The run that fails no
// statement commits once, and the database is then the one a twin got by
// an import that nothing troubled. Two imports: one of things the
// database does not have, and one of new versions of things it has, a
// table with rows among them.
func TestAnImportIsOneCommit(t *testing.T) {
	for _, c := range []struct {
		name   string
		before func(t *testing.T, s *Store)
		change func(t *testing.T, sandbox *Store)
		data   bool
		says   string
	}{
		{
			name: "new things",
			says: "app Travel_requests new; table Destination new; action agency.book new; class TravelRequest new; class Expense there; group travel_approvers new; group travellers new",
		},
		{
			// With its documents and rows (ADR-0108, step 2): the import
			// writes them in the same transaction.
			name: "new things with documents",
			data: true,
			says: "app Travel_requests new; table Destination new; action agency.book new; class TravelRequest new; class Expense there; documents TravelRequest new; rows Destination new; group travel_approvers new; group travellers new",
		},
		{
			name: "new versions",
			before: func(t *testing.T, s *Store) {
				ctx := context.Background()
				for _, step := range []func() error{
					func() error { _, err := s.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
					func() error { _, err := s.DefineTable(ctx, []byte(destination), olgaDesigns); return err },
					func() error { _, err := s.DefineAction(ctx, []byte(agencyBook), olgaDesigns); return err },
					func() error { _, err := s.DefineClass(ctx, []byte(bookedTravel), olgaDesigns); return err },
				} {
					if err := step(); err != nil {
						t.Fatal(err)
					}
				}
			},
			change: func(t *testing.T, sandbox *Store) {
				ctx := context.Background()
				for _, step := range []func() error{
					func() error {
						_, err := sandbox.DefineApp(ctx, []byte(strings.Replace(travelApp, "Trips asked for", "Trips", 1)), olgaDesigns)
						return err
					},
					func() error {
						_, err := sandbox.DefineTable(ctx, []byte(strings.Replace(destination, "its daily allowance", "the allowance of a day there", 1)), olgaDesigns)
						return err
					},
					func() error {
						_, err := sandbox.DefineAction(ctx, []byte(strings.Replace(agencyBook, "Books the trip", "Books the trip with the agency", 1)), olgaDesigns)
						return err
					},
					func() error {
						changed := strings.Replace(bookedTravel, `"days": {"type": "int", "required": true},`, `"days": {"type": "int", "required": true}, "purpose": {"type": "text"},`, 1)
						changed = strings.Replace(changed, `"update": "INGROUP(\"travel_approvers\")"`, `"update": "INGROUP(\"travel_approvers\") OR INGROUP(\"travel_desk\")"`, 1)
						_, err := sandbox.DefineClass(ctx, []byte(changed), olgaDesigns)
						return err
					},
				} {
					if err := step(); err != nil {
						t.Fatal(err)
					}
				}
			},
			says: "app Travel_requests version; table Destination version; action agency.book version; class TravelRequest version; class Expense there; group travel_approvers new; group travel_desk new; group travellers new",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			sandbox := openForAnImport(t, filepath.Join(dir, "acme-sandbox.fado"), false)
			acme := openForAnImport(t, filepath.Join(dir, "acme.fado"), true)
			twin := openForAnImport(t, filepath.Join(dir, "twin.fado"), false)
			for _, s := range []*Store{sandbox, acme, twin} {
				if c.before != nil {
					c.before(t, s)
				}
			}
			if c.before != nil {
				// Acme has a destination and a trip asked for.
				for _, s := range []*Store{acme, twin} {
					if _, err := s.ImportRows(ctx, "Destination", []Values{{"code": "Oslo", "per_diem": "120.00 EUR"}}, annTravels); err != nil {
						t.Fatal(err)
					}
					if _, err := s.Create(ctx, "TravelRequest", Values{"destination": "Oslo", "days": 3}, annTravels, WithID("TR-1")); err != nil {
						t.Fatal(err)
					}
				}
			}
			if c.change != nil {
				c.change(t, sandbox)
			} else {
				for _, step := range []func() error{
					func() error { _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); return err },
					func() error { _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); return err },
					func() error { _, err := sandbox.DefineAction(ctx, []byte(agencyBook), olgaDesigns); return err },
					func() error { _, err := sandbox.DefineClass(ctx, []byte(bookedTravel), olgaDesigns); return err },
				} {
					if err := step(); err != nil {
						t.Fatal(err)
					}
				}
			}
			pkg, opts := exported(t, sandbox, "Travel_requests"), []Option{olgaDesigns}
			if c.data {
				// Two destinations and two trips in the sandbox, one of
				// them approved, which made an expense and queued a
				// booking there.
				if _, err := sandbox.ImportRows(ctx, "Destination", []Values{{"code": "Oslo", "per_diem": "120.00 EUR"}, {"code": "Rome", "per_diem": "90.00 EUR"}}, annTravels); err != nil {
					t.Fatal(err)
				}
				for _, id := range []string{"TR-1", "TR-2"} {
					if _, err := sandbox.Create(ctx, "TravelRequest", Values{"destination": "Oslo", "days": 3}, annTravels, WithID(id)); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := sandbox.Transition(ctx, "TravelRequest", "TR-2", "approve", nil, annTravels); err != nil {
					t.Fatal(err)
				}
				var buf bytes.Buffer
				if err := sandbox.ExportApp(ctx, &buf, "Travel_requests", olgaKeeps, WithData(), forAuditor); err != nil {
					t.Fatal(err)
				}
				pkg, opts = buf.Bytes(), []Option{olgaDesigns, WithData()}
			}
			plan, err := acme.PreviewImport(ctx, pkg, opts...)
			if err != nil || says(plan) != c.says {
				t.Fatalf("the preview: %v\n%s\nwanted\n%s", err, says(plan), c.says)
			}

			stored, held := everything(t, acme), heldOf(acme)
			statements := 0
			for n := 1; ; n++ {
				if n > 2000 {
					t.Fatal("the import never got past the planted failures")
				}
				planted.arm(n)
				_, err := acme.ImportApp(ctx, pkg, opts...)
				failed, commits := planted.disarm()
				if failed == "" {
					if err != nil {
						t.Fatalf("with no statement failed, the import failed: %v", err)
					}
					if commits != 1 {
						t.Errorf("the import committed %d times", commits)
					}
					statements = n - 1
					break
				}
				if err == nil {
					t.Fatalf("the failure planted at statement %d did not stop the import:\n%s", n, failed)
				}
				if codeOfErr(err) != CodeStorage || !strings.Contains(err.Error(), "nothing was written") {
					t.Errorf("the failure planted at statement %d is answered %v", n, err)
				}
				if now := everything(t, acme); now != stored {
					t.Fatalf("the failure planted at statement %d left the database changed:\n%s", n, failed)
				}
				if now := heldOf(acme); now != held {
					t.Fatalf("the failure planted at statement %d left the store holding\n%s\nin place of\n%s", n, now, held)
				}
				logIsClean(t, acme, "acme")
			}
			// Each statement from the BEGIN to the COMMIT failed once.
			if statements < 10 {
				t.Errorf("the import wrote in %d statements; the test counted none of it", statements)
			}
			t.Logf("%s: each of the %d statements of the import failed once", c.name, statements)
			if _, err := twin.ImportApp(ctx, pkg, opts...); err != nil {
				t.Fatal(err)
			}
			if got, want := definitionsOf(t, acme), definitionsOf(t, twin); got != want {
				t.Errorf("after the failures, the import made\n%s\nand with none\n%s", got, want)
			}
			if got, want := heldOf(acme), heldOf(twin); got != want {
				t.Errorf("after the failures, the store holds\n%s\nand with none\n%s", got, want)
			}
			logIsClean(t, acme, "acme")
		})
	}
}

// agencyBook is an action of Travel requests that a Go function of the
// program carries out, and bookedTravel the travel request whose
// approval calls it.
const agencyBook = `{"name": "agency.book", "label": "Book the trip", "description": "Books the trip.", "params": {"trip": "text"}}`

var bookedTravel = strings.Replace(travelRequest, `"do": [{"action": "create", "class": "Expense", "values": {"what": "\"Trip to \" & destination", "total": "allowance"}}]`,
	`"do": [{"action": "create", "class": "Expense", "values": {"what": "\"Trip to \" & destination", "total": "allowance"}}, {"action": "agency.book", "args": {"trip": "destination"}}]`, 1)

// openForAnImport opens one of acme's databases for the test, with Olga
// in it and Expenses defined; with faulty, through the driver whose
// statements the test fails. No worker and no checkpointer runs, so the
// statements the test counts are the import's.
func openForAnImport(t *testing.T, path string, faulty bool) *Store {
	t.Helper()
	if faulty {
		testDriver = planted.wrap
		defer func() { testDriver = nil }()
	}
	clock := &still{now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	s, err := Open(path, Options{Users: true, Now: clock.Now, CheckpointEvery: time.Hour, Outbox: OutboxOptions{Manual: true},
		Actions: map[string]ActionFunc{"agency.book": func(context.Context, *ActionCall) (Values, error) { return nil, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	if _, err := s.CreateUser(ctx, User{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners}}, machine); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineApp(ctx, []byte(expensesApp), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(expenseV1), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	return s
}

// everything is the whole database as text: every table and view of it,
// each row of each, sorted.
func everything(t *testing.T, s *Store) string {
	t.Helper()
	ctx := context.Background()
	list := "SELECT name FROM sqlite_master WHERE type IN ('table', 'view') ORDER BY name"
	if s.be.postgres {
		list = "SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() ORDER BY table_name"
	}
	var names []string
	rows, err := s.db.QueryContext(ctx, list)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	rows.Close()
	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, "%s:\n%s", n, answered(t, s.db, "SELECT * FROM "+quote(n)))
	}
	return b.String()
}

// definitionsOf is what an import makes, as text that two databases
// made alike share: the stored definitions, their versions and who
// defined each, the groups, and the rows of the app's table.
func definitionsOf(t *testing.T, s *Store) string {
	t.Helper()
	var b strings.Builder
	for _, q := range []string{
		"SELECT name, version, json FROM apps",
		"SELECT name, version, json FROM tables_registry",
		"SELECT name, version, json FROM classes",
		"SELECT class, version, json FROM class_versions",
		"SELECT name, version, json FROM actions",
		"SELECT action, version, json FROM action_versions",
		"SELECT what, name, version, defined_by FROM definitions",
		"SELECT name, label, description FROM fado_groups",
		`SELECT code, per_diem FROM "Destination"`,
		`SELECT "id", "title", "state", "version", "created_by", "destination", "days" FROM "TravelRequest"`,
	} {
		fmt.Fprintf(&b, "%s:\n%s", q, answered(t, s.db, q))
	}
	return b.String()
}

// answered is the rows of a question, each as text, sorted.
func answered(t *testing.T, db *sql.DB, q string) string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		parts := make([]string, len(vals))
		for i, v := range vals {
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			parts[i] = fmt.Sprint(v)
		}
		lines = append(lines, strings.Join(parts, " | "))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n") + "\n"
}

// heldOf is what the store holds of its definitions, as text.
func heldOf(s *Store) string {
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	var b strings.Builder
	for _, n := range s.appOrder {
		a := s.apps[strings.ToUpper(n)]
		fmt.Fprintf(&b, "app %s %d %s\n", a.Name, a.Version, a.json)
	}
	for _, n := range s.tableOrder {
		tb := s.tables[strings.ToUpper(n)]
		fmt.Fprintf(&b, "table %s %d %s\n", tb.def.Name, tb.def.Version, tb.json)
	}
	for _, n := range s.actionOrder {
		a := s.actions[strings.ToUpper(n)]
		fmt.Fprintf(&b, "action %s %d %s\n", a.spec.Name, a.spec.Version, a.json)
	}
	for _, n := range s.order {
		c := s.classes[strings.ToUpper(n)]
		fmt.Fprintf(&b, "class %s %d %s\n", c.cls.Name, c.cls.Version, c.json)
	}
	s.people.mu.RLock()
	var groups []string
	for name := range s.people.groups {
		groups = append(groups, name)
	}
	s.people.mu.RUnlock()
	sort.Strings(groups)
	fmt.Fprintf(&b, "groups %s\n", strings.Join(groups, ", "))
	return b.String()
}

// planted fails the storage at one statement: the nth of the
// transactions of the import, counted on every connection of a database
// opened through it from each BEGIN up to and with its COMMIT, and says
// how many COMMITs there were.
var planted = &plantedFailure{}

const plantedWords = "the storage failed here, as the test planted"

type plantedFailure struct {
	mu       sync.Mutex
	armed    bool
	counting bool
	n, at    int
	failed   string
	commits  int
	drivers  sync.Map // the name of a store's driver, and the name of its wrapper
}

// wrap names the wrapper of the driver of that name, registering it the
// first time.
func (p *plantedFailure) wrap(name string) string {
	wrapped := "planted-" + name
	if _, done := p.drivers.LoadOrStore(name, wrapped); !done {
		db, err := sql.Open(name, "")
		if err != nil {
			panic(err)
		}
		base := db.Driver()
		db.Close()
		sql.Register(wrapped, plantedDriver{base})
	}
	return wrapped
}

func (p *plantedFailure) arm(at int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.armed, p.counting, p.n, p.at, p.failed, p.commits = true, false, 0, at, "", 0
}

// disarm answers the statement that was failed, "" when none was, and
// how many transactions were committed.
func (p *plantedFailure) disarm() (string, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.armed, p.counting = false, false
	return p.failed, p.commits
}

// before counts a statement, and fails it when its turn has come.
func (p *plantedFailure) before(query string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.armed {
		return nil
	}
	if !p.counting {
		if !strings.HasPrefix(query, "BEGIN") {
			return nil
		}
		p.counting = true
	}
	p.n++
	if p.n == p.at {
		p.failed = fmt.Sprintf("statement %d: %s", p.n, query)
		return errors.New(plantedWords)
	}
	return nil
}

// after stops the count at a COMMIT, until the next BEGIN, and takes
// back the count of a statement the driver sends again another way.
func (p *plantedFailure) after(query string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.counting {
		return
	}
	switch {
	case errors.Is(err, driver.ErrSkip):
		p.n--
	case query == "COMMIT" && err == nil:
		p.counting = false
		p.commits++
	}
}

type plantedDriver struct{ base driver.Driver }

func (d plantedDriver) Open(name string) (driver.Conn, error) {
	c, err := d.base.Open(name)
	if err != nil {
		return nil, err
	}
	return &plantedConn{c}, nil
}

type plantedConn struct{ driver.Conn }

func (c *plantedConn) Prepare(query string) (driver.Stmt, error) {
	s, err := c.Conn.Prepare(query)
	if err != nil {
		return nil, err
	}
	return &plantedStmt{s, query}, nil
}

func (c *plantedConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	pc, ok := c.Conn.(driver.ConnPrepareContext)
	if !ok {
		return c.Prepare(query)
	}
	s, err := pc.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	return &plantedStmt{s, query}, nil
}

func (c *plantedConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if bt, ok := c.Conn.(driver.ConnBeginTx); ok {
		return bt.BeginTx(ctx, opts)
	}
	//lint:ignore SA1019 the driver has nothing newer
	return c.Conn.Begin()
}

func (c *plantedConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	ec, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	if err := planted.before(query); err != nil {
		return nil, err
	}
	r, err := ec.ExecContext(ctx, query, args)
	planted.after(query, err)
	return r, err
}

func (c *plantedConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	qc, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	if err := planted.before(query); err != nil {
		return nil, err
	}
	r, err := qc.QueryContext(ctx, query, args)
	planted.after(query, err)
	return r, err
}

func (c *plantedConn) CheckNamedValue(nv *driver.NamedValue) error {
	if nc, ok := c.Conn.(driver.NamedValueChecker); ok {
		return nc.CheckNamedValue(nv)
	}
	return driver.ErrSkip
}

func (c *plantedConn) ResetSession(ctx context.Context) error {
	if r, ok := c.Conn.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

func (c *plantedConn) IsValid() bool {
	if v, ok := c.Conn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}

func (c *plantedConn) Ping(ctx context.Context) error {
	if p, ok := c.Conn.(driver.Pinger); ok {
		return p.Ping(ctx)
	}
	return nil
}

// Gather is the Postgres store's: the writes of a commit travel together
// (ADR-0104, item 7), through the wrapper as without it.
func (c *plantedConn) Gather(ctx context.Context) error {
	if g, ok := c.Conn.(interface{ Gather(context.Context) error }); ok {
		return g.Gather(ctx)
	}
	return nil
}

type plantedStmt struct {
	driver.Stmt
	query string
}

func (s *plantedStmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if err := planted.before(s.query); err != nil {
		return nil, err
	}
	var r driver.Result
	var err error
	if ec, ok := s.Stmt.(driver.StmtExecContext); ok {
		r, err = ec.ExecContext(ctx, args)
	} else {
		//lint:ignore SA1019 the driver has nothing newer
		r, err = s.Stmt.Exec(values(args))
	}
	planted.after(s.query, err)
	return r, err
}

func (s *plantedStmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	if err := planted.before(s.query); err != nil {
		return nil, err
	}
	var r driver.Rows
	var err error
	if qc, ok := s.Stmt.(driver.StmtQueryContext); ok {
		r, err = qc.QueryContext(ctx, args)
	} else {
		//lint:ignore SA1019 the driver has nothing newer
		r, err = s.Stmt.Query(values(args))
	}
	planted.after(s.query, err)
	return r, err
}

func (s *plantedStmt) CheckNamedValue(nv *driver.NamedValue) error {
	if nc, ok := s.Stmt.(driver.NamedValueChecker); ok {
		return nc.CheckNamedValue(nv)
	}
	return driver.ErrSkip
}

func values(args []driver.NamedValue) []driver.Value {
	out := make([]driver.Value, len(args))
	for i, a := range args {
		out[i] = a.Value
	}
	return out
}

// So is an import between a server and its sandbox (ADR-0137, item 16),
// either way: with every kind of thing in it, and with what both sides
// changed. The statement that fails leaves nothing written, here and in
// what the sandbox remembers, and the import made after it is the one a
// twin makes.
func TestAnImportFromASandboxIsOneCommit(t *testing.T) {
	ctx := context.Background()
	fail := func(t *testing.T, s *Store, from ImportFrom, by Option) {
		t.Helper()
		stored, held := everything(t, s), heldOf(s)
		for n := 1; ; n++ {
			if n > 2000 {
				t.Fatal("the import never got past the planted failures")
			}
			planted.arm(n)
			_, err := s.ImportFrom(ctx, from, by)
			failed, commits := planted.disarm()
			if failed == "" {
				if err != nil || commits != 1 {
					t.Fatalf("with no statement failed, the import committed %d times: %v", commits, err)
				}
				if n < 40 {
					t.Errorf("the import wrote in %d statements; the test counted few of them", n-1)
				}
				t.Logf("each of the %d statements of the import failed once", n-1)
				return
			}
			if err == nil {
				t.Fatalf("the failure planted at statement %d did not stop the import:\n%s", n, failed)
			}
			if codeOfErr(err) != CodeStorage {
				t.Errorf("the failure planted at statement %d is answered %v", n, err)
			}
			if now := everything(t, s); now != stored {
				t.Fatalf("the failure planted at statement %d left the database changed:\n%s", n, failed)
			}
			if now := heldOf(s); now != held {
				t.Fatalf("the failure planted at statement %d left the store holding\n%s\nin place of\n%s", n, now, held)
			}
		}
	}
	// built is a server and its sandbox with something to import, the one
	// that takes it opened through the driver whose statements fail.
	built := func(t *testing.T, into bool, faulty bool) (*Store, *Store, Option) {
		t.Helper()
		if faulty && !into {
			testDriver = planted.wrap
		}
		s, k := serverOfAcme(t, 3)
		testDriver = nil
		if _, err := s.MakeSandbox(ctx, "second-approval", As(sbDan)); err != nil {
			t.Fatal(err)
		}
		if faulty && into {
			testDriver = planted.wrap
		}
		box := k.open("second-approval")
		testDriver = nil
		dan := As(Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners}})
		if into {
			secondApproval(t, s, As(sbOlga))
		} else {
			secondApproval(t, box, dan)
		}
		return s, box, dan
	}
	for _, into := range []bool{false, true} {
		name := "from the sandbox"
		if into {
			name = "from the server"
		}
		t.Run(name, func(t *testing.T) {
			takes := func(faulty bool) (*Store, ImportFrom, Option) {
				s, box, dan := built(t, into, faulty)
				if into {
					return box, ImportFrom{Server: true}, dan
				}
				return s, ImportFrom{Sandbox: "second-approval"}, As(sbDan)
			}
			s, from, by := takes(true)
			// The file is kept before the import begins, in a transaction of
			// its own: here it is there already.
			if _, err := s.PutBlob(ctx, "approve.png", "image/png", strings.NewReader("another picture"), As(sbOlga)); err != nil {
				t.Fatal(err)
			}
			fail(t, s, from, by)
			twin, from, by := takes(false)
			if _, err := twin.ImportFrom(ctx, from, by); err != nil {
				t.Fatal(err)
			}
			if got, want := heldOf(s), heldOf(twin); got != want {
				t.Errorf("after the failures, the store holds\n%s\nand with none\n%s", got, want)
			}
			for _, q := range []string{"SELECT what, name, version, defined_by FROM definitions", "SELECT what, name, version, package FROM fado_imported", `SELECT currency, rate FROM "Rates"`,
				`SELECT "id", "title", "state", "version", "created_by" FROM "Screen"`, "SELECT what, name, there, here, mark FROM fado_sandbox_things WHERE what <> 'document' OR substr(name, 1, 7) = 'Screen:'"} {
				if got, want := answered(t, s.db, q), answered(t, twin.db, q); got != want {
					t.Errorf("%s: after the failures\n%s\nand with none\n%s", q, got, want)
				}
			}
			logIsClean(t, s, "the one that takes")
		})
	}
}
