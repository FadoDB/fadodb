package store

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/MojoHand70/fadodb/internal/query"
)

// A reader's own condition on a list (ADR-0105): the command live takes
// a where, as query does. The list then has the rows that meet its own
// condition and the reader's, and the page, the order and "more" are of
// those rows.

// whereInvoice is the invoice of the lists with a margin that sales may
// read while an invoice is a draft, and finance always.
var whereInvoice = strings.Replace(listInvoice,
	`"rights": {"*": {"margin": {"read": ["finance"], "write": ["finance", "sales"]}}}`,
	`"rights": {"draft": {"margin": {"read": ["finance", "sales"], "write": ["finance", "sales"]}},
            "*": {"margin": {"read": ["finance"], "write": ["finance", "sales"]}}}`, 1)

// asked reads the invoices of ORD-17 with a condition of the reader's.
func asked(t *testing.T, s *Store, who Principal, r LiveRead) (*LiveValue, error) {
	t.Helper()
	r.Class, r.ID, r.Variable = "Order", "ORD-17", "invoices"
	return s.LivePage(context.Background(), r, As(who))
}

func TestLiveWhere_NarrowsTheList(t *testing.T) {
	s, _ := openList(t)
	for _, tc := range []struct {
		name  string
		who   Principal
		where string
		want  string
	}{
		{"by an amount", liveEwa, `net > 100`, "FV-1 FV-2"},
		{"by a text", liveEwa, `number <> "FV-2"`, "FV-1 FV-3"},
		{"by a variable the list does not show", liveEwa, `owner = "piotr"`, "FV-3"},
		{"by the state, as a column and as the function", liveEwa, `state = "draft" AND STATE() = "draft"`, "FV-1 FV-2 FV-3"},
		{"by the id", liveEwa, `ID() = "FV-3"`, "FV-3"},
		{"by the reader", liveEwa, `owner = USER()`, ""},
		{"by what no row meets", liveEwa, `net > 100000`, ""},
		{"by nothing: blanks are no condition", liveEwa, `   `, "FV-1 FV-2 FV-3"},
		// Each reader still gets what the read rule of the source gives
		// them, and of those the rows that meet the condition.
		{"Jan, of his own", liveJan, `net > 100`, "FV-1 FV-2"},
		{"Piotr, of his own", livePiotr, `net > 100`, ""},
		{"Piotr, whatever he asks", livePiotr, `owner = "jan" OR TRUE`, "FV-3"},
	} {
		v, err := asked(t, s, tc.who, LiveRead{Where: tc.where})
		if err != nil || !v.List || ids(v) != tc.want || v.More {
			t.Errorf("%s: %q, more %v, %v; want %q", tc.name, ids(v), v != nil && v.More, err, tc.want)
		}
	}
	// The page is of the rows the condition leaves: the order, the
	// limit, the offset, the columns, and whether rows follow.
	v, err := asked(t, s, liveEwa, LiveRead{Where: `net > 50`, Limit: 2})
	if err != nil || ids(v) != "FV-1 FV-2" || !v.More {
		t.Errorf("the first two of three: %q, %v, %v; want FV-1 FV-2 and more", ids(v), v, err)
	}
	v, err = asked(t, s, liveEwa, LiveRead{Where: `net > 50`, Limit: 2, Offset: 2})
	if err != nil || ids(v) != "FV-3" || v.More {
		t.Errorf("the rest of three: %q, %v, %v; want FV-3 and no more", ids(v), v, err)
	}
	v, err = asked(t, s, liveEwa, LiveRead{Where: `net > 100`, Limit: 2})
	if err != nil || ids(v) != "FV-1 FV-2" || v.More {
		t.Errorf("exactly the two the condition leaves: %q, %v, %v; want no more", ids(v), v, err)
	}
	v, err = asked(t, s, liveEwa, LiveRead{Where: `net < 1000`, Order: []string{"-number"}, Fields: []string{"number"}})
	if text, _ := json.Marshal(v); err != nil || string(text) != `{"columns":[{"name":"number","type":"text","label":"Number"}],"rows":[{"id":"FV-3","number":"FV-3"},{"id":"FV-2","number":"FV-2"}],"more":false}` {
		t.Errorf("a condition with an order and a column: %s, %v", text, err)
	}
}

