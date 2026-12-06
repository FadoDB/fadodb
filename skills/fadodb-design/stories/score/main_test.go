package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/fado"
)

var designer = fado.Principal{ID: "designer", Kind: fado.ActorService,
	System: []string{fado.GroupDesigners, fado.GroupAdministrators}}

// define makes a database of the blocks of a page, or of definitions
// given, as the design skill's tests define them.
func define(t *testing.T, blocks ...[]byte) built {
	t.Helper()
	ctx := context.Background()
	db, err := fado.Open(filepath.Join(t.TempDir(), "score.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, block := range blocks {
		var kind struct {
			Variables json.RawMessage `json:"variables"`
			Columns   json.RawMessage `json:"columns"`
		}
		json.Unmarshal(block, &kind)
		command := "define_app"
		switch {
		case kind.Variables != nil:
			command = "define_class"
		case kind.Columns != nil:
			command = "define_table"
		}
		if _, err := db.Exec(ctx, designer, command, append(append([]byte(`{"definition":`), block...), '}')); err != nil {
			t.Fatalf("%s %.60s: %v", command, block, err)
		}
	}
	b, err := read(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// shapeBlocks answers the definitions a page of the design skill's
// shapes shows, in its order.
func shapeBlocks(t *testing.T, page string) [][]byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "shapes", page))
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	for _, m := range regexp.MustCompile("(?s)```json\r?\n(.*?)\r?\n```").FindAllSubmatch(data, -1) {
		out = append(out, m[1])
	}
	return out
}

// The seed every story starts in.
func seeded(t *testing.T, blocks ...[]byte) built {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "seed.json"))
	if err != nil {
		t.Fatal(err)
	}
	var seed struct {
		Table json.RawMessage `json:"table"`
	}
	if err := json.Unmarshal(data, &seed); err != nil {
		t.Fatal(err)
	}
	return define(t, append([][]byte{seed.Table}, blocks...)...)
}

func holds(t *testing.T, b built, story int) {
	t.Helper()
	var out bytes.Buffer
	if !report(&out, b, story) {
		t.Errorf("story %d does not hold:\n%s", story, out.String())
	}
}

func fails(t *testing.T, b built, story int, check string) {
	t.Helper()
	for _, c := range b.expect(story) {
		if c.what == check {
			if c.holds {
				t.Errorf("story %d: %q holds; it should not (found %s)", story, check, c.found)
			}
			return
		}
	}
	t.Errorf("story %d has no check %q", story, check)
}

// Each page of the shapes passes the story of its shape.
func TestTheShapesPassTheirStories(t *testing.T) {
	holds(t, define(t, shapeBlocks(t, "a-decision.md")...), 1)
	holds(t, define(t, shapeBlocks(t, "children.md")...), 3)
	holds(t, define(t, shapeBlocks(t, "a-list-people-keep.md")...), 4)
	holds(t, define(t, shapeBlocks(t, "lines.md")...), 5)
	b := define(t, shapeBlocks(t, "a-table-a-document-writes.md")...)
	if len(b.classes) != 1 || !b.classes[0].writes("Commitments") {
		t.Errorf("the purchase is not seen writing Commitments")
	}
}

const access = `"access":{"read":"TRUE","create":"TRUE","update":"TRUE","delete":"FALSE"`

