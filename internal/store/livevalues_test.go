package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The classes of these tests: a project and an expense, which are
// documents, and a desk, which has no states and keeps none.
var givenDefs = []string{
	`{"name": "Project", "title": "name", "variables": {"name": {"type": "text"}, "open_to": {"type": "text"}},
	  "states": {"initial": "on", "list": ["on"]}, "access": {"read": "ISBLANK(open_to) OR open_to = USER()", "create": "TRUE"}}`,
	`{"name": "Expense", "title": "number", "variables": {"number": {"type": "text"}, "amount": {"type": "money(2)"},
	  "spent_on": {"type": "date"}, "project": {"type": "ref", "class": "Project"}, "about": {"type": "ref", "class": "Desk"}},
	  "states": {"initial": "draft", "list": ["draft", "paid"], "final": ["paid"]},
	  "access": {"read": "CREATEDBY() = USER() OR INGROUP(\"finance\")", "create": "TRUE"}}`,
	`{"name": "Desk", "variables": {
	  "month": {"type": "date", "default": "DATE(YEAR(TODAY()), MONTH(TODAY()), 1)"},
	  "currency": {"type": "text", "default": "\"PLN\"", "values": ["PLN", "EUR"]},
	  "project": {"type": "ref", "class": "Project"},
	  "must": {"type": "text", "required": true},
	  "secret": {"type": "text"},
	  "until": {"formula": "ADDMONTHS(month, 1)"},
	  "broken": {"type": "number", "formula": "1 / IF(currency = \"EUR\", 0, 1)"},
	  "picks": {"type": "array<text>"},
	  "merger": {"type": "text", "default": "LOOKUP(Project, open_to, name = \"Merger\")"},
	  "base": {"type": "number", "formula": "LOOKUP(Rates, rate, currency = THIS.currency)"},
	  "expenses": {"mode": "live", "formula": "QUERY(Expense, {number, spent_on}, spent_on >= THIS.month AND spent_on < THIS.until AND (ISBLANK(THIS.project) OR project = THIS.project), {-spent_on})"},
	  "sums": {"mode": "live", "formula": "QUERY(Expense, {state, COUNT(id), SUM(amount)}, spent_on >= THIS.month AND spent_on < THIS.until, {state})"},
	  "rates": {"mode": "live", "formula": "QUERY(Rates, {currency, rate}, currency = THIS.currency)"},
	  "how_many": {"type": "number", "mode": "live", "formula": "COUNT(expenses)"},
	  "rate": {"type": "number", "mode": "live", "formula": "LOOKUP(Rates, rate, currency = THIS.currency)"},
	  "picked": {"type": "number", "mode": "live", "formula": "COUNT(picks)"},
	  "me": {"type": "text", "mode": "live", "formula": "CREATEDBY() & \"/\" & USER() & \"/\" & IF(ISBLANK(ID()), \"no id\", ID())"},
	  "of_me": {"mode": "live", "formula": "QUERY(Expense, {number}, about = REF())"},
	  "divided": {"type": "number", "mode": "live", "formula": "broken + 1"},
	  "whose": {"type": "text", "mode": "live", "formula": "IF(ISBLANK(merger), \"nobody's\", merger)"},
	  "twice": {"type": "number", "mode": "live", "formula": "base * 2"},
	  "hidden": {"type": "text", "mode": "live", "formula": "secret & \"!\""}},
	  "rights": {"*": {"hidden": {"read": ["finance"]}}},
	  "access": {"read": "ISBLANK(secret) OR secret = USER()", "create": "FALSE", "update": "FALSE", "delete": "FALSE"}}`,
}

func openGiven(t *testing.T) (*Store, context.Context, func(variable string, who Principal, v Values, more ...Option) (*LiveValue, error)) {
	t.Helper()
	cl := &clock{now: time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)}
	s, _ := openStore(t, Options{Now: cl.Now})
	ctx := context.Background()
	if _, err := s.DefineTable(ctx, []byte(`{"name": "Rates", "key": ["currency"], "columns": {"currency": {"type": "text"}, "rate": {"type": "number"}}, "access": {"read": "NOT(USER() = \"piotr\")", "write": "TRUE"}}`), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportRows(ctx, "Rates", []Values{{"currency": "PLN", "rate": 1}, {"currency": "EUR", "rate": 4.25}}, asSetup); err != nil {
		t.Fatal(err)
	}
	set := make([][]byte, len(givenDefs))
	for i, def := range givenDefs {
		set[i] = []byte(def)
	}
	if _, err := s.DefineClasses(ctx, set, asSetup); err != nil {
		t.Fatal(err)
	}
	for _, d := range []struct {
		class, id string
		v         Values
		who       Principal
	}{
		{"Project", "P1", Values{"name": "Warehouse"}, givenAnn},
		{"Project", "P2", Values{"name": "Merger", "open_to": "ewa"}, givenEwa},
		{"Expense", "1", Values{"number": "E-1", "amount": "10.00 PLN", "spent_on": "2026-12-03", "project": "Project:P1"}, givenAnn},
		{"Expense", "2", Values{"number": "E-2", "amount": "20.00 PLN", "spent_on": "2026-12-05"}, givenAnn},
		{"Expense", "3", Values{"number": "E-3", "amount": "30.00 PLN", "spent_on": "2026-11-05"}, givenAnn},
		{"Expense", "4", Values{"number": "E-4", "amount": "40.00 PLN", "spent_on": "2026-12-07"}, givenEwa},
	} {
		if _, err := s.Create(ctx, d.class, d.v, As(d.who), WithID(d.id)); err != nil {
			t.Fatal(err)
		}
	}
	return s, ctx, func(variable string, who Principal, v Values, more ...Option) (*LiveValue, error) {
		return s.LivePage(ctx, LiveRead{Class: "Desk", Variable: variable, Values: v}, append([]Option{As(who)}, more...)...)
	}
}

