package fado_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
)

// The design skill's part "Choose the shape" points to one page for
// each shape a thing can take, each with a case of named people. These
// tests define what each page shows, as it stands, and play its table
// "What it does" step by step.

// shapePage reads one page of the design skill's shapes.
func shapePage(t *testing.T, name string) []byte {
	t.Helper()
	page, err := os.ReadFile(filepath.Join("..", "skills", "fadodb-design", "shapes", name))
	if err != nil {
		t.Fatal(err)
	}
	return bytes.ReplaceAll(page, []byte("\r\n"), []byte("\n"))
}

// shapeStory is a page's database and the people of its case.
type shapeStory struct {
	t   *testing.T
	ctx context.Context
	db  *fado.DB
}

// newShapeStory defines every app, table and class the page shows, in
// the order of the page, as a designer's agent, and checks the table
// "What it does" has the steps the test plays.
func newShapeStory(t *testing.T, page []byte, steps int) *shapeStory {
	t.Helper()
	clock := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	s := &shapeStory{t: t, ctx: context.Background(),
		db: notionDB(t, fado.Options{Now: func() time.Time { return clock }})}
	agent := fado.Principal{ID: "designer-agent", Kind: fado.ActorAgent, System: []string{fado.GroupDesigners}}
	defined := 0
	for _, m := range regexp.MustCompile("(?s)```json\n(.*?)\n```").FindAllSubmatch(page, -1) {
		block := m[1]
		command := map[string]string{"class": "define_class", "table": "define_table"}[kindOf(block)]
		if command == "" {
			var app struct{ Name, Label string }
			if json.Unmarshal(block, &app) != nil || app.Name == "" || app.Label == "" {
				t.Fatalf("the page shows a block that is no app, table or class: %.60s", block)
			}
			command = "define_app"
		}
		if _, err := s.db.Exec(s.ctx, agent, command, append(append([]byte(`{"definition":`), block...), '}')); err != nil {
			t.Fatalf("%s of %.50s... is refused: %v", command, block, err)
		}
		defined++
	}
	if defined == 0 {
		t.Fatal("the page shows nothing to define")
	}
	if got := len(rows(marked(t, page, "what it does"))); got != steps {
		t.Fatalf("the page's table has %d steps; the test plays %d", got, steps)
	}
	return s
}

// shapePerson is a person of the case, in the groups named.
func shapePerson(id string, groups ...string) fado.Principal {
	return fado.Principal{ID: id, Kind: fado.ActorPerson, Groups: groups}
}

// do sends a command and answers the code it was refused with, or "".
func (s *shapeStory) do(as fado.Principal, name, object string) string {
	s.t.Helper()
	_, err := s.db.Exec(s.ctx, as, name, []byte(object))
	return fado.ErrorCode(err)
}

// must sends a command that is to be taken.
func (s *shapeStory) must(as fado.Principal, name, object string) {
	s.t.Helper()
	if code := s.do(as, name, object); code != "" {
		_, err := s.db.Exec(s.ctx, as, name, []byte(object))
		s.t.Fatalf("%s: %s %s: refused, %s: %v", as.ID, name, object, code, err)
	}
}

// refused sends a command that is to be refused with the code.
func (s *shapeStory) refused(code string, as fado.Principal, name, object string) {
	s.t.Helper()
	if got := s.do(as, name, object); got != code {
		s.t.Errorf("%s: %s %s: answered %q, want %q", as.ID, name, object, got, code)
	}
}

// value reads one value of a document as the person reads it.
func (s *shapeStory) value(as fado.Principal, class, id, variable string) string {
	s.t.Helper()
	got, err := s.db.Exec(s.ctx, as, "get", []byte(`{"class":"`+class+`","id":"`+id+`"}`))
	if err != nil {
		s.t.Fatalf("%s reads %s %s: %v", as.ID, class, id, err)
	}
	var answer struct {
		Document struct {
			State  string                     `json:"state"`
			Values map[string]json.RawMessage `json:"values"`
		} `json:"document"`
	}
	if err := json.Unmarshal(got, &answer); err != nil {
		s.t.Fatal(err)
	}
	if variable == "state" {
		return answer.Document.State
	}
	raw := answer.Document.Values[variable]
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	return string(raw)
}

// tableRows answers the rows of a table as the person reads them.
func (s *shapeStory) tableRows(as fado.Principal, table string) []map[string]any {
	s.t.Helper()
	got, err := s.db.Exec(s.ctx, as, "table_rows", []byte(`{"table":"`+table+`"}`))
	if err != nil {
		s.t.Fatalf("%s reads %s: %v", as.ID, table, err)
	}
	var answer struct {
		Rows []map[string]any `json:"rows"`
	}
	if err := json.Unmarshal(got, &answer); err != nil {
		s.t.Fatal(err)
	}
	return answer.Rows
}

