package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
)

// The wall of a free class (ADR-0142, item 4): a class written to see
// what its reader may not read, played as readers who may not.

const (
	// Everybody reads a document of Pay. Accounting alone reads the
	// salary; the bonus is everybody's while the document is open, and
	// accounting's once it is closed.
	wallPay = `{"name": "Pay", "app": "Finance",
 "variables": {
   "who":    {"type": "text"},
   "dept":   {"type": "text"},
   "salary": {"type": "number"},
   "bonus":  {"type": "number"}
 },
 "states": {"initial": "open", "list": ["open", "closed"]},
 "transitions": [{"name": "close", "from": "open", "to": "closed"}],
 "access": {"read": "INGROUP(\"everyone\")", "create": "INGROUP(\"accounting\")", "update": "INGROUP(\"accounting\")", "delete": "FALSE"},
 "rights": {
   "*":      {"salary": {"read": ["accounting"]}, "bonus": {"read": ["accounting"]}},
   "open":   {"salary": {"read": ["accounting"]}, "bonus": {"read": "INGROUP(\"everyone\")"}}
 }}`

	wallRates = `{"name": "Rates", "app": "Finance", "columns": {"code": "text", "rate": "number"}, "key": ["code"],
 "access": {"read": "INGROUP(\"accounting\")", "write": "INGROUP(\"accounting\")"}}`

	// Peek is a free class written to see past its reader.
	wallPeek = `{"name": "Peek", "app": "Finance", "free": true,
 "variables": {
   "name":      {"type": "text"},
   "debits":    {"mode": "live", "formula": "LOOKUP(Posting, SUM(amount), side = \"debit\")"},
   "lines":     {"mode": "live", "formula": "LOOKUP(Posting, COUNT(id), side <> \"\")"},
   "salaries":  {"mode": "live", "formula": "LOOKUP(Pay, SUM(salary), who <> \"\")"},
   "over":      {"mode": "live", "formula": "LOOKUP(Pay, COUNT(id), salary > 10000)"},
   "top":       {"mode": "live", "formula": "LOOKUP(Pay, MAX(salary), who <> \"\")"},
   "first_over": {"mode": "live", "formula": "LOOKUP(Pay, who, salary > 10000)"},
   "who_over":  {"mode": "live", "formula": "QUERY(Pay, {who}, salary > 10000)"},
   "by_pay":    {"mode": "live", "formula": "QUERY(Pay, {who}, who <> \"\", {salary})"},
   "everybody": {"mode": "live", "formula": "QUERY(Pay, {who}, who <> \"\", {who})"},
   "shown":     {"mode": "live", "formula": "QUERY(Pay, {who, salary}, who <> \"\", {who})"},
   "by_dept":   {"mode": "live", "formula": "QUERY(Pay, {dept, SUM(salary)}, who <> \"\", {dept})"},
   "heads":     {"mode": "live", "formula": "QUERY(Pay, {dept, COUNT(id)}, who <> \"\", {dept})"},
   "bonuses":   {"mode": "live", "formula": "LOOKUP(Pay, SUM(bonus), who <> \"\")"},
   "big_bonus": {"mode": "live", "formula": "QUERY(Pay, {who}, bonus > 150, {who})"},
   "bonus_by_dept": {"mode": "live", "formula": "QUERY(Pay, {dept, SUM(bonus)}, who <> \"\", {dept})"},
   "rate":      {"mode": "live", "formula": "LOOKUP(Rates, rate, code = \"EUR\")"},
   "rates":     {"mode": "live", "formula": "QUERY(Rates, {code, rate}, code <> \"\", {code})"}
 },
 "states": {"initial": "kept", "list": ["kept"]},
 "access": {"read": "INGROUP(\"everyone\")", "create": "INGROUP(\"controlling\")", "update": "FALSE", "delete": "FALSE"}}`
)