var (
	givenAnn   = Principal{ID: "ann", Kind: ActorPerson}
	givenEwa   = Principal{ID: "ewa", Kind: ActorPerson, Groups: []string{"finance"}}
	givenPiotr = Principal{ID: "piotr", Kind: ActorPerson}
	givenRoot  = Principal{ID: "root", Kind: ActorPerson, System: []string{GroupContentAdministrators}}
)

// A class without states is read on the values given: the defaults of
// those left out, the computed ones worked out, each reader with their
// own documents, and nothing made of it (ADR-0135, items 7 to 9).
func TestLive_OnValues(t *testing.T) {
	s, ctx, read := openGiven(t)
	text := func(v *LiveValue, err error) string {
		if err != nil {
			return err.Error()
		}
		if !v.List {
			return fmt.Sprint(v.Value)
		}
		out := []string{}
		for _, r := range v.Rows {
			line := []string{}
			for _, c := range v.Columns {
				line = append(line, fmt.Sprint(r.Values[c.Name]))
			}
			out = append(out, strings.Join(line, " "))
		}
		return strings.Join(out, ", ")
	}
	var before, after int64
	events := `SELECT count(*) FROM "events"`
	if err := s.db.QueryRowContext(ctx, events).Scan(&before); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		variable string
		who      Principal
		v        Values
		want     string
	}{
		{"expenses", givenAnn, nil, "E-2 2026-12-05, E-1 2026-12-03"},
		{"expenses", givenEwa, Values{}, "E-4 2026-12-07, E-2 2026-12-05, E-1 2026-12-03"},
		{"expenses", givenAnn, Values{"month": "2026-11-01"}, "E-3 2026-11-05"},
		{"expenses", givenAnn, Values{"project": "Project:P1"}, "E-1 2026-12-03"},
		// The class written in another case is the same document.
		{"expenses", givenAnn, Values{"Project": "project:P1"}, "E-1 2026-12-03"},
		// A value given as blank is blank, and takes no default.
		{"expenses", givenAnn, Values{"month": nil}, ""},
		{"sums", givenEwa, nil, "draft 3 70.00 PLN"},
		{"rates", givenAnn, Values{"currency": "EUR"}, "EUR 4.25"},
		{"rate", givenAnn, Values{"currency": "EUR"}, "4.25"},
		{"rate", givenAnn, nil, "1"},
		{"how_many", givenAnn, nil, "2"},
		{"how_many", givenAnn, Values{"month": "2026-11-01"}, "1"},
		{"how_many", givenPiotr, nil, "0"},
		{"picked", givenAnn, Values{"picks": []any{"a", "b", "c"}}, "3"},
		{"picked", givenAnn, nil, "0"},
		{"me", givenAnn, nil, "ann/ann/no id"},
		// Values that no document holds have no pointer: REF() is blank,
		// and equal to a blank as any blank is.
		{"of_me", givenAnn, nil, "E-1, E-2, E-3"},
		// What a default and a computed variable look up, they look up with
		// the eyes of the reader: the project is open to ewa alone.
		{"whose", givenEwa, nil, "ewa"},
		{"whose", givenAnn, nil, "nobody's"},
		{"twice", givenAnn, Values{"currency": "EUR"}, "8.5"},
		{"hidden", givenEwa, Values{"secret": "ewa"}, "ewa!"},
		// A computed variable that fails is refused where it is read, and
		// stands in nobody's way elsewhere.
		{"how_many", givenAnn, Values{"currency": "EUR"}, "2"},
	} {
		if got := text(read(tc.variable, tc.who, tc.v)); got != tc.want {
			t.Errorf("%s reads %s on %v: %s; want %s", tc.who.ID, tc.variable, tc.v, got, tc.want)
		}
	}
	// The page, the order and a condition of the reader's own.
	v, err := s.LivePage(ctx, LiveRead{Class: "Desk", Variable: "expenses", Where: `spent_on > DATE(2026, 12, 1)`, Order: []string{"spent_on"}, Limit: 1, Fields: []string{"number"}}, As(givenAnn))
	if got := text(v, err); got != "E-1" || !v.More {
		t.Errorf("a page of the list on values is %s", got)
	}
	if out, _ := json.Marshal(v); string(out) != `{"columns":[{"name":"number","type":"text"}],"rows":[{"id":"1","number":"E-1"}],"more":true}` {
		t.Errorf("on the wire it is %s", out)
	}
	if err := s.db.QueryRowContext(ctx, events).Scan(&after); err != nil || after != before {
		t.Errorf("%d events before the reads and %d after, %v; a read writes none", before, after, err)
	}
}