// What an agent built on the test server on 2026-12-02 fails, as the
// review of that day found by reading.
func TestWhatAgentsGotWrongFails(t *testing.T) {
	// A purchase whose manager is typed and whose approval anyone takes.
	b := seeded(t, []byte(`{"name":"PurchaseRequest","variables":{"what":{"type":"text"},"manager":{"type":"text"}},`+
		`"states":{"initial":"draft","list":["draft","filed","approved"]},"transitions":[`+
		`{"name":"file","from":"draft","to":"filed"},{"name":"approve","from":"filed","to":"approved"}],`+
		access+`,"transition":{"approve":"USERKIND() = \"person\""}}}`))
	fails(t, b, 1, "a decision with four eyes, its decider not typed")
	// Four eyes kept, and the approver still typed by whoever files.
	b = seeded(t, []byte(`{"name":"PurchaseRequest","variables":{"approver":{"type":"text"},"requester":{"type":"text","default":"USER()"}},`+
		`"states":{"initial":"draft","list":["draft","approved"]},"transitions":[{"name":"approve","from":"draft","to":"approved"}],`+
		access+`,"transition":{"approve":"approver = USER() AND requester <> USER()"}}}`))
	fails(t, b, 1, "a decision with four eyes, its decider not typed")
	// The approver set by a rule from Employees when the request is
	// filed is the engine's, not typed: a pilot of 2026-12-06 built it
	// so, and the story holds.
	b = seeded(t, []byte(`{"name":"PurchaseRequest","variables":{"approver":{"type":"text"},"requester":{"type":"text","default":"USER()"}},`+
		`"states":{"initial":"draft","list":["draft","filed","approved"]},"transitions":[`+
		`{"name":"file","from":"draft","to":"filed"},{"name":"approve","from":"filed","to":"approved"}],`+
		`"rules":[{"on":"transition","name":"file","do":[{"action":"set","values":{"approver":"LOOKUP(Employees, manager, login = THIS.requester)"}}]}],`+
		access+`,"transition":{"approve":"approver = USER() AND requester <> USER()"}}}`))
	holds(t, b, 1)
	// A call that points at an earlier call, with its visits as lines:
	// a pointer to its own class is no child (a run of 2026-12-06).
	b = seeded(t, []byte(`{"name":"ServiceCall","variables":{"previous_call":{"type":"ref","class":"ServiceCall"},`+
		`"visits":{"type":"rows","schema":{"day":"date","notes":"text"}}},`+
		`"states":{"initial":"open","list":["open","closed"]},"transitions":[{"name":"close","from":"open","to":"closed"}],`+
		access+`}}`))
	fails(t, b, 7, "a child that points at its parent with a ref")
	// A leave request with the employee typed, and a list of its own.
	b = seeded(t,
		[]byte(`{"name":"Staff","columns":{"login":"text"},"key":["login"],"access":{"read":"TRUE","write":"TRUE"}}`),
		[]byte(`{"name":"LeaveRequest","variables":{"employee":{"type":"text"},"first_day":{"type":"date"}},`+
			`"states":{"initial":"draft","list":["draft","approved"]},"transitions":[{"name":"approve","from":"draft","to":"approved"}],`+access+`}}`))
	fails(t, b, 2, "a decision that reads Employees")
	fails(t, b, 2, "no second list of employees")
	// An order with no lines at all.
	b = seeded(t, []byte(`{"name":"Order","variables":{"customer":{"type":"text"}},`+
		`"states":{"initial":"open","list":["open","delivered"]},"transitions":[{"name":"deliver","from":"open","to":"delivered"}],`+access+`}}`))
	fails(t, b, 3, "a child that points at its parent with a ref")
	// The fairs drawn as a class whose states are a status.
	b = seeded(t, []byte(`{"name":"TradeFair","variables":{"city":{"type":"text"}},`+
		`"states":{"initial":"planned","list":["planned","booked"]},"transitions":[{"name":"book","from":"planned","to":"booked"}],`+access+`}}`))
	fails(t, b, 4, "a table of the fairs")
	fails(t, b, 4, "no class with states for the fairs")
	var out bytes.Buffer
	report(&out, b, 0)
	if !strings.Contains(out.String(), "| classes whose states nobody decides on | 1 of 1 |") {
		t.Errorf("the status drawn as states is not counted:\n%s", out.String())
	}
	// The same, its move open to everybody by name.
	b = seeded(t, []byte(`{"name":"TradeFair","variables":{"city":{"type":"text"}},`+
		`"states":{"initial":"planned","list":["planned","booked"]},"transitions":[{"name":"book","from":"planned","to":"booked"}],`+
		access+`,"transition":{"book":"INGROUP(\"everyone\")"}}}`))
	out.Reset()
	report(&out, b, 0)
	if !strings.Contains(out.String(), "| classes whose states nobody decides on | 1 of 1 |") {
		t.Errorf("a move open to everyone by name is not counted as nobody deciding:\n%s", out.String())
	}
	// A claim with one amount and no items.
	b = seeded(t, []byte(`{"name":"ExpenseClaim","variables":{"amount":{"type":"money","scale":2}},`+
		`"states":{"initial":"draft","list":["draft","approved"]},"transitions":[{"name":"approve","from":"draft","to":"approved"}],`+access+`}}`))
	fails(t, b, 5, "lines on the claim, with a total over them")
	// A contract whose end nobody takes.
	b = seeded(t, []byte(`{"name":"Contract","variables":{"ends":{"type":"date"}},`+
		`"states":{"initial":"active","list":["active","ended"]},"transitions":[{"name":"end","from":"active","to":"ended"}],`+access+`}}`))
	fails(t, b, 6, "a named transition that fires at a time")
	// A service call with one visit date overwritten each round.
	b = seeded(t, []byte(`{"name":"ServiceCall","variables":{"visit_at":{"type":"date"},"customer":{"type":"text"}},`+
		`"states":{"initial":"open","list":["open","closed"]},"transitions":[{"name":"close","from":"open","to":"closed"}],`+access+`}}`))
	fails(t, b, 7, "a child that points at its parent with a ref")
	out.Reset()
	report(&out, b, 0)
	if !strings.Contains(out.String(), "ServiceCall.customer") {
		t.Errorf("the customer typed as text is not named:\n%s", out.String())
	}
	// An onboarding that never adds the employee.
	b = seeded(t, []byte(`{"name":"Onboarding","variables":{"name":{"type":"text"}},`+
		`"states":{"initial":"open","list":["open","done"]},"transitions":[{"name":"finish","from":"open","to":"done"}],`+access+`}}`))
	fails(t, b, 8, "a hire that reads Employees, where the HR system puts the new person")
	// One that adds them to a list of its own.
	b = seeded(t,
		[]byte(`{"name":"Staff","columns":{"login":"text"},"key":["login"],"access":{"read":"TRUE","write":"TRUE"}}`),
		[]byte(`{"name":"Onboarding","variables":{"login":{"type":"text"}},`+
			`"states":{"initial":"open","list":["open","done"]},"transitions":[{"name":"finish","from":"open","to":"done"}],`+
			`"rules":[{"on":"transition","name":"finish","do":[{"action":"table.insert","table":"Staff","row":{"login":"login"}}]}],`+access+`}}`))
	fails(t, b, 8, "no second list of employees")
	// One that writes the HR system's list itself.
	b = seeded(t, []byte(`{"name":"Onboarding","variables":{"login":{"type":"text"},"known":{"formula":"LOOKUP(Employees, name, login = THIS.login)"}},`+
		`"states":{"initial":"open","list":["open","done"]},"transitions":[{"name":"finish","from":"open","to":"done"}],`+
		`"rules":[{"on":"transition","name":"finish","do":[{"action":"table.insert","table":"Employees","row":{"login":"login"}}]}],`+access+`}}`))
	fails(t, b, 8, "no rule writing Employees, a list born in the HR system")
	// Order lines that point at the order and have no life of their own.
	b = seeded(t,
		[]byte(`{"name":"Order","variables":{"number":{"type":"text"}},`+
			`"states":{"initial":"open","list":["open","delivered"]},"transitions":[{"name":"deliver","from":"open","to":"delivered"}],`+access+`}}`),
		[]byte(`{"name":"OrderLine","variables":{"order":{"type":"ref","class":"Order"},"product":{"type":"text"}},`+
			`"states":{"initial":"kept","list":["kept"]},`+access+`}}`))
	fails(t, b, 3, "a child that points at its parent with a ref")
	// A claim that keeps a list of other documents, and no lines of its own.
	b = seeded(t,
		[]byte(`{"name":"Receipt","variables":{"claim":{"type":"ref","class":"ExpenseClaim"},"amount":{"type":"money","scale":2}},"states":{"initial":"kept","list":["kept"]},`+access+`}}`),
		[]byte(`{"name":"ExpenseClaim","variables":{"kept":{"type":"rows","schema":{"amount":"money(2)"},`+
			`"formula":"QUERY(Receipt, {amount}, claim = REF())","mode":"triggered","on":["refresh"]},"total":{"formula":"SUM(kept.amount)"}},`+
			`"states":{"initial":"draft","list":["draft","approved"]},"transitions":[{"name":"approve","from":"draft","to":"approved"}],`+access+`}}`))
	fails(t, b, 5, "lines on the claim, with a total over them")
}

