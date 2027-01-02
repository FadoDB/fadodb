package store

import (
	"bytes"
	"context"
	"database/sql"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// A class and a table a database holds under a name that begins fado_
// are read in SQL under a second name, and answer every command as the
// same class and table do under a free name (ADR-0152). The test builds
// the same small database twice, once under free names and once under
// the engine's beginning, asks each the same commands and holds the
// answers to each other, word for word but for the names.
//
// A new definition under the beginning is refused, so the second
// database is made as one that held its definitions before the engine
// took the beginning: the store is told that it holds them.

// secondClass is a class with states, a list, a kept figure over the
// table and a live list over the other class; NAME, OTHER and TABLE are
// put in.
const secondClass = `{
 "name": "NAME",
 "title": "what",
 "variables": {
   "what":   {"type": "text", "required": true},
   "code":   {"type": "text"},
   "net":    {"type": "decimal", "scale": 2},
   "lines":  {"type": "rows", "schema": {"text": "text", "qty": "int"}},
   "rate":   {"mode": "triggered", "on": ["table:TABLE", "enter:checked"], "formula": "LOOKUP(TABLE, what, code = THIS.code)"},
   "others": {"mode": "live", "formula": "QUERY(OTHER, {what, net}, code = THIS.code, {what})"},
   "sum":    {"mode": "live", "formula": "LOOKUP(OTHER, SUM(net), code = THIS.code)"},
   "totals": {"mode": "live", "formula": "QUERY(OTHER, {code, COUNT(id), SUM(net)}, net > 0, {code})"},
   "kept":   {"type": "rows", "schema": {"what": "text", "net": "decimal(2)"}, "mode": "triggered", "on": ["enter:checked"], "formula": "QUERY(OTHER, {what, net}, code = THIS.code, {what})"}
 },
 "states": {"initial": "open", "list": ["open", "checked", "done"], "final": ["done"]},
 "transitions": [{"name": "check", "from": "open", "to": "checked"}, {"name": "finish", "from": "checked", "to": "done"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}
}`

const secondOther = `{
 "name": "OTHER",
 "title": "what",
 "variables": {
   "what": {"type": "text", "required": true},
   "code": {"type": "text"},
   "net":  {"type": "decimal", "scale": 2},
   "seen": {"mode": "live", "formula": "LOOKUP(NAME, COUNT(what), code = THIS.code)"},
   "all":  {"mode": "live", "formula": "QUERY(NAME, {what, net, state}, code = THIS.code, {what})"}
 },
 "states": {"initial": "open", "list": ["open", "done"], "final": ["done"]},
 "transitions": [{"name": "finish", "from": "open", "to": "done"}],
 "rules": [{"on": "enter", "state": "done",
   "do": [{"action": "transition", "class": "NAME", "where": "code = THIS.code AND state = \"open\"", "name": "check"}]}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}
}`

const secondTable = `{"name": "TABLE", "columns": {"code": "text", "what": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}`

// secondNamed are the names of the two databases.
type secondNamed struct{ class, other, table string }

func (n secondNamed) in(text string) string {
	return strings.NewReplacer("NAME", n.class, "OTHER", n.other, "TABLE", n.table).Replace(text)
}

var (
	secondFree  = secondNamed{"Ledger", "Entry", "Rates"}
	secondTaken = secondNamed{"fado_ledger", "Fado_entry", "fado_rates"}
)

// secondID matches what the engine makes anew for each database: the
// ids of its events.
var secondID = regexp.MustCompile(`[0-9A-HJKMNP-TV-Z]{26}`)

func TestAClassUnderTheEnginesBeginningAnswersAsAnyClass(t *testing.T) {
	ctx := context.Background()
	at := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	olga := Principal{ID: "olga", System: []string{GroupDesigners, GroupAdministrators, GroupAnalysts, GroupContentAdministrators}}
	open := func(path string) *Store {
		t.Helper()
		s, err := Open(path, Options{Outbox: OutboxOptions{Manual: true}, Now: func() time.Time { return at }})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	build := func(n secondNamed, held bool) (*Store, string) {
		t.Helper()
		s, path := openStore(t, Options{Outbox: OutboxOptions{Manual: true}, Now: func() time.Time { return at }})
		if held {
			// As a database that defined them before the engine took the
			// beginning: the definitions are taken as ones it holds.
			s.cmu.Lock()
			s.holdsFn, s.takesStored = func(string) bool { return true }, true
			s.cmu.Unlock()
		}
		if _, err := s.DefineTable(ctx, []byte(n.in(secondTable)), As(olga)); err != nil {
			t.Fatalf("the table %s: %v", n.table, err)
		}
		if _, err := s.DefineClasses(ctx, [][]byte{[]byte(n.in(secondClass)), []byte(n.in(secondOther))}, As(olga)); err != nil {
			t.Fatalf("the classes %s and %s: %v", n.class, n.other, err)
		}
		if held {
			s.cmu.Lock()
			s.holdsFn, s.takesStored = s.holdsClass, false
			s.cmu.Unlock()
		}
		return s, path
	}
	free, _ := build(secondFree, false)
	defer free.Close()
	taken, takenPath := build(secondTaken, true)
	defer func() { taken.Close() }()

	// The same commands to both, each answer held to the other.
	both := func(command, object string) {
		t.Helper()
		a, errA := execCommand(ctx, free, olga, command, []byte(secondFree.in(object)))
		b, errB := execCommand(ctx, taken, olga, command, []byte(secondTaken.in(object)))
		if (errA == nil) != (errB == nil) {
			t.Fatalf("%s %s: under free names %v, under the engine's beginning %v", command, object, errA, errB)
		}
		if errA != nil {
			if errA.Error() != strings.NewReplacer(secondTaken.class, secondFree.class, secondTaken.other, secondFree.other, secondTaken.table, secondFree.table).Replace(errB.Error()) {
				t.Errorf("%s %s is refused otherwise: %v and %v", command, object, errA, errB)
			}
			return
		}
		want := secondID.ReplaceAll(a, []byte("ID"))
		got := secondID.ReplaceAll(b, []byte("ID"))
		got = []byte(strings.NewReplacer(secondTaken.class, secondFree.class, secondTaken.other, secondFree.other, secondTaken.table, secondFree.table).Replace(string(got)))
		if !bytes.Equal(want, got) {
			t.Errorf("%s %s answers otherwise under the engine's beginning:\n free:  %s\n taken: %s", command, object, want, got)
		}
	}
	story := func() {
		both("import_rows", `{"table": "TABLE", "rows": [{"code": "a", "what": "first rate"}, {"code": "b", "what": "second rate"}]}`)
		both("create", `{"class": "NAME", "id": "L-1", "values": {"what": "ramps", "code": "a", "net": "10.50", "lines": [{"text": "one", "qty": 1}, {"text": "two", "qty": 2}]}}`)
		both("create", `{"class": "NAME", "id": "L-2", "values": {"what": "gates", "code": "b", "net": "4.00"}}`)
		both("create", `{"class": "NAME", "id": "L-3", "values": {"what": "docks", "code": "a", "net": "1.25"}}`)
		both("create", `{"class": "OTHER", "id": "E-1", "values": {"what": "an entry", "code": "a", "net": "3.00"}}`)
		both("create", `{"class": "OTHER", "id": "E-2", "values": {"what": "another", "code": "a", "net": "2.00"}}`)
		both("set", `{"class": "NAME", "id": "L-2", "values": {"net": "5.00", "lines": [{"text": "three", "qty": 3}]}}`)
		both("transition", `{"class": "NAME", "id": "L-1", "transition": "check"}`)
		both("transition", `{"class": "NAME", "id": "L-1", "transition": "finish"}`)
		both("transition", `{"class": "NAME", "id": "L-3", "transition": "check"}`)
		both("delete", `{"class": "NAME", "id": "L-3"}`)
		// A rule of the other class moves the documents of this one that
		// its condition finds, through the queue.
		both("create", `{"class": "NAME", "id": "L-4", "values": {"what": "cranes", "code": "a", "net": "7.00"}}`)
		both("transition", `{"class": "OTHER", "id": "E-2", "transition": "finish"}`)
		both("drain", `{}`)
		both("get", `{"class": "NAME", "id": "L-4"}`)
	}
	asks := func() {
		for _, q := range [][2]string{
			{"get_class", `{"name": "NAME"}`},
			{"get_table", `{"name": "TABLE"}`},
			{"table_rows", `{"table": "TABLE"}`},
			{"get", `{"class": "NAME", "id": "L-1"}`},
			{"get", `{"class": "OTHER", "id": "E-1"}`},
			{"history", `{"class": "NAME", "id": "L-2"}`},
			{"events", `{"class": "NAME", "id": "L-1"}`},
			{"transitions", `{"class": "NAME", "id": "L-2"}`},
			{"query", `{"class": "NAME"}`},
			{"query", `{"class": "NAME", "where": "net > 4 AND code = \"a\"", "order": ["-net"]}`},
			{"query", `{"class": "OTHER", "where": "code = \"a\""}`},
			{"query", `{"class": "SystemDocuments"}`},
			{"query", `{"class": "SystemDocuments", "where": "state = \"open\"", "order": ["class", "id"]}`},
			{"query", `{"class": "SystemDocuments", "reason": "a look past the rules"}`},
			{"count", `{"class": "SystemDocuments"}`},
			{"count", `{"class": "NAME", "where": "state <> \"done\""}`},
			{"flow", `{"class": "NAME"}`},
			{"flow", `{"class": "NAME", "spread": true}`},
			{"flow", `{"class": "NAME", "documents": {"state": "open"}}`},
			{"flow", `{"class": "NAME", "documents": {"created": true}}`},
			{"paths", `{"class": "NAME"}`},
			{"paths", `{"class": "NAME", "documents": {"path": ["open", "checked", "done"]}}`},
			{"throughput", `{"class": "NAME"}`},
			{"throughput", `{"class": "NAME", "documents": {"made": "2027-01-02"}}`},
			{"waiting", `{}`},
			{"waiting", `{"class": "NAME"}`},
			{"live", `{"class": "NAME", "id": "L-1", "variable": "others"}`},
			{"live", `{"class": "NAME", "id": "L-1", "variable": "others", "where": "net > 2"}`},
			{"live", `{"class": "NAME", "id": "L-1", "variable": "sum"}`},
			{"live", `{"class": "NAME", "id": "L-1", "variable": "totals"}`},
			{"live", `{"class": "OTHER", "id": "E-1", "variable": "all"}`},
			{"live", `{"class": "OTHER", "id": "E-1", "variable": "all", "where": "net > 5"}`},
			{"get", `{"class": "NAME", "id": "L-4"}`},
			{"query", `{"class": "NAME", "reason": "a look past the rules"}`},
			{"count", `{"class": "NAME", "reason": "a look past the rules"}`},
			{"lineage", `{"class": "NAME", "id": "L-4", "variable": "kept"}`},
			{"live", `{"class": "OTHER", "id": "E-1", "variable": "seen"}`},
			{"lineage", `{"class": "NAME", "id": "L-1", "variable": "rate"}`},
			{"lineage", `{"class": "NAME", "id": "L-1", "variable": "sum"}`},
			{"lineage", `{"class": "OTHER", "id": "E-1", "variable": "seen"}`},
			{"preview", `{"class": "NAME", "id": "L-2", "transition": "check"}`},
			{"list_classes", `{}`},
			{"list_tables", `{}`},
			{"check_log", `{}`},
		} {
			both(q[0], q[1])
		}
	}
	story()
	asks()

	// SQL reads each under its second name, with every view of it; the
	// first name is the engine's, and the refusal says the second.
	rows := func(s *Store, statement string) *Rows {
		t.Helper()
		out, err := s.SQL(ctx, statement, nil, As(olga))
		if err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
		return out
	}
	for _, view := range []string{"", "_history", "_events", "_actions", "_states", "_lines", "_lines_history"} {
		a := rows(free, `SELECT * FROM "`+secondFree.class+view+`"`)
		b := rows(taken, `SELECT * FROM "`+secondTaken.class+view+`$"`)
		if len(a.Rows) == 0 || len(a.Rows) != len(b.Rows) || !reflect.DeepEqual(a.Columns, b.Columns) {
			t.Errorf("the view %s%s: %d rows of %v under the free name, and %d of %v under the second name", secondTaken.class, view, len(a.Rows), a.Columns, len(b.Rows), b.Columns)
		}
	}
	if a, b := rows(free, `SELECT "code", "what" FROM "Rates" ORDER BY "code"`), rows(taken, `SELECT "code", "what" FROM "fado_rates$" ORDER BY "code"`); len(a.Rows) != 2 || len(b.Rows) != 2 {
		t.Errorf("the table under its second name: %v and %v", a.Rows, b.Rows)
	}
	// Each view of Fado_entry begins as the engine's names do, and the
	// class's own does not.
	rows(taken, `SELECT * FROM "Fado_entry$"`)
	rows(taken, `SELECT * FROM "Fado_entry_history$"`)
	_, err := taken.SQL(ctx, `SELECT * FROM "fado_ledger"`, nil, As(olga))
	if err == nil || !strings.Contains(err.Error(), `fado_ledger is read as "fado_ledger$"`) {
		t.Errorf("a statement over the first name is to be refused, and the refusal is to say the second: %v", err)
	}
	if _, err := free.SQL(ctx, `SELECT * FROM "events"`, nil, As(olga)); err == nil || strings.Contains(err.Error(), "is read as") {
		t.Errorf("a database with no second name says none: %v", err)
	}

	// No view of the database stands under the engine's beginning, and
	// the engine's own tables do.
	db, err := sql.Open("sqlite", takenPath)
	if err == nil && testPath == nil {
		defer db.Close()
		var under int
		if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'view' AND lower(name) LIKE 'fado\_%' ESCAPE '\' AND name NOT LIKE '%$'`).Scan(&under); err != nil || under != 0 {
			t.Errorf("%d views stand under the engine's beginning without the mark: %v", under, err)
		}
	}

	// A new definition under the beginning is refused, in a database that
	// holds some and in one that holds none; the next version of a held
	// one is taken.
	for _, s := range []*Store{free, taken} {
		_, err := s.DefineClass(ctx, []byte(`{"name": "fado_new", "variables": {"what": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]},
			"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`), As(olga))
		if err == nil || !strings.Contains(err.Error(), model.CodeReservedName) {
			t.Errorf("a new class fado_new is to be refused with reserved_name: %v", err)
		}
		_, err = s.DefineClass(ctx, []byte(`{"name": "FADO", "variables": {"what": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]},
			"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`), As(olga))
		if err == nil || !strings.Contains(err.Error(), model.CodeReservedName) {
			t.Errorf("a new class FADO is to be refused with reserved_name: %v", err)
		}
		_, err = s.DefineTable(ctx, []byte(`{"name": "Fado_New", "columns": {"code": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}`), As(olga))
		if err == nil || !strings.Contains(err.Error(), model.CodeReservedName) {
			t.Errorf("a new table Fado_New is to be refused with reserved_name: %v", err)
		}
		if _, err := s.DefineTable(ctx, []byte(`{"name": "fado", "columns": {"code": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}`), As(olga)); err != nil {
			t.Errorf("a table named fado has one view, under its own name, and is taken: %v", err)
		}
	}
	next := strings.Replace(secondTaken.in(secondClass), `"code":   {"type": "text"},`, `"code":   {"type": "text"}, "note": {"type": "text"},`, 1)
	if _, err := taken.DefineClass(ctx, []byte(next), As(olga)); err != nil {
		t.Fatalf("the next version of a class the database holds under the beginning: %v", err)
	}
	if _, err := free.DefineClass(ctx, []byte(strings.Replace(secondFree.in(secondClass), `"code":   {"type": "text"},`, `"code":   {"type": "text"}, "note": {"type": "text"},`, 1)), As(olga)); err != nil {
		t.Fatal(err)
	}
	if _, err := taken.DefineTable(ctx, []byte(`{"name": "fado_rates", "columns": {"code": "text", "what": "text", "more": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}`), As(olga)); err != nil {
		t.Fatalf("the next version of a table the database holds under the beginning: %v", err)
	}
	if _, err := free.DefineTable(ctx, []byte(`{"name": "Rates", "columns": {"code": "text", "what": "text", "more": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}`), As(olga)); err != nil {
		t.Fatal(err)
	}
	both("set", `{"class": "NAME", "id": "L-2", "values": {"note": "after the next version"}}`)
	asks()
	rows(taken, `SELECT "note" FROM "fado_ledger$" WHERE "id" = 'L-2'`)
	rows(taken, `SELECT "more" FROM "fado_rates$"`)

	// Closed and opened again, it answers the same, and nothing moved.
	if err := taken.Close(); err != nil {
		t.Fatal(err)
	}
	taken = open(takenPath)
	asks()
	rows(taken, `SELECT * FROM "fado_ledger_lines$"`)
}

// Every table and every index the engine adds is named fado_ and a
// word (ADR-0152): that beginning is the engine's, so a table added in
// a later release meets no class and no table of a database. The ones
// the engine had before the rule are listed here, and the list is
// closed: a statement that makes a table or an index under another
// name fails this test, and its maker gives it the beginning.
func TestEveryTableTheEngineAddsBeginsFado(t *testing.T) {
	before := map[string]bool{
		// The tables of the engine before its names began fado_.
		"action_versions": true, "actions": true, "apps": true, "blobs": true, "class_versions": true, "classes": true,
		"definitions": true, "event_docs": true, "events": true, "inlet_versions": true, "inlets": true, "metadata": true,
		"outbox": true, "schema_version": true, "schemas": true, "tables_registry": true, "words": true, "words_versions": true,
		// And their indexes.
		"events_business_date": true, "events_class_doc": true, "events_command_key": true, "events_rowid": true,
		"outbox_doc": true, "outbox_due": true, "outbox_outcome": true,
	}
	made := regexp.MustCompile(`(?i)^\s*CREATE\s+(?:UNIQUE\s+)?(TABLE|INDEX)\s+(?:IF\s+NOT\s+EXISTS\s+)?"?([A-Za-z0-9_$]+)"?`)
	seen := map[string]bool{}
	tables := 0
	for _, list := range [][]string{engineTables(), postgresSetup, postgresEngineTriggers, postgresEngineIndexes, postgresGuardDDL()} {
		for _, stmt := range list {
			m := made.FindStringSubmatch(stmt)
			if m == nil {
				continue
			}
			name := m[2]
			seen[strings.ToLower(name)] = true
			if strings.EqualFold(m[1], "TABLE") {
				tables++
			}
			if !model.EnginesName(name) && !before[strings.ToLower(name)] {
				t.Errorf("the engine makes the %s %s: a table or an index the engine adds is named %s and a word (ADR-0152)", strings.ToLower(m[1]), name, model.EngineBeginning)
			}
		}
	}
	// The list holds what is there and no more, so that it does not
	// become a way around the rule.
	for name := range before {
		if !seen[name] {
			t.Errorf("%s is listed as a table or an index the engine had before the rule, and the engine makes none of that name", name)
		}
	}
	if tables < 50 {
		t.Fatalf("only %d tables of the engine's were read: the statements that make them are not where this test looks", tables)
	}
	// Each of the old names that this database has is refused to a new
	// class, by the model's list or by the store's look at the names.
	s, _ := openStore(t, Options{})
	defer s.Close()
	ctx := context.Background()
	dan := Principal{ID: "dan", System: []string{GroupDesigners}}
	for name := range before {
		var n int
		if err := s.writer.QueryRowContext(ctx, "SELECT count(*) FROM "+s.be.objects()+" WHERE name = ?", name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			continue // an index this store does not make
		}
		_, err := s.DefineClass(ctx, []byte(`{"name": "`+name+`", "variables": {"a": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]},
			"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`), As(dan))
		if err == nil || (!strings.Contains(err.Error(), model.CodeReservedName) && !strings.Contains(err.Error(), CodeDuplicate)) {
			t.Errorf("a new class named %s, as a table or an index of the engine's, is to be refused: %v", name, err)
		}
	}
}