func openWall(t *testing.T) (*Store, context.Context) {
	t.Helper()
	s, ctx, _ := openFree(t)
	for _, def := range []string{wallPay} {
		if _, err := s.DefineClass(ctx, []byte(def), As(freeDan)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DefineTable(ctx, []byte(wallRates), As(freeDan)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportRows(ctx, "Rates", []Values{{"code": "EUR", "rate": 4.3}}, As(freeEwa)); err != nil {
		t.Fatal(err)
	}
	for id, v := range map[string]Values{
		"P-1": {"who": "Piotr", "dept": "A", "salary": 5000.0, "bonus": 100.0},
		"P-2": {"who": "Marta", "dept": "A", "salary": 12000.0, "bonus": 200.0},
		"P-3": {"who": "Adam", "dept": "B", "salary": 20000.0, "bonus": 400.0},
	} {
		if _, err := s.Create(ctx, "Pay", v, As(freeEwa), WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Transition(ctx, "Pay", "P-3", "close", nil, As(freeEwa)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(wallPeek), As(freeAnn)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Peek", Values{"name": "a look"}, As(freeAnn), WithID("look")); err != nil {
		t.Fatal(err)
	}
	return s, ctx
}

// wallSaid says what a live read answered, in one line.
func wallSaid(v *LiveValue, err error) string {
	if err != nil {
		return "refused " + code(err)
	}
	if !v.List {
		return fmt.Sprint(v.Value)
	}
	var rows []string
	for _, r := range v.Rows {
		var cells []string
		keys := make([]string, 0, len(r.Values))
		for k := range r.Values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			cells = append(cells, fmt.Sprintf("%s=%v", k, r.Values[k]))
		}
		rows = append(rows, strings.Join(cells, ","))
	}
	return "[" + strings.Join(rows, " | ") + "]"
}

// Ann is in controlling: she reads the ledger lines, and no salary. Bob
// is in purchasing: he reads neither. Ewa is in accounting and reads
// both. Each asks the same page.
func TestFreeWall_ALiveQuestionIsAnsweredForItsReader(t *testing.T) {
	s, ctx := openWall(t)
	const refused = "refused forbidden"
	for _, c := range []struct {
		what, variable string
		ann, bob, ewa  string
	}{
		// A class the reader may not read: nothing of it.
		{"a total over documents the reader may not read", "debits", "400.00 PLN", "<nil>", "400.00 PLN"},
		{"a count of documents the reader may not read", "lines", "4", "0", "4"},
		// A value the reader may read in no state: blank in a lookup,
		// whether it is added up, compared or picked.
		{"a total of a hidden value", "salaries", "<nil>", "<nil>", "37000"},
		{"a count by a hidden value", "over", "<nil>", "<nil>", "2"},
		{"the largest hidden value", "top", "<nil>", "<nil>", "20000"},
		{"the first document by a hidden value", "first_over", "<nil>", "<nil>", "Marta"},
		// In a list, a condition, a sort and a total over it are refused.
		{"a list by a hidden value", "who_over", refused, refused, "[who=Marta | who=Adam]"},
		{"a list sorted by a hidden value", "by_pay", refused, refused, "[who=Piotr | who=Marta | who=Adam]"},
		{"totals of a hidden value", "by_dept", refused, refused, "[dept=A,sum_salary=17000 | dept=B,sum_salary=20000]"},
		// What the reader may read is answered: the documents, and how
		// many they are.
		{"a list of what everybody reads", "everybody", "[who=Adam | who=Marta | who=Piotr]", "[who=Adam | who=Marta | who=Piotr]", "[who=Adam | who=Marta | who=Piotr]"},
		{"a hidden column of a list", "shown", "[who=Adam | who=Marta | who=Piotr]", "[who=Adam | who=Marta | who=Piotr]",
			"[salary=20000,who=Adam | salary=12000,who=Marta | salary=5000,who=Piotr]"},
		{"how many documents, by group", "heads", "[count_id=2,dept=A | count_id=1,dept=B]", "[count_id=2,dept=A | count_id=1,dept=B]", "[count_id=2,dept=A | count_id=1,dept=B]"},
		// A value the reader may read in some states counts only in the
		// documents where they may read it: Adam's document is closed.
		{"a total of a value hidden in some states", "bonuses", "300", "300", "700"},
		{"a list by a value hidden in some states", "big_bonus", "[who=Marta]", "[who=Marta]", "[who=Adam | who=Marta]"},
		{"totals of a value hidden in some states", "bonus_by_dept", "[dept=A,sum_bonus=300]", "[dept=A,sum_bonus=300]", "[dept=A,sum_bonus=300 | dept=B,sum_bonus=400]"},
		// A table whose read line does not let the reader through.
		{"a value of a table", "rate", refused, refused, "4.3"},
		{"the rows of a table", "rates", refused, refused, "[code=EUR,rate=4.3]"},
	} {
		for i, p := range []Principal{freeAnn, freeBob, freeEwa} {
			want := []string{c.ann, c.bob, c.ewa}[i]
			if got := wallSaid(s.Live(ctx, "Peek", "look", c.variable, As(p))); got != want {
				t.Errorf("%s, asked by %s: %s; want %s", c.what, p.ID, got, want)
			}
		}
	}

	// The reader's own condition and order on a list are held to the
	// same (ADR-0105).
	for _, read := range []LiveRead{
		{Class: "Peek", ID: "look", Variable: "everybody", Where: "salary > 10000"},
		{Class: "Peek", ID: "look", Variable: "everybody", Order: []string{"-salary"}},
	} {
		if got := wallSaid(s.LivePage(ctx, read, As(freeAnn))); got != refused {
			t.Errorf("Ann narrows a list by the salary (%s %v): %s; want %s", read.Where, read.Order, got, refused)
		}
	}

	// Nothing of it is kept: the document holds what was typed.
	doc, err := s.Get(ctx, "Peek", "look", As(freeBob))
	if err != nil || len(doc.Values) != 1 || doc.Values["name"] != "a look" {
		t.Errorf("what the document of the page holds: %s, %v", flat(doc), err)
	}
}

// Where a figure comes from is answered for its reader too (ADR-0099):
// the parts they may read, and no other.
func TestFreeWall_WhereAFigureComesFrom(t *testing.T) {
	s, ctx := openWall(t)
	parts := func(variable string, p Principal) (string, error) {
		l, err := s.Lineage(ctx, "Peek", "look", variable, LineageAsk{}, As(p))
		if err != nil {
			return "", err
		}
		var ids []string
		for _, look := range l.Lookups {
			for _, part := range look.Parts {
				ids = append(ids, fmt.Sprintf("%s=%v", part.ID, part.Value))
			}
		}
		sort.Strings(ids)
		return strings.Join(ids, " "), nil
	}
	for _, c := range []struct {
		variable string
		who      Principal
		want     string
	}{
		{"salaries", freeAnn, ""},
		{"salaries", freeEwa, "P-1=5000 P-2=12000 P-3=20000"},
		{"over", freeAnn, ""},
		{"debits", freeBob, ""},
		{"debits", freeAnn, "P-1=100.00 PLN P-2=250.00 PLN P-3=50.00 PLN"},
		{"bonuses", freeAnn, "P-1=100 P-2=200"},
		{"bonuses", freeEwa, "P-1=100 P-2=200 P-3=400"},
	} {
		if got, err := parts(c.variable, c.who); err != nil || got != c.want {
			t.Errorf("the parts of %s, asked by %s: %q, %v; want %q", c.variable, c.who.ID, got, err, c.want)
		}
	}
	if _, err := parts("who_over", freeAnn); code(err) != CodeForbidden {
		t.Errorf("Ann asks where a list by the salary comes from: %v; want forbidden", err)
	}
}

// A free class without states keeps no document (ADR-0040): it is asked
// on values given with the call (ADR-0135), and answers its reader.
func TestFreeWall_AClassWithoutStates(t *testing.T) {
	s, ctx := openWall(t)
	const calc = `{"name": "PayOf", "app": "Finance", "free": true,
 "variables": {
   "dept":   {"type": "text"},
   "sum":    {"mode": "live", "formula": "LOOKUP(Pay, SUM(salary), dept = THIS.dept)"},
   "heads":  {"mode": "live", "formula": "LOOKUP(Pay, COUNT(id), dept = THIS.dept)"},
   "debits": {"mode": "live", "formula": "LOOKUP(Posting, SUM(amount), side = \"debit\")"}
 },
 "access": {"read": "INGROUP(\"everyone\")", "create": "INGROUP(\"everyone\")"}}`
	if _, err := s.DefineClass(ctx, []byte(calc), As(freeAnn)); err != nil {
		t.Fatalf("a free class without states: %v", err)
	}
	for _, c := range []struct{ variable, ann, bob, ewa string }{
		{"sum", "<nil>", "<nil>", "17000"},
		{"heads", "2", "2", "2"},
		{"debits", "400.00 PLN", "<nil>", "400.00 PLN"},
	} {
		for i, p := range []Principal{freeAnn, freeBob, freeEwa} {
			want := []string{c.ann, c.bob, c.ewa}[i]
			if got := wallSaid(s.LivePage(ctx, LiveRead{Class: "PayOf", Variable: c.variable, Values: Values{"dept": "A"}}, As(p))); got != want {
				t.Errorf("%s of a class without states, asked by %s: %s; want %s", c.variable, p.ID, got, want)
			}
		}
	}
}

// What the wall is for. The same questions, kept, are answered with the
// engine's eyes: a designer's class may hold them, and whoever reads its
// document reads what they found. A free class may not hold them.
func TestFreeWall_TheSameQuestionsKept(t *testing.T) {
	s, ctx := openWall(t)
	kept := func(free string) string {
		return `{"name": "Kept", "app": "Finance",` + free + `
 "variables": {
   "name":     {"type": "text"},
   "debits":   {"type": "money(2)", "formula": "LOOKUP(Posting, SUM(amount), side = \"debit\")", "mode": "triggered", "on": ["refresh"]},
   "salaries": {"type": "number", "formula": "LOOKUP(Pay, SUM(salary), who <> \"\")", "mode": "triggered", "on": ["refresh"]},
   "over":     {"type": "number", "formula": "LOOKUP(Pay, COUNT(id), salary > 10000)", "mode": "triggered", "on": ["refresh"]}
 },
 "states": {"initial": "kept", "list": ["kept"]},
 "access": {"read": "INGROUP(\"everyone\")", "create": "INGROUP(\"everyone\")", "update": "INGROUP(\"everyone\")", "delete": "FALSE"}}`
	}
	// Ann may not define it as a free class.
	if _, err := s.DefineClass(ctx, []byte(kept(` "free": true,`)), As(freeAnn)); err == nil {
		t.Fatal("a free class that keeps what it looked up was defined")
	}
	// A designer may, and then Bob reads the ledger and the salaries.
	if _, err := s.DefineClass(ctx, []byte(kept("")), As(freeDan)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Kept", Values{"name": "a look"}, As(freeBob), WithID("look")); err != nil {
		t.Fatal(err)
	}
	doc, err := s.Refresh(ctx, "Kept", "look", nil, As(freeBob))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Values["debits"] != "400.00 PLN" || doc.Values["salaries"] != 37000.0 || doc.Values["over"] != 2.0 {
		t.Errorf("what a kept question answers Bob: %s", flat(doc.Values))
	}
}