func TestShapeADecision(t *testing.T) {
	s := newShapeStory(t, shapePage(t, "a-decision.md"), 8)
	hr := shapePerson("hr-import", "hr")
	ann, bob, cecilia := shapePerson("ann"), shapePerson("bob"), shapePerson("cecilia")
	s.must(hr, "import_rows", `{"table":"People","rows":[`+
		`{"login":"ann","name":"Ann Nowak","manager":"bob"},`+
		`{"login":"bob","name":"Bob Lis","manager":"cecilia"},`+
		`{"login":"cecilia","name":"Cecilia Wolska","manager":"cecilia"}]}`)

	// 1. Ann creates PR-1; her manager is read from People.
	s.must(ann, "create", `{"class":"PurchaseRequest","id":"PR-1","values":{"what":"a laptop","amount":"2400.00 PLN"}}`)
	if got := s.value(ann, "PurchaseRequest", "PR-1", "approver"); got != "bob" {
		t.Errorf("the approver of PR-1 is %q", got)
	}
	// 2. She files it.
	s.must(ann, "transition", `{"class":"PurchaseRequest","id":"PR-1","transition":"file"}`)
	// 3. Ann may not approve her own request.
	s.refused("forbidden", ann, "transition", `{"class":"PurchaseRequest","id":"PR-1","transition":"approve"}`)
	// 4. A filed request changes no more.
	s.refused("forbidden", ann, "set", `{"class":"PurchaseRequest","id":"PR-1","values":{"amount":"3000.00 PLN"}}`)
	// 5. Cecilia is not Ann's manager: she does not even see it.
	s.refused("unknown_document", cecilia, "transition", `{"class":"PurchaseRequest","id":"PR-1","transition":"approve"}`)
	// 6. Bob approves.
	s.must(bob, "transition", `{"class":"PurchaseRequest","id":"PR-1","transition":"approve"}`)
	if got := s.value(ann, "PurchaseRequest", "PR-1", "state"); got != "approved" {
		t.Errorf("PR-1 after Bob approved: %q", got)
	}
	// 7. Bob's own request goes to Cecilia, and he cannot approve it.
	s.must(bob, "create", `{"class":"PurchaseRequest","id":"PR-2","values":{"what":"a monitor","amount":"900.00 PLN"}}`)
	s.must(bob, "transition", `{"class":"PurchaseRequest","id":"PR-2","transition":"file"}`)
	if got := s.value(bob, "PurchaseRequest", "PR-2", "approver"); got != "cecilia" {
		t.Errorf("the approver of PR-2 is %q", got)
	}
	s.refused("forbidden", bob, "transition", `{"class":"PurchaseRequest","id":"PR-2","transition":"approve"}`)
	// 8. Cecilia is her own manager in the data; four eyes still hold.
	s.must(cecilia, "create", `{"class":"PurchaseRequest","id":"PR-3","values":{"what":"a car","amount":"150000.00 PLN"}}`)
	s.must(cecilia, "transition", `{"class":"PurchaseRequest","id":"PR-3","transition":"file"}`)
	if got := s.value(cecilia, "PurchaseRequest", "PR-3", "approver"); got != "cecilia" {
		t.Errorf("the approver of PR-3 is %q", got)
	}
	s.refused("forbidden", cecilia, "transition", `{"class":"PurchaseRequest","id":"PR-3","transition":"approve"}`)
}