// The reader's condition narrows the list and never widens it: a
// document the list's own condition leaves out is in no answer.
func TestLiveWhere_NeverWidensTheList(t *testing.T) {
	s, _ := openList(t)
	for _, tc := range []struct{ where, want string }{
		{`TRUE`, "FV-1 FV-2 FV-3"},
		{`number = "FV-4"`, ""},
		{`number = "FV-4" OR TRUE`, "FV-1 FV-2 FV-3"},
		{`order = REF("Order", "ORD-18")`, ""},
		{`order = REF("Order", "ORD-18") OR order = REF("Order", "ORD-17")`, "FV-1 FV-2 FV-3"},
		{`NOT (order = REF("Order", "ORD-17"))`, ""},
	} {
		if v, err := asked(t, s, liveEwa, LiveRead{Where: tc.where}); err != nil || ids(v) != tc.want {
			t.Errorf("where %s: %q, %v; want %q", tc.where, ids(v), err, tc.want)
		}
	}
}

// The list with a condition is the question a person would write to the
// source with both conditions in its where: the same documents for the
// same reader, by the read rule and by the read right of each variable
// the condition names in the state of each document.
func TestLiveWhere_IsTheQueryWithBothConditions(t *testing.T) {
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	if _, err := s.DefineClasses(ctx, [][]byte{[]byte(listOrder), []byte(whereInvoice)}, asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Order", Values{"number": "ORD-17"}, As(liveJan), WithID("ORD-17")); err != nil {
		t.Fatal(err)
	}
	for _, inv := range []struct {
		id, net, margin string
		who             Principal
	}{{"FV-1", "1000.00 PLN", "100.00 PLN", liveJan}, {"FV-2", "250.00 PLN", "25.00 PLN", liveJan}, {"FV-3", "70.00 PLN", "7.00 PLN", livePiotr}, {"FV-4", "5.00 PLN", "0.00 PLN", liveJan}} {
		if _, err := s.Create(ctx, "Invoice", Values{"number": inv.id, "order": "Order:ORD-17", "net": inv.net, "margin": inv.margin}, As(inv.who), WithID(inv.id)); err != nil {
			t.Fatal(err)
		}
	}
	// FV-2 goes to review, where sales no longer reads its margin.
	if _, err := s.Transition(ctx, "Invoice", "FV-2", "file", nil, As(liveJan)); err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{`margin > 1`, `margin > 1 OR net > 0`, `net > 60`, `state = "review"`, `margin = MONEY(0, "PLN")`, `owner = "jan" AND margin < 50`} {
		for _, who := range []Principal{liveJan, livePiotr, liveEwa} {
			v, err := asked(t, s, who, LiveRead{Where: where})
			docs, qerr := s.Query(ctx, Filter{Class: "Invoice", Where: `(order = REF("Order", "ORD-17")) AND (` + where + `)`, Order: []string{"number"}}, As(who))
			var want []string
			for _, d := range docs {
				want = append(want, d.ID)
			}
			if (err == nil) != (qerr == nil) || err != nil && code(err) != code(qerr) || err == nil && ids(v) != strings.Join(want, " ") {
				t.Errorf("%s asks where %s: the list answers %q, %v; the query %q, %v", who.ID, where, ids(v), err, strings.Join(want, " "), qerr)
			}
		}
	}
	// What that is, so that two wrong answers that agree are not taken
	// for right: Jan reads the margin of his drafts alone.
	if v, err := asked(t, s, liveJan, LiveRead{Where: `margin > 1`}); err != nil || ids(v) != "FV-1" {
		t.Errorf("Jan asks for the invoices with a margin: %q, %v; want FV-1, his draft", ids(v), err)
	}
	if v, err := asked(t, s, liveEwa, LiveRead{Where: `margin > 1`}); err != nil || ids(v) != "FV-1 FV-2 FV-3" {
		t.Errorf("Ewa asks for the invoices with a margin: %q, %v; want the three", ids(v), err)
	}
}