// Whoever may not read is refused, and so are values a create would
// refuse.
func TestLive_OnValuesRefused(t *testing.T) {
	s, ctx, read := openGiven(t)
	for _, tc := range []struct {
		variable string
		who      Principal
		v        Values
		want     string
	}{
		{"expenses", givenAnn, Values{"secret": "ewa"}, CodeForbidden},
		{"hidden", givenAnn, nil, CodeForbidden},
		{"rate", givenPiotr, nil, CodeForbidden},
		{"rates", givenPiotr, nil, CodeForbidden},
		{"twice", givenPiotr, nil, CodeForbidden},
		{"expenses", givenAnn, Values{"currency": "USD"}, CodeNotInValues},
		{"expenses", givenAnn, Values{"month": "soon"}, CodeBadValue},
		{"expenses", givenAnn, Values{"weeks": 1}, CodeUnknownVariable},
		{"expenses", givenAnn, Values{"until": "2026-12-31"}, CodeReadOnly},
		{"expenses", givenAnn, Values{"expenses": "x"}, CodeReadOnly},
		// A pointer names a document the caller may read; one that is
		// hidden is answered as one that is not there.
		{"expenses", givenAnn, Values{"project": "Project:P9"}, CodeUnknownDocument},
		{"expenses", givenAnn, Values{"project": "Project:P2"}, CodeUnknownDocument},
		{"until", givenAnn, nil, CodeNotAllowed},
		{"nothing", givenAnn, nil, CodeUnknownVariable},
		{"divided", givenAnn, Values{"currency": "EUR"}, "div_by_zero"},
	} {
		if _, err := read(tc.variable, tc.who, tc.v); code(err) != tc.want {
			t.Errorf("%s reads %s on %v: %v; want %s", tc.who.ID, tc.variable, tc.v, err, tc.want)
		}
	}
	if _, err := read("expenses", givenEwa, Values{"project": "Project:P2"}); err != nil {
		t.Errorf("ewa may read the project: %v", err)
	}
	// A class says by its states what it is read on.
	for _, r := range []LiveRead{
		{Class: "Desk", ID: "d", Variable: "expenses"},
		{Class: "Expense", Variable: "number"},
	} {
		if _, err := s.LivePage(ctx, r, As(givenAnn)); code(err) != CodeNotAllowed {
			t.Errorf("%+v: %v; want not_allowed", r, err)
		}
	}
}

// A content administrator passes the rules of such a class with a reason,
// which the log of reads keeps (ADR-0067).
func TestLive_OnValuesPastTheRule(t *testing.T) {
	s, ctx, read := openGiven(t)
	secret := Values{"secret": "ewa"}
	if _, err := read("me", givenRoot, secret); code(err) != CodeReasonRequired {
		t.Errorf("without a reason: %v", err)
	}
	if v, err := read("hidden", givenRoot, secret, Reason("Ewa asked for help")); err != nil || v.Value != "ewa!" {
		t.Errorf("with a reason: %+v, %v", v, err)
	}
	reads, err := s.Reads(ctx, ReadsFilter{}, As(Principal{ID: "audit", Kind: ActorPerson, System: []string{GroupAdministrators}}))
	if err != nil || len(reads) != 1 {
		t.Fatalf("the log of reads: %+v, %v", reads, err)
	}
	if r := reads[0]; r.Command != "live" || r.Class != "Desk" || len(r.Documents) != 0 || strings.Join(r.Rules, " ") != "/access/read /rights/*/hidden/read" {
		t.Errorf("the entry is %+v", r)
	}
}

// The read waits for no commit: it is answered while the writer is taken.
func TestLive_OnValuesBesideTheWriter(t *testing.T) {
	s, _, read := openGiven(t)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, variable := range []string{"expenses", "how_many", "rate"} {
		done := make(chan error, 1)
		go func() { _, err := read(variable, givenAnn, Values{"project": "Project:P1"}); done <- err }()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("%s: %v", variable, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s waits for the writer", variable)
		}
	}
}