func TestShapeLines(t *testing.T) {
	s := newShapeStory(t, shapePage(t, "lines.md"), 6)
	ewa, bob := shapePerson("ewa"), shapePerson("bob")
	claim := func(transition string) string {
		return `{"class":"ExpenseClaim","id":"EC-1","transition":"` + transition + `"}`
	}
	// 1. The claim with no items.
	s.must(ewa, "create", `{"class":"ExpenseClaim","id":"EC-1","values":{"trip":"Kraków, the fair","approver":"bob"}}`)
	// 2. Filing it is refused.
	s.refused("guard_false", ewa, "transition", claim("file"))
	// 3. Three items, one of no amount.
	s.must(ewa, "set", `{"class":"ExpenseClaim","id":"EC-1","values":{"items":[`+
		`{"day":"2026-11-20","what":"taxi","amount":"85.00 PLN"},`+
		`{"day":"2026-11-20","what":"hotel","amount":"420.00 PLN"},`+
		`{"day":"2026-11-21","what":"dinner"}]}}`)
	if got := s.value(ewa, "ExpenseClaim", "EC-1", "total"); got != "505.00 PLN" {
		t.Errorf("the total with the dinner blank: %q", got)
	}
	// 4. An item of no amount keeps it back.
	s.refused("guard_false", ewa, "transition", claim("file"))
	// 5. The dinner gets its amount, and the claim goes.
	s.must(ewa, "set", `{"class":"ExpenseClaim","id":"EC-1","values":{"items":[`+
		`{"day":"2026-11-20","what":"taxi","amount":"85.00 PLN"},`+
		`{"day":"2026-11-20","what":"hotel","amount":"420.00 PLN"},`+
		`{"day":"2026-11-21","what":"dinner","amount":"140.00 PLN"}]}}`)
	s.must(ewa, "transition", claim("file"))
	if got := s.value(ewa, "ExpenseClaim", "EC-1", "total"); got != "645.00 PLN" {
		t.Errorf("the total filed: %q", got)
	}
	// 6. Bob approves the whole claim.
	s.must(bob, "transition", claim("approve"))
	if got := s.value(ewa, "ExpenseClaim", "EC-1", "state"); got != "approved" {
		t.Errorf("EC-1 after Bob: %q", got)
	}
}