// A variable the reader may read in no state refuses the condition, as
// it refuses the where of a query.
func TestLiveWhere_AVariableTheReaderMayNotRead(t *testing.T) {
	s, ctx := openList(t)
	_, err := asked(t, s, liveJan, LiveRead{Where: `margin > 0`})
	_, qerr := s.Query(ctx, Filter{Class: "Invoice", Where: `margin > 0`}, As(liveJan))
	e, _ := err.(*Error)
	q, _ := qerr.(*Error)
	if e == nil || q == nil || e.Code != CodeForbidden || e.Variable != "margin" || e.Code != q.Code || e.Variable != q.Variable || e.Message != q.Message {
		t.Errorf("Jan asks by the margin: %v; the query says %v; want forbidden about margin from both", err, qerr)
	}
	// A content administrator reads past the rights with a reason.
	if v, err := asked(t, s, liveEwa, LiveRead{Where: `margin > 0`}); err != nil || ids(v) != "FV-1 FV-2 FV-3" {
		t.Errorf("Ewa asks by the margin: %q, %v", ids(v), err)
	}
	r := LiveRead{Class: "Order", ID: "ORD-17", Variable: "invoices", Where: `margin > 0`}
	if v, err := s.LivePage(ctx, r, As(liveRoot), Reason("audit of November")); err != nil || ids(v) != "FV-1 FV-2 FV-3" {
		t.Errorf("a content administrator with a reason asks by the margin: %q, %v", ids(v), err)
	}
}

// A condition that is wrong is refused as the where of a query is: the
// same code, the same place and the same words. It is the reader's
// text, so it reads nothing of the document the list belongs to.
func TestLiveWhere_Refused(t *testing.T) {
	s, ctx := openList(t)
	if _, err := s.DefineTable(ctx, []byte(`{"name": "rates", "columns": {"code": "text", "rate": "number"}, "key": ["code"]}`), asSetup); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, where, code, says string
		pos                     int
	}{
		{"a name the source has not", `nothing = 1`, CodeBadFormula, "unknown variable nothing", 0},
		{"a formula cut short", `number = `, CodeBadFormula, "unexpected end of formula", 9},
		{"what is no condition", `number`, CodeBadFormula, "the filter must be a condition, got text", -1},
		{"a variable of the document the list belongs to", `THIS.customer = "Globex"`, CodeBadFormula, "THIS.customer is only valid inside LOOKUP and QUERY", 0},
		{"REF() as the order: here it is the invoice of the row", `order = REF()`, CodeBadFormula, "order points at Order, and this document is an Invoice", 6},
		{"a lookup", `LOOKUP(rates, rate, code = "PLN") > 0`, CodeNotAllowed, "a filter may use pure and context functions only", -1},
		{"a function of a state", `DAYSIN("draft") > 0`, CodeNotAllowed, "a filter may not call a function of a state", -1},
	} {
		_, err := asked(t, s, liveEwa, LiveRead{Where: tc.where})
		_, qerr := s.Query(ctx, Filter{Class: "Invoice", Where: tc.where}, As(liveEwa))
		e, _ := err.(*Error)
		q, _ := qerr.(*Error)
		if e == nil || e.Code != tc.code || e.Variable != "where" || e.Pos != tc.pos || !strings.Contains(e.Message, tc.says) {
			t.Errorf("%s: %+v; want %s at where, position %d, %q", tc.name, err, tc.code, tc.pos, tc.says)
			continue
		}
		if q == nil || q.Code != e.Code || q.Variable != e.Variable || q.Pos != e.Pos || q.Message != e.Message || q.Hint != e.Hint {
			t.Errorf("%s: the list says %+v and the query %+v; want the same refusal", tc.name, e, qerr)
		}
	}
	// REF() with nothing in it is the pointer to the document of the
	// row, as in the where of a query, and never the order.
	if v, err := asked(t, s, liveEwa, LiveRead{Where: `REF() = REF("Invoice", "FV-1")`}); err != nil || ids(v) != "FV-1" {
		t.Errorf("REF() in a reader's condition: %q, %v; want FV-1, the row it points at", ids(v), err)
	}
	// One value has no rows to narrow.
	if _, err := s.DefineClass(ctx, []byte(liveInvoice2), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Memo", Values{"number": "M-1"}, As(liveJan), WithID("M-1")); err != nil {
		t.Fatal(err)
	}
	_, err := s.LivePage(ctx, LiveRead{Class: "Memo", ID: "M-1", Variable: "mine", Where: `number = "M-1"`}, As(liveJan))
	if e, _ := err.(*Error); e == nil || e.Code != CodeNotAllowed || e.Variable != "mine" || !strings.Contains(e.Message, "mine is one value and no list, so it has no where, order, limit, offset or fields") {
		t.Errorf("a condition on a single value: %v; want not_allowed about mine", err)
	}
}