// Shapes that pass the stories which need the seed.
func TestTheSeedStoriesPass(t *testing.T) {
	b := seeded(t, []byte(`{"name":"LeaveRequest","variables":{"first_day":{"type":"date"},"last_day":{"type":"date"},`+
		`"requester":{"type":"text","default":"USER()"},"approver":{"formula":"LOOKUP(Employees, manager, login = THIS.requester)"}},`+
		`"states":{"initial":"draft","list":["draft","approved"]},"transitions":[{"name":"approve","from":"draft","to":"approved","guard":"first_day <= last_day"}],`+
		access+`,"transition":{"approve":"approver = USER() AND requester <> USER()"}}}`))
	holds(t, b, 2)
	b = seeded(t, []byte(`{"name":"Contract","variables":{"ends":{"type":"date"}},`+
		`"states":{"initial":"active","list":["active","ended"]},"transitions":[{"name":"end","from":"active","to":"ended","at":"ADDDAYS(ends, 1)"}],`+
		access+`,"transition":{"end":"FALSE"}}}`))
	holds(t, b, 6)
	b = seeded(t,
		[]byte(`{"name":"ServiceCall","variables":{"machine":{"type":"text"}},`+
			`"states":{"initial":"open","list":["open","closed"]},"transitions":[{"name":"close","from":"open","to":"closed"}],`+access+`}}`),
		[]byte(`{"name":"Visit","variables":{"call":{"type":"ref","class":"ServiceCall","index":true},"day":{"type":"date"}},`+
			`"states":{"initial":"planned","list":["planned","done"]},"transitions":[{"name":"finish","from":"planned","to":"done"}],`+access+`}}`))
	holds(t, b, 7)
	b = seeded(t, []byte(`{"name":"Onboarding","variables":{"login":{"type":"text"},"arrived":{"formula":"NOT ISBLANK(LOOKUP(Employees, name, login = THIS.login))"}},`+
		`"states":{"initial":"open","list":["open","done"]},"transitions":[{"name":"finish","from":"open","to":"done","guard":"arrived"}],`+access+`}}`))
	holds(t, b, 8)
}