func TestShapeChildren(t *testing.T) {
	page := shapePage(t, "children.md")
	s := newShapeStory(t, page, 7)
	kasia, piotr, marta := shapePerson("kasia", "sales"), shapePerson("piotr", "factory_poznan"), shapePerson("marta", "factory_lodz")
	line := func(id, transition string) string {
		return `{"class":"OrderLine","id":"` + id + `","transition":"` + transition + `"}`
	}
	deliver := `{"class":"Order","id":"ORD-1","transition":"deliver"}`

	// 1. The order and its two lines.
	s.must(kasia, "create", `{"class":"Order","id":"ORD-1","values":{"number":"ORD-1"}}`)
	s.must(kasia, "create", `{"class":"OrderLine","id":"L-1","values":{"order":"Order:ORD-1","product":"a table","factory":"factory_poznan"}}`)
	s.must(kasia, "create", `{"class":"OrderLine","id":"L-2","values":{"order":"Order:ORD-1","product":"a sofa","factory":"factory_lodz"}}`)
	// 2. and 3. Piotr neither sees nor moves Łódź's line.
	s.refused("unknown_document", piotr, "get", `{"class":"OrderLine","id":"L-2"}`)
	s.refused("unknown_document", piotr, "transition", line("L-2", "make"))
	// 4. He makes and ships his own.
	s.must(piotr, "transition", line("L-1", "make"))
	s.must(piotr, "transition", line("L-1", "ship"))
	// 5. Sales sees the sofa and cannot say it is made; the order waits.
	s.refused("forbidden", kasia, "transition", line("L-2", "make"))
	s.refused("guard_false", kasia, "transition", deliver)
	// 6. Marta makes and ships the sofa.
	s.must(marta, "transition", line("L-2", "make"))
	s.must(marta, "transition", line("L-2", "ship"))
	// 7. Now the order goes, and keeps its lines as they were.
	s.must(kasia, "transition", deliver)
	if got := s.value(kasia, "Order", "ORD-1", "state"); got != "delivered" {
		t.Errorf("ORD-1 after delivery: %q", got)
	}
	var kept []map[string]string
	if err := json.Unmarshal([]byte(s.value(kasia, "Order", "ORD-1", "shipped")), &kept); err != nil || len(kept) != 2 {
		t.Fatalf("the lines kept at delivery: %v, %v", kept, err)
	}
	for _, l := range kept {
		if l["state"] != "shipped" {
			t.Errorf("a line kept at delivery: %v", l)
		}
	}

	// What the page says is built is taken: a role of several classes,
	// of any, and of many documents.
	designer := fado.Principal{ID: "designer-agent", Kind: fado.ActorAgent, System: []string{fado.GroupDesigners}}
	for what, class := range map[string]string{
		"a pointer that names no class": `{"name":"Call","variables":{"of":{"type":"ref"},"note":{"type":"text"}},` + oneState +
			`,"access":{"read":"TRUE","create":"TRUE","update":"TRUE","delete":"FALSE"}}`,
		"a pointer that names a list of classes": `{"name":"Claim","variables":{"of":{"type":"ref","class":["Order","OrderLine"]},"note":{"type":"text"}},` + oneState +
			`,"access":{"read":"TRUE","create":"TRUE","update":"TRUE","delete":"FALSE"}}`,
		"many pointers that name their class": `{"name":"Visit","variables":{"of":{"type":"array<ref>","class":"Order"},"note":{"type":"text"}},` + oneState +
			`,"access":{"read":"TRUE","create":"TRUE","update":"TRUE","delete":"FALSE"}}`,
	} {
		if _, err := s.db.Exec(s.ctx, designer, "define_class", []byte(`{"definition":`+class+`}`)); err != nil {
			t.Errorf("%s is refused; the page says it is built: %v", what, err)
		}
	}
	s.must(kasia, "create", `{"class":"Visit","id":"V-1","values":{"of":["Order:ORD-1"],"note":"Fitting"}}`)
	s.must(kasia, "create", `{"class":"Claim","id":"C-1","values":{"of":"OrderLine:L-2","note":"Scratched"}}`)
	s.must(kasia, "create", `{"class":"Call","id":"K-1","values":{"of":"Claim:C-1","note":"Called back"}}`)
	s.refused("bad_value", kasia, "create", `{"class":"Visit","values":{"of":["OrderLine:L-1"]}}`)
	moveAll := `{"name":"Order2","variables":{"number":{"type":"text"}},` +
		`"states":{"initial":"open","list":["open","delivered"]},"transitions":[{"name":"deliver","from":"open","to":"delivered"}],` +
		`"rules":[{"on":"transition","name":"deliver","do":[{"action":"transition","class":"OrderLine","where":"state = \"made\"","name":"ship"}]}],` +
		`"access":{"read":"TRUE","create":"TRUE","update":"TRUE","delete":"FALSE"}}`
	if _, err := s.db.Exec(s.ctx, designer, "define_class", []byte(`{"definition":`+moveAll+`}`)); err != nil {
		t.Errorf("one move for all the children is refused; the page says it is built: %v", err)
	}
	if !strings.Contains(string(page), "## A role of several classes, or of many documents") {
		t.Error("the page lost its part on what is built")
	}

	looks := `{"name":"Order3","variables":{"number":{"type":"text"}},` +
		`"states":{"initial":"open","list":["open","delivered"]},"transitions":[{"name":"deliver","from":"open","to":"delivered",` +
		`"guard":"LOOKUP(OrderLine, COUNT(id), state <> \"shipped\") = 0"}],"access":{"read":"TRUE","create":"TRUE","update":"TRUE","delete":"FALSE"}}`
	if _, err := s.db.Exec(s.ctx, designer, "define_class", []byte(`{"definition":`+looks+`}`)); err != nil {
		t.Errorf("a guard looking at the children directly is refused; the page says it is built: %v", err)
	}

	// Children moving the parent: a crate is delivered by itself once
	// every line of it is shipped.
	for _, class := range []string{
		`{"name":"CrateLine","variables":{"crate":{"type":"ref","class":"Crate","required":true}},` +
			`"states":{"initial":"made","list":["made","shipped"]},"transitions":[{"name":"ship","from":"made","to":"shipped"}],` +
			`"access":{"read":"TRUE","create":"TRUE","update":"TRUE","delete":"FALSE"}}`,
		`{"name":"Crate","variables":{"number":{"type":"text"}},` +
			`"states":{"initial":"open","list":["open","delivered"]},"transitions":[{"name":"all_shipped","from":"open","to":"delivered",` +
			`"automatic":true,"guard":"LOOKUP(CrateLine, COUNT(id), crate = REF()) > 0 AND LOOKUP(CrateLine, COUNT(id), crate = REF() AND state <> \"shipped\") = 0"}],"access":{"read":"TRUE","create":"TRUE","update":"TRUE","delete":"FALSE"}}`,
	} {
		if _, err := s.db.Exec(s.ctx, designer, "define_class", []byte(`{"definition":`+class+`}`)); err != nil {
			t.Errorf("children moving the parent is refused; the page says it is built: %v", err)
		}
	}
}