// The condition is the reader's text and is kept nowhere: it is bound
// each time it is asked, against the source as it then is. So it works
// after the database is opened again, reads a variable the source
// gained since the list was defined, and is refused for one the source
// has not.
func TestLiveWhere_AcrossAReopenAndANewSource(t *testing.T) {
	s, ctx := openList(t)
	path := s.path
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	if v, err := asked(t, s, liveEwa, LiveRead{Where: `net > 100`}); err != nil || ids(v) != "FV-1 FV-2" {
		t.Fatalf("after a reopen: %q, %v; want FV-1 FV-2", ids(v), err)
	}
	if _, err := asked(t, s, liveEwa, LiveRead{Where: `note = "late"`}); code(err) != CodeBadFormula {
		t.Errorf("a variable the source has not yet: %v; want %s", err, CodeBadFormula)
	}
	// The invoice gains a note, under the list.
	noted := strings.Replace(listInvoice, `"owner":  {"type": "text", "default": "USER()"}`, `"owner":  {"type": "text", "default": "USER()"}, "note": {"type": "text"}`, 1)
	if _, err := s.DefineClass(ctx, []byte(noted), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set(ctx, "Invoice", "FV-2", Values{"note": "late"}, As(liveJan)); err != nil {
		t.Fatal(err)
	}
	if v, err := asked(t, s, liveEwa, LiveRead{Where: `note = "late"`}); err != nil || ids(v) != "FV-2" {
		t.Errorf("by a variable the source gained: %q, %v; want FV-2", ids(v), err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path, Options{}); err != nil {
		t.Fatal(err)
	}
	if v, err := asked(t, s, liveEwa, LiveRead{Where: `note = "late" OR net > 500`}); err != nil || ids(v) != "FV-1 FV-2" {
		t.Errorf("after the source changed and a reopen: %q, %v; want FV-1 FV-2", ids(v), err)
	}
	// And loses it again, once no invoice holds a note: the condition
	// is refused, the list is not.
	if _, err := s.Set(ctx, "Invoice", "FV-2", Values{"note": nil}, As(liveJan)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(listInvoice), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := asked(t, s, liveEwa, LiveRead{Where: `note = "late"`}); code(err) != CodeBadFormula {
		t.Errorf("a variable the source lost: %v; want %s", err, CodeBadFormula)
	}
	if v, err := asked(t, s, liveEwa, LiveRead{}); err != nil || ids(v) != "FV-1 FV-2 FV-3" {
		t.Errorf("the list itself after its source lost a variable: %q, %v", ids(v), err)
	}
}

// A list that points at its document is asked through the index of the
// pointer, whatever the reader's condition compares (ADR-0075, item
// 10): the declared comparison leads, and the reader's is asked of the
// documents it finds. A list that points at nothing leaves the choice
// between its own index and the reader's to a look into each.
func TestLiveWhere_TheListsIndexLeads(t *testing.T) {
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	indexed := strings.Replace(listInvoice, `"owner":  {"type": "text", "default": "USER()"}`, `"owner":  {"type": "text", "default": "USER()"}, "customer": {"type": "text", "index": true}`, 1)
	orders := strings.Replace(listOrder, `"invoices": {`, `"drafts": {"mode": "live", "formula": "QUERY(Invoice, {number}, order = REF() AND state = \"draft\", {number})"},
   "waiting": {"mode": "live", "formula": "QUERY(Invoice, {number}, state = \"draft\", {number})"},
   "invoices": {`, 1)
	if _, err := s.DefineClasses(ctx, [][]byte{[]byte(orders), []byte(indexed)}, asSetup); err != nil {
		t.Fatal(err)
	}
	for _, o := range []string{"ORD-17", "ORD-18"} {
		if _, err := s.Create(ctx, "Order", Values{"number": o}, As(liveJan), WithID(o)); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 50; i++ {
		order, customer := "Order:ORD-17", "Globex"
		if i%10 == 9 {
			order, customer = "Order:ORD-18", "Initech"
		}
		id := "FV-" + string(rune('0'+i/10)) + string(rune('0'+i%10))
		if _, err := s.Create(ctx, "Invoice", Values{"number": id, "order": order, "customer": customer}, As(liveJan), WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Transition(ctx, "Invoice", "FV-07", "file", nil, As(liveJan)); err != nil {
		t.Fatal(err)
	}
	c, _ := s.class("Order")
	src, _ := s.class("Invoice")
	o := options{principal: liveEwa}
	plan := func(list, where string) *query.Plan {
		t.Helper()
		_, on, _, err := s.liveOn(ctx, c, c.byName[strings.ToUpper(list)], "ORD-17", o, nil)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := s.compileOn(Filter{Class: "Invoice", Where: where}, on, src.cls, s.sources(), caller(o, src))
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	led := plan("invoices", `customer = "Globex" AND state = "draft"`)
	if !led.Asked || !led.Served || len(led.Fits) != 0 {
		t.Errorf("the plan of a list with a reader's condition: asked %v, served %v, %d fits; want asked, served, and no index to choose", led.Asked, led.Served, len(led.Fits))
	}
	detail := planOf(t, s.db, `SELECT "id" FROM "Invoice" WHERE `+led.Where, append(append([]any{}, led.Args...), s.contextArgs(o)...)...)
	if !strings.Contains(detail, "doc_Invoice_order") || strings.Contains(detail, "SCAN") {
		t.Errorf("the invoices of one order, narrowed by their customer, are not read through the index on order:\n%s\n%s", detail, led.Where)
	}
	// Without a reader's condition the plan is what it was.
	if plain := plan("invoices", ""); plain.Asked {
		t.Error("the plan of a list alone says it carries a reader's condition")
	}
	// A list that points at nothing: its own index, the state's, and
	// the one the reader's condition compares are both looked into.
	if either := plan("waiting", `customer = "Initech"`); len(either.Fits) != 2 {
		t.Errorf("a list by its state with a reader's condition by an indexed variable has %d indexes to choose from; want 2", len(either.Fits))
	}
	// Whichever way the question is asked, each condition keeps its own
	// values: the list's, and the reader's beside them.
	for _, tc := range []struct{ list, where, want string }{
		{"drafts", `number = "FV-08"`, "FV-08"},
		{"drafts", `number = "FV-07"`, ""}, // in review, and so no draft
		{"drafts", `customer = "Globex" AND number >= "FV-45"`, "FV-45 FV-46 FV-47 FV-48"},
		{"drafts", `customer = "Initech"`, ""}, // Initech's are of ORD-18
		{"waiting", `customer = "Initech"`, "FV-09 FV-19 FV-29 FV-39 FV-49"},
		{"waiting", `customer = "Globex" AND number < "FV-03"`, "FV-00 FV-01 FV-02"},
		{"waiting", `customer = "Nobody"`, ""},
		{"invoices", `state = "review" AND customer = "Globex"`, "FV-07"},
	} {
		v, err := s.LivePage(ctx, LiveRead{Class: "Order", ID: "ORD-17", Variable: tc.list, Where: tc.where}, As(liveEwa))
		if err != nil || ids(v) != tc.want {
			t.Errorf("%s where %s: %q, %v; want %q", tc.list, tc.where, ids(v), err, tc.want)
		}
	}
}

// A list of totals counts the documents the reader's condition leaves
// (ADR-0105): the condition is asked of the documents, before they are
// grouped. A condition on a total itself is not built.
func TestLiveWhere_Totals(t *testing.T) {
	s, ctx, _ := openTotals(t)
	read := func(who Principal, r LiveRead) (string, error) {
		t.Helper()
		r.Class, r.ID = "Books", "acme"
		v, err := s.LivePage(ctx, r, As(who))
		if err != nil {
			return "", err
		}
		return lines(t, v), nil
	}
	for _, tc := range []struct {
		name string
		who  Principal
		r    LiveRead
		want string
	}{
		{"the invoices over an amount, by customer", liveEwa, LiveRead{Variable: "by_customer", Where: `net > 100`},
			`{"customer":"Globex","count_id":2,"sum_net":"1250.00 PLN"}` + "\n" + `{"customer":"Hooli","count_id":1,"sum_net":"400.00 PLN"}`},
		{"a group left out whole", liveEwa, LiveRead{Variable: "by_customer", Where: `customer <> "Globex"`},
			`{"customer":"Hooli","count_id":1,"sum_net":"400.00 PLN"}` + "\n" + `{"customer":"Initech","count_id":1,"sum_net":"5.00 PLN"}`},
		{"by a variable the list does not name", liveEwa, LiveRead{Variable: "by_customer", Where: `units > 1`},
			`{"customer":"Globex","count_id":1,"sum_net":"1000.00 PLN"}` + "\n" + `{"customer":"Hooli","count_id":1,"sum_net":"400.00 PLN"}` + "\n" + `{"customer":"Initech","count_id":1,"sum_net":"5.00 PLN"}`},
		{"for a reader who reads his own", liveJan, LiveRead{Variable: "by_customer", Where: `net > 100`},
			`{"customer":"Globex","count_id":2,"sum_net":"1250.00 PLN"}`},
		{"beside the list's own condition, which reads the document", liveEwa, LiveRead{Variable: "by_state", Where: `net < 1000`},
			`{"state":"draft","customer":"Globex","count_id":2}`},
		{"the page of the lines the condition leaves", liveEwa, LiveRead{Variable: "by_customer", Where: `net > 4`, Order: []string{"-sum_net"}, Limit: 1, Offset: 1},
			`{"customer":"Hooli","count_id":1,"sum_net":"400.00 PLN"}`},
		{"what no invoice meets: no line", liveEwa, LiveRead{Variable: "by_customer", Where: `net > 100000`}, ``},
		{"one line over all that is left", liveEwa, LiveRead{Variable: "whole", Where: `customer = "Globex"`},
			`{"count_id":3,"sum_net":"1320.00 PLN","min_net":"70.00 PLN","max_net":"1000.00 PLN","average_units":2,"countunique_customer":1,"max_units":4}`},
	} {
		if got, err := read(tc.who, tc.r); err != nil || got != tc.want {
			t.Errorf("%s:\n%s, %v\nwant\n%s", tc.name, got, err, tc.want)
		}
	}
	// More lines follow, of the lines the condition leaves.
	v, err := s.LivePage(ctx, LiveRead{Class: "Books", ID: "acme", Variable: "by_customer", Where: `net > 100`, Limit: 1}, As(liveEwa))
	if err != nil || len(v.Rows) != 1 || !v.More {
		t.Errorf("the first of two lines: %v, %v; want one line and more", v, err)
	}
	// The condition is of the documents: it names no total, and a
	// variable its reader may not read refuses it. A function written
	// in it runs over the one document, as in the where of a query:
	// SUM(net) is the net amount of that invoice.
	if got, err := read(liveEwa, LiveRead{Variable: "by_customer", Where: `SUM(net) > 100`}); err != nil ||
		got != `{"customer":"Globex","count_id":2,"sum_net":"1250.00 PLN"}`+"\n"+`{"customer":"Hooli","count_id":1,"sum_net":"400.00 PLN"}` {
		t.Errorf("SUM(net) > 100 as a reader's condition: %s, %v; want the lines of net > 100", got, err)
	}
	for _, tc := range []struct {
		name  string
		who   Principal
		where string
		code  string
	}{
		{"a total by its name", liveEwa, `sum_net > 100`, CodeBadFormula},
		{"a variable sales may not read", liveJan, `margin > 0`, CodeForbidden},
		{"a variable of the document the list belongs to", liveEwa, `customer = THIS.customer`, CodeBadFormula},
	} {
		if _, err := read(tc.who, LiveRead{Variable: "by_customer", Where: tc.where}); code(err) != tc.code {
			t.Errorf("%s: %v; want %s", tc.name, err, tc.code)
		}
	}
}

// A list over a table takes a reader's condition over the columns of
// the table (ADR-0105).
func TestLiveWhere_Table(t *testing.T) {
	s, ctx := openTableList(t)
	read := func(who Principal, r LiveRead) (*LiveValue, error) {
		t.Helper()
		r.Class, r.ID, r.Variable = "Quote", "Q-1", "prices"
		return s.LivePage(ctx, r, As(who))
	}
	skus := func(v *LiveValue) string {
		var out []string
		for _, r := range v.Rows {
			if r.ID != "" {
				t.Errorf("a row of a table has the id %s", r.ID)
			}
			out = append(out, r.Values["sku"].(string))
		}
		return strings.Join(out, " ")
	}
	for _, tc := range []struct {
		name string
		r    LiveRead
		want string
		more bool
	}{
		{"by a price", LiveRead{Where: `price > 8`}, "A-2 A-1", false},
		{"by the key", LiveRead{Where: `sku <> "A-2"`}, "A-1 A-3", false},
		{"by a column the list does not show", LiveRead{Where: `band = "gold" AND price < 20`}, "A-1 A-3", false},
		{"never wider than the list: another band", LiveRead{Where: `band = "silver"`}, "", false},
		{"never wider than the list: whatever is asked", LiveRead{Where: `band = "silver" OR TRUE`}, "A-2 A-1 A-3", false},
		{"a page of what is left", LiveRead{Where: `price > 8`, Order: []string{"sku"}, Limit: 1}, "A-1", true},
		{"the next page of it", LiveRead{Where: `price > 8`, Order: []string{"sku"}, Limit: 1, Offset: 1}, "A-2", false},
		{"blanks are no condition", LiveRead{Where: `  `}, "A-2 A-1 A-3", false},
	} {
		v, err := read(tableSam, tc.r)
		if err != nil || skus(v) != tc.want || v.More != tc.more {
			t.Errorf("%s: %q, %v; want %q, more %v", tc.name, skus(v), err, tc.want, tc.more)
		}
	}
	for _, tc := range []struct {
		name, where, code, says string
	}{
		{"a column the table has not", `nothing = 1`, CodeBadFormula, "unknown variable nothing"},
		{"what is no condition", `sku`, CodeBadFormula, "the condition must be a condition, got text"},
		{"a formula cut short", `price > `, CodeBadFormula, "unexpected end of formula"},
		{"a variable of the document the list belongs to", `band = THIS.band`, CodeBadFormula, "THIS.band is only valid inside LOOKUP and QUERY"},
		{"a lookup", `LOOKUP(Prices, price, sku = "A-1") > price`, CodeNotAllowed, "looks nothing up"},
	} {
		_, err := read(tableSam, LiveRead{Where: tc.where})
		if e, _ := err.(*Error); e == nil || e.Code != tc.code || e.Variable != "where" || !strings.Contains(e.Message, tc.says) {
			t.Errorf("%s: %+v; want %s at where, %q", tc.name, err, tc.code, tc.says)
		}
	}
	// The read line of the table is asked first, as without a condition.
	if _, err := read(tableGus, LiveRead{Where: `price > 8`}); code(err) != CodeForbidden {
		t.Errorf("somebody the table does not let read: %v; want %s", err, CodeForbidden)
	}
}