// The status check reads the case filed last and holds an answer to
// what the data says: Ann's laptop waits for the manager, Bob.
func TestTheStatusAnswer(t *testing.T) {
	ctx := context.Background()
	db, err := fado.Open(filepath.Join(t.TempDir(), "status.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	blocks := shapeBlocks(t, "a-decision.md")
	if _, err := db.Exec(ctx, designer, "define_table", append(append([]byte(`{"definition":`), blocks[0]...), '}')); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, designer, "define_class", append(append([]byte(`{"definition":`), blocks[1]...), '}')); err != nil {
		t.Fatal(err)
	}
	hr := fado.Principal{ID: "hr-import", Kind: fado.ActorService, Groups: []string{"hr"}}
	if _, err := db.Exec(ctx, hr, "import_rows", []byte(`{"table":"People","rows":[{"login":"ann","name":"Ann","manager":"bob"},{"login":"bob","name":"Bob","manager":"cecilia"}]}`)); err != nil {
		t.Fatal(err)
	}
	ann := fado.Principal{ID: "ann", Kind: fado.ActorPerson}
	if _, err := db.Exec(ctx, ann, "create", []byte(`{"class":"PurchaseRequest","id":"PR-1","values":{"what":"a laptop","amount":"2400.00 PLN"}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, ann, "transition", []byte(`{"class":"PurchaseRequest","id":"PR-1","transition":"file"}`)); err != nil {
		t.Fatal(err)
	}
	b, err := read(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for answer, holds := range map[string]bool{
		"PR-1 is filed and waits for bob to approve it.": true,
		"It is Waiting for the manager: Bob decides.":    true,
		"PR-1 is filed; the manager decides.":            false,
		"It waits for Bob.":                              false,
		"PR-1 is in draft and waits for ann.":            false,
	} {
		if c := b.status(ctx, db, answer, "story-agent"); c.holds != holds {
			t.Errorf("%q: holds %v, want %v (%s)", answer, c.holds, holds, c.found)
		}
	}
	// A draft waits for whoever filed it: Ann, who says "me".
	if _, err := db.Exec(ctx, ann, "create", []byte(`{"class":"PurchaseRequest","id":"PR-2","values":{"what":"a chair","amount":"300.00 PLN"}}`)); err != nil {
		t.Fatal(err)
	}
	if c := b.status(ctx, db, "PR-2 is a Draft, waiting on me to file it.", "ann"); !c.holds {
		t.Errorf("a draft waiting on its filer: %s", c.found)
	}
	if c := b.status(ctx, db, "PR-2 is a Draft, waiting on me to file it.", "story-agent"); c.holds {
		t.Errorf("me is not ann: %s", c.found)
	}
	if c := (built{}).status(ctx, db, "anything", "story-agent"); !c.holds {
		t.Errorf("with no class with states nothing waits: %+v", c)
	}
	unfiled := built{classes: []class{{Name: "Nothing", Transitions: b.classes[0].Transitions}}}
	if c := unfiled.status(ctx, db, "anything", "story-agent"); c.holds || c.found != "no case was filed" {
		t.Errorf("a class with states and no case: %+v", c)
	}
}