func TestShapeATableADocumentWrites(t *testing.T) {
	s := newShapeStory(t, shapePage(t, "a-table-a-document-writes.md"), 5)
	ann, bob := shapePerson("ann"), shapePerson("bob", "managers")
	purchase := func(id, transition string) string {
		return `{"class":"Purchase","id":"` + id + `","transition":"` + transition + `"}`
	}
	drain := func() {
		t.Helper()
		if _, err := s.db.Drain(s.ctx, setup); err != nil {
			t.Fatal(err)
		}
	}
	// 1. Ann files P-1; nothing is committed yet.
	s.must(ann, "create", `{"class":"Purchase","id":"P-1","values":{"what":"a laptop","cost_centre":"IT","amount":"2400.00 PLN"}}`)
	s.must(ann, "transition", purchase("P-1", "file"))
	if got := s.value(ann, "Purchase", "P-1", "committed"); got != "" && got != "null" {
		t.Errorf("committed before any approval: %q", got)
	}
	// 2. Bob approves; the engine writes the row after the commit.
	s.must(bob, "transition", purchase("P-1", "approve"))
	drain()
	got := s.tableRows(ann, "Commitments")
	if len(got) != 1 || got[0]["purchase"] != "P-1" || got[0]["cost_centre"] != "IT" ||
		got[0]["amount"] != "2400.00 PLN" || got[0]["approved_by"] != "bob" {
		t.Errorf("Commitments after P-1: %v", got)
	}
	// 3. Ann may not write the table.
	s.refused("forbidden", ann, "import_rows", `{"table":"Commitments","rows":[{"purchase":"X","cost_centre":"IT","amount":"1.00 PLN"}]}`)
	// 4. P-2 shows what IT committed before it.
	s.must(ann, "create", `{"class":"Purchase","id":"P-2","values":{"what":"a monitor","cost_centre":"IT","amount":"900.00 PLN"}}`)
	s.must(ann, "transition", purchase("P-2", "file"))
	if got := s.value(bob, "Purchase", "P-2", "committed"); got != "2400.00 PLN" {
		t.Errorf("committed before P-2: %q", got)
	}
	// 5. Bob approves P-2.
	s.must(bob, "transition", purchase("P-2", "approve"))
	drain()
	got = s.tableRows(ann, "Commitments")
	if len(got) != 2 || got[1]["purchase"] != "P-2" || got[1]["amount"] != "900.00 PLN" {
		t.Errorf("Commitments after P-2: %v", got)
	}
}

func TestShapeAListPeopleKeep(t *testing.T) {
	s := newShapeStory(t, shapePage(t, "a-list-people-keep.md"), 7)
	ann, jan := shapePerson("ann", "sales"), shapePerson("jan", "sales")
	dan := fado.Principal{ID: "dan", Kind: fado.ActorPerson, System: []string{fado.GroupDesigners}}
	// 1. Defined by newShapeStory, the table in the app.
	got, err := s.db.Exec(s.ctx, dan, "get_table", []byte(`{"name":"TradeFairs"}`))
	if err != nil || !strings.Contains(string(got), `"app":"Sales"`) {
		t.Fatalf("the table as Dan reads it: %s, %v", got, err)
	}
	// 2. and 3. Ann adds two fairs, Jan a third.
	s.must(ann, "import_rows", `{"table":"TradeFairs","rows":[`+
		`{"fair":"Meble Poznań","city":"Poznań","starts":"2027-01-26","stand":"own","budget":"40000.00 PLN"},`+
		`{"fair":"Warsaw Home","city":"Warszawa","starts":"2027-09-15","stand":"shared","budget":"15000.00 PLN"}]}`)
	s.must(jan, "import_rows", `{"table":"TradeFairs","rows":[`+
		`{"fair":"Furniture Kraków","city":"Kraków","starts":"2027-05-11","stand":"none"}]}`)
	// 4. Dan is not in sales.
	s.refused("forbidden", dan, "import_rows", `{"table":"TradeFairs","rows":[{"fair":"Dan's fair"}]}`)
	// 5. Dan reads the three, in the order of the key.
	fairs := s.tableRows(dan, "TradeFairs")
	if len(fairs) != 3 || fairs[0]["fair"] != "Furniture Kraków" || fairs[2]["fair"] != "Warsaw Home" {
		t.Errorf("the fairs as Dan reads them: %v", fairs)
	}
	// 6. Jan removes the cancelled fair.
	s.must(jan, "delete_rows", `{"table":"TradeFairs","keys":[{"fair":"Warsaw Home"}]}`)
	if fairs := s.tableRows(dan, "TradeFairs"); len(fairs) != 2 {
		t.Errorf("the fairs after Jan removed one: %v", fairs)
	}
	// 7. A trip reads the list: one on it is filed, one gone is not.
	s.must(ann, "create", `{"class":"TravelRequest","id":"TR-1","values":{"fair":"Meble Poznań"}}`)
	s.must(ann, "transition", `{"class":"TravelRequest","id":"TR-1","transition":"file"}`)
	if got := s.value(ann, "TravelRequest", "TR-1", "starts"); got != "2027-01-26" {
		t.Errorf("the first day of the fair, read from the list: %q", got)
	}
	s.must(ann, "create", `{"class":"TravelRequest","id":"TR-2","values":{"fair":"Warsaw Home"}}`)
	s.refused("guard_false", ann, "transition", `{"class":"TravelRequest","id":"TR-2","transition":"file"}`)
}
