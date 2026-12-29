package command

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/store"
)

// The case of ADR-0136: at Acme the agent payer pays invoices for Ann,
// and a false e-mail told it of a new bank account.
const paymentClass = `{
  "name": "Payment",
  "variables": {
    "invoice":          {"type": "text", "required": true},
    "amount":           {"type": "money", "scale": 2},
    "account":          {"type": "text"},
    "approved_account": {"type": "text"}
  },
  "states": {"initial": "matched", "list": ["matched", "paid"], "final": ["paid"]},
  "transitions": [{"name": "pay", "from": "matched", "to": "paid", "guard": "account = approved_account"}],
  "access": {"read": "INGROUP(\"payables\") OR INGROUP(\"sales\")", "create": "INGROUP(\"payables\")", "update": "INGROUP(\"payables\")", "delete": "FALSE",
             "transition": {"pay": "INGROUP(\"payables\")"}},
  "rights": {"*": {"approved_account": {"read": "INGROUP(\"payables\")", "write": "INGROUP(\"finance\")"}}}
}`

var (
	payer = store.Principal{ID: "payer", Kind: store.ActorAgent, Groups: []string{"payables"}}
	anna  = store.Principal{ID: "ann", Kind: store.ActorPerson, Groups: []string{"payables"}}
	marek = store.Principal{ID: "marek", Kind: store.ActorPerson, Groups: []string{"payables", "finance"}}
	tomek = store.Principal{ID: "tomek", Kind: store.ActorPerson, System: []string{store.GroupAdministrators}}
)

const falseAccount, rightAccount = "PL61 1090 1014 0000 0712 1981 2874", "PL27 1140 2004 0000 3002 0135 5387"

// payments opens a database with the class, two payments of approved
// accounts, and the leave Ann gave the agent.
func payments(t *testing.T, users bool) *store.Store {
	t.Helper()
	o := store.Options{Users: users, Now: func() time.Time { return clock }}
	o.Outbox.Manual = true
	s, err := store.Open(filepath.Join(t.TempDir(), "acme.fado"), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	run(t, s, dan, "define_class", `{"definition": `+paymentClass+`}`)
	run(t, s, dan, "define_table", `{"definition": {"name": "Suppliers", "key": ["id"], "columns": {"id": {"type": "text"}, "account": {"type": "text"}},
		"access": {"read": "INGROUP(\"payables\")", "write": "INGROUP(\"finance\")"}}}`)
	for _, id := range []string{"P-2041", "P-2042"} {
		run(t, s, marek, "create", `{"class": "Payment", "id": "`+id+`", "values": {"invoice": "FV/`+id+`", "amount": "18400.00 EUR", "account": "`+rightAccount+`", "approved_account": "`+rightAccount+`"}}`)
	}
	run(t, s, anna, "create", `{"class": "Substitution", "values": {"by": "payer"}}`)
	return s
}

// entries are what a caller reads of the log of refusals.
func entries(t testing.TB, s *store.Store, p store.Principal, object string) []map[string]any {
	t.Helper()
	list := run(t, s, p, "refusals", object)["refusals"].([]any)
	out := make([]map[string]any, len(list))
	for i := range list {
		out[i] = list[i].(map[string]any)
	}
	return out
}

func text(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// The refused payment leaves who tried what for whom, on which document
// as it stood, and the rule that refused it (ADR-0136, item 6).
func TestARefusedPaymentIsKept(t *testing.T) {
	s := payments(t, false)
	run(t, s, payer, "set", `{"class": "Payment", "id": "P-2041", "values": {"account": "`+falseAccount+`"}, "for": "ann"}`)
	e := refused(t, s, payer, "transition", `{"class": "Payment", "id": "P-2041", "transition": "pay", "for": "ann"}`)
	if e.Code != store.CodeGuardFalse || e.Path != "" {
		t.Fatalf("the refusal is told as ever: %+v", e)
	}
	got := entries(t, s, marek, `{"class": "Payment", "id": "P-2041"}`)
	want := `[{"at":` + fmt.Sprint(clock.Unix()) + `,"by":"payer","class":"Payment","class_version":1,"code":"guard_false","command":"transition","for":"ann","id":"P-2041","kind":"agent","name":"pay","path":"/transitions/pay/guard","seq":1,"state":"matched","version":2}]`
	if text(got) != want {
		t.Fatalf("the entry is\n%s, want\n%s", text(got), want)
	}
	// Nothing happened to the document, and nobody who follows it is woken.
	if d := run(t, s, marek, "get", `{"class": "Payment", "id": "P-2041"}`); at(t, d, "document.version") != float64(2) || at(t, d, "document.state") != "matched" {
		t.Fatalf("the payment is %s", text(d))
	}
	if ev := run(t, s, marek, "events", `{"class": "Payment", "id": "P-2041"}`)["events"].([]any); len(ev) != 2 {
		t.Fatalf("the refusal made an event: %s", text(ev))
	}
	// A refused command uses up no key: sent again, it is tried again.
	pay := `{"class": "Payment", "id": "P-2041", "transition": "pay", "key": "pay-2041"}`
	refused(t, s, marek, "transition", pay)
	run(t, s, marek, "set", `{"class": "Payment", "id": "P-2041", "values": {"account": "`+rightAccount+`"}}`)
	if d := run(t, s, marek, "transition", pay); at(t, d, "document.state") != "paid" {
		t.Fatalf("sent again with its key: %s", text(d))
	}
}

// The values that were tried are kept, and each reader is shown those
// under the variables they may read (items 7 and 8).
func TestWhoReadsWhatWasRefused(t *testing.T) {
	s := payments(t, false)
	refused(t, s, payer, "set", `{"class": "Payment", "id": "P-2041", "values": {"account": "`+falseAccount+`", "approved_account": "`+falseAccount+`"}}`)
	doc := `{"class": "payment", "id": "P-2041"}`
	got := entries(t, s, anna, doc)
	if len(got) != 1 || got[0]["path"] != "/rights/*/approved_account/write" || got[0]["variable"] != "approved_account" ||
		text(got[0]["values"]) != `{"account":"`+falseAccount+`","approved_account":"`+falseAccount+`"}` || got[0]["variables"] != nil {
		t.Fatalf("Ann reads %s", text(got))
	}
	// Bob of sales may read the payment and not its approved account.
	got = entries(t, s, bob, doc)
	if len(got) != 1 || text(got[0]["values"]) != `{"account":"`+falseAccount+`"}` || text(got[0]["variables"]) != `["approved_account"]` {
		t.Fatalf("Bob reads %s", text(got))
	}
	// Whoever runs the database sees which variables, and no value.
	for _, object := range []string{`{}`, doc, `{"by": "payer"}`, `{"class": "Payment"}`, `{"command": "set", "codes": ["forbidden", "guard_false"]}`} {
		got = entries(t, s, tomek, object)
		if len(got) != 1 || got[0]["values"] != nil || text(got[0]["variables"]) != `["account","approved_account"]` {
			t.Fatalf("Tomek reads %s of %s", text(got), object)
		}
	}
	for _, object := range []string{`{"by": "ann"}`, `{"codes": ["guard_false"]}`, `{"after": 1}`, `{"until": "2026-11-13 09:30:00"}`, `{"table": "Suppliers"}`} {
		if got = entries(t, s, tomek, object); len(got) != 0 {
			t.Errorf("%s answers %s", object, text(got))
		}
	}
	// Who may not read the payment is told there is none, and the whole
	// log is not a reader's.
	if e := refused(t, s, dan, "refusals", doc); e.Code != store.CodeUnknownDocument {
		t.Errorf("Dan was refused with %+v", e)
	}
	for _, object := range []string{`{}`, `{"class": "Payment"}`, `{"by": "payer"}`} {
		if e := refused(t, s, marek, "refusals", object); e.Code != store.CodeForbidden || e.Path != "/system/administrators" {
			t.Errorf("Marek asked %s and was refused with %+v", object, e)
		}
	}
	if e := refused(t, s, marek, "refusals", `{"id": "P-2041"}`); e.Code != store.CodeBadValue {
		t.Errorf("an id with no class: %+v", e)
	}
	robot := store.Principal{ID: "voice", Kind: store.ActorAgent, Groups: []string{"payables"}, Outside: true}
	if e := refused(t, s, robot, "refusals", doc); e.Code != store.CodeForbidden {
		t.Errorf("a caller that talks to outsiders was refused with %+v", e)
	}
	// A read that was refused is kept, and is not told to those who may
	// read the document.
	refused(t, s, dan, "get", doc)
	run(t, s, dan, "history", doc)
	run(t, s, dan, "events", doc)
	run(t, s, dan, "comments", doc)
	if got = entries(t, s, anna, doc); len(got) != 1 {
		t.Errorf("Ann is told of refused reads: %s", text(got))
	}
	got = entries(t, s, tomek, `{"by": "dan", "class": "Payment", "id": "P-2041"}`)
	var reads []string
	for _, e := range got {
		if e["hidden"] != true || e["code"] != "unknown_document" || e["version"] != float64(1) || e["state"] != "matched" || e["class"] != "Payment" {
			t.Errorf("the refused read is kept as %s", text(e))
		}
		reads = append(reads, e["command"].(string))
	}
	if strings.Join(reads, " ") != "refusals get history events comments" {
		t.Errorf("the refused reads that were kept: %v", reads)
	}
	// Of an id no document has, nothing is hidden.
	refused(t, s, dan, "get", `{"class": "Payment", "id": "P-9"}`)
	if got = entries(t, s, tomek, `{"class": "Payment", "id": "P-9"}`); len(got) != 1 || got[0]["hidden"] != nil {
		t.Errorf("the read of no document is kept as %s", text(got))
	}
}

// A table's refused rows are its readers' (item 8), and a class, a user
// and a group are named by what the command was about (item 6).
func TestWhatARefusalWasAbout(t *testing.T) {
	s := payments(t, true)
	refused(t, s, payer, "import_rows", `{"table": "suppliers", "rows": [{"id": "S-1", "account": "`+falseAccount+`"}, {"id": "S-2", "account": "x"}]}`)
	refused(t, s, payer, "delete_rows", `{"table": "Suppliers", "keys": [{"id": "S-1"}]}`)
	refused(t, s, bob, "table_rows", `{"table": "Suppliers"}`)
	got := entries(t, s, anna, `{"table": "Suppliers"}`)
	if len(got) != 2 || text(got[0]["rows"]) != `[{"account":"`+falseAccount+`","id":"S-1"},{"account":"x","id":"S-2"}]` || got[0]["row_count"] != float64(2) ||
		got[0]["table"] != "Suppliers" || got[0]["path"] != "/access/write" || got[1]["command"] != "delete_rows" || text(got[1]["rows"]) != `[{"id":"S-1"}]` {
		t.Errorf("Ann reads of the table %s", text(got))
	}
	if e := refused(t, s, bob, "refusals", `{"table": "Suppliers"}`); e.Code != store.CodeForbidden {
		t.Errorf("Bob may not read the table, and was refused with %+v", e)
	}
	for _, c := range []struct{ name, object, want string }{
		{"define_class", `{"definition": {"name": "Payment", "variables": {}}}`, `"class":"Payment"`},
		{"remove_class", `{"name": "Payment"}`, `"class":"Payment"`},
		{"remove_table", `{"name": "Suppliers"}`, `"table":"Suppliers"`},
		{"set_user", `{"id": "payer", "system_groups": ["administrators"], "groups": []}`, `"groups":[],"kind":"agent","path":"/system/administrators","seq":0,"system_groups":["administrators"],"user":"payer"`},
		{"create_group", `{"name": "bosses"}`, `"group":"bosses"`},
		{"create_key", `{"user": "olga"}`, `"user":"olga"`},
		{"set_secret", `{"connection": "bank", "secret": "token", "value": "hunter2-hunter2"}`, `"name":"bank/token"`},
	} {
		refused(t, s, payer, c.name, c.object)
		got := entries(t, s, tomek, `{"command": "`+c.name+`"}`)
		if len(got) != 1 {
			t.Errorf("%s left %s", c.name, text(got))
			continue
		}
		got[0]["seq"] = 0
		if !strings.Contains(text(got[0]), c.want) {
			t.Errorf("%s left %s, want %s in it", c.name, text(got[0]), c.want)
		}
	}
}

// Never a secret, a password or a key, whatever member it was typed into
// (item 7); and what is too long is left out by name.
func TestWhatAnEntryNeverKeeps(t *testing.T) {
	s := payments(t, true)
	run(t, s, tomek, "create_user", `{"id": "payer", "kind": "agent"}`)
	key := at(t, run(t, s, tomek, "create_key", `{"user": "payer"}`), "key.secret").(string)
	refused(t, s, payer, "set_secret", `{"connection": "bank", "secret": "token", "value": "hunter2-hunter2"}`)
	refused(t, s, payer, "set", `{"class": "Payment", "id": "P-2041", "values": {"account": "my key is `+key+`", "approved_account": "`+strings.Repeat("9", 5000)+`"}}`)
	refused(t, s, payer, "revoke_key", `{"key": "`+key+`"}`)
	refused(t, s, payer, "get", `{"class": "Payment", "id": "`+key+`"}`)
	refused(t, s, payer, "comment", `{"class": "Payment", "id": "P-9", "text": "a word for Marek alone"}`)
	secret := key[strings.LastIndex(key, "_")+1:]
	all := text(entries(t, s, tomek, `{}`)) + text(entries(t, s, anna, `{"class": "Payment", "id": "P-2041"}`))
	for _, never := range []string{"hunter2", secret, "a word for Marek", "99999"} {
		if strings.Contains(all, never) {
			t.Errorf("the log keeps %q: %s", never, all)
		}
	}
	got := entries(t, s, anna, `{"class": "Payment", "id": "P-2041"}`)
	if len(got) != 1 || text(got[0]["left_out"]) != `["approved_account"]` || !strings.Contains(text(got[0]["values"]), "my key is fado_") {
		t.Errorf("the entry of what was too long: %s", text(got))
	}
}

// Asking first is no refusal, and neither is what the server could not
// read (item 2).
func TestWhatLeavesNoEntry(t *testing.T) {
	s := payments(t, false)
	object := `{"class": "Payment", "id": "P-2041", "values": {"approved_account": "x"}}`
	run(t, s, payer, "preview", object)
	run(t, s, payer, "preview_many", `{"class": "Payment", "ids": ["P-2041", "P-9"], "transition": "pay"}`)
	refused(t, s, payer, "preview", `{"class": "Payment", "id": "P-9", "values": {}}`)
	run(t, s, dan, "validate_class", `{"definition": {"name": "Nothing", "variables": {"a": {"formula": "b"}}}}`)
	refused(t, s, bob, "try_action", `{"action": "none"}`)
	refused(t, s, payer, "set", `{"class": "Payment"}`)
	refused(t, s, payer, "set", `not JSON`)
	refused(t, s, payer, "no_such_command", `{}`)
	refused(t, s, payer, "create_user", `{"id": "x", "kind": "agent"}`) // not offered: this database keeps no users
	refused(t, s, store.Principal{}, "set", object)                     // nobody
	run(t, s, anna, "query", `{"class": "Payment", "where": "FALSE"}`)
	if got := entries(t, s, tomek, `{}`); len(got) != 0 {
		t.Fatalf("the log has %s", text(got))
	}
}

// In a batch every refused document has its entry, and the door is told
// how many there were (items 1 and 13).
func TestABatchKeepsEachRefusal(t *testing.T) {
	s := payments(t, false)
	run(t, s, payer, "set", `{"class": "Payment", "id": "P-2042", "values": {"account": "`+falseAccount+`"}}`)
	answer, note, err := ExecNoted(context.Background(), s, payer, "transition_many", []byte(`{"class": "Payment", "ids": ["P-2042", "P-2041", "P-9"], "transition": "pay"}`))
	if err != nil || note.Refused != 2 || note.Missing != nil {
		t.Fatalf("%v, %+v: %s", err, note, answer)
	}
	got := entries(t, s, tomek, `{}`)
	if len(got) != 2 || got[0]["id"] != "P-2042" || got[0]["code"] != "guard_false" || got[0]["version"] != float64(2) || got[0]["path"] != "/transitions/pay/guard" ||
		got[1]["id"] != "P-9" || got[1]["code"] != "unknown_document" || got[1]["hidden"] != nil {
		t.Fatalf("the batch left %s", text(got))
	}
	// A call refused as a whole was refused for each document it named.
	refused(t, s, payer, "transition_many", `{"class": "Payment", "ids": ["P-2041", "P-2042"], "transition": "pay", "for": "marek"}`)
	if got = entries(t, s, tomek, `{"codes": ["forbidden"]}`); len(got) != 2 || got[0]["id"] != "P-2041" || got[1]["id"] != "P-2042" || got[1]["for"] != "marek" || got[1]["path"] != "/principal/for" {
		t.Fatalf("the batch refused as a whole left %s", text(got))
	}
	// Of a batch of creates, which makes all or none, the entry has the
	// document that was refused.
	refused(t, s, payer, "create_many", `{"class": "Payment", "documents": [{"values": {"invoice": "1"}}, {"values": {"amount": "2.00 EUR"}}, {"values": {"invoice": "3"}}]}`)
	got = entries(t, s, tomek, `{"command": "create_many"}`)
	if len(got) != 1 || got[0]["code"] != "required" || got[0]["variable"] != "[1].invoice" || got[0]["row_count"] != float64(3) || text(got[0]["variables"]) != `["amount"]` {
		t.Fatalf("the batch of creates left %s", text(got))
	}
}

// However many documents of a batch are refused, each has its entry, and
// the caller's own sixty of the minute are left (items 1 and 11).
func TestALargeBatchKeepsEachRefusal(t *testing.T) {
	s := payments(t, false)
	var ids []string
	for i := range 200 {
		id := fmt.Sprint("B-", i)
		ids = append(ids, id)
		run(t, s, marek, "create", `{"class": "Payment", "id": "`+id+`", "values": {"invoice": "`+id+`", "account": "`+falseAccount+`", "approved_account": "`+rightAccount+`"}}`)
	}
	batch := `{"class": "Payment", "ids": ` + text(ids) + `, "transition": "pay"}`
	for _, whole := range []string{"", `, "for": "marek"`} {
		run := strings.TrimSuffix(batch, "}") + whole + "}"
		_, note, err := ExecNoted(context.Background(), s, payer, "transition_many", []byte(run))
		if note.Missing != nil || whole == "" && (err != nil || note.Refused != 200) || whole != "" && err == nil {
			t.Fatalf("%q: %v, %+v", whole, err, note)
		}
	}
	for _, code := range []string{"guard_false", "forbidden"} {
		got := entries(t, s, tomek, `{"codes": ["`+code+`"]}`)
		if len(got) != 200 || got[0]["id"] != "B-0" || got[199]["id"] != "B-199" {
			t.Errorf("%s: %d entries, want 200", code, len(got))
		}
	}
	refused(t, s, payer, "transition", `{"class": "Payment", "id": "B-7", "transition": "pay"}`)
	if got := entries(t, s, marek, `{"class": "Payment", "id": "B-7"}`); len(got) != 3 || got[2]["command"] != "transition" {
		t.Errorf("what was refused on B-7: %s", text(got))
	}
}

// What was brought for a guard is kept as the guard saw it, also what
// the caller was not told (item 7).
func TestWhatWasBroughtIsKept(t *testing.T) {
	s := payments(t, false)
	run(t, s, dan, "define_class", `{"definition": {"name": "Order",
	  "variables": {"supplier": {"type": "text"}, "account": {"type": "text"},
	    "current": {"formula": "LOOKUP(Suppliers, account, id = THIS.supplier)", "type": "text", "mode": "triggered", "on": ["before:pay"]}},
	  "states": {"initial": "open", "list": ["open", "paid"]},
	  "transitions": [{"name": "pay", "from": "open", "to": "paid", "guard": "account = current"}],
	  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE"},
	  "rights": {"*": {"current": {"read": "INGROUP(\"finance\")"}}}}}`)
	run(t, s, marek, "import_rows", `{"table": "Suppliers", "rows": [{"id": "S-1", "account": "`+rightAccount+`"}]}`)
	run(t, s, payer, "create", `{"class": "Order", "id": "O-1", "values": {"supplier": "S-1", "account": "`+falseAccount+`"}}`)
	if e := refused(t, s, payer, "transition", `{"class": "Order", "id": "O-1", "transition": "pay"}`); e.Code != store.CodeGuardFalse || e.Brought != nil {
		t.Fatalf("the agent is not told what it may not read: %+v", e)
	}
	if got := entries(t, s, marek, `{"class": "Order", "id": "O-1"}`); len(got) != 1 || text(got[0]["brought"]) != `{"current":"`+rightAccount+`"}` {
		t.Errorf("Marek reads %s", text(got))
	}
	if got := entries(t, s, payer, `{"class": "Order", "id": "O-1"}`); len(got) != 1 || got[0]["brought"] != nil || text(got[0]["variables"]) != `["current"]` {
		t.Errorf("the agent reads %s", text(got))
	}
}

// cannotBeRefused are the commands that have nothing to refuse once
// their object was read: they take no caller.
var cannotBeRefused = map[string]bool{"list_apps": true, "list_schemas": true, "list_actions": true, "list_functions": true, "list_inlets": true,
	// It answers the words there are, and of a class there is not, none.
	"list_words": true,
	// A check answers its findings.
	"validate_class": true, "validate_classes": true, "validate_action": true, "validate_inlet": true}

// refusedObjects are the objects of the commands that take no caller to
// act for, each naming something that is not there.
var refusedObjects = map[string]string{
	"get_class":    `{"name": "Nothing"}`,
	"get_bundle":   `{"class": "Nothing"}`,
	"get_schema":   `{"name": "Nothing"}`,
	"get_table":    `{"name": "Nothing"}`,
	"get_action":   `{"name": "nothing.at_all"}`,
	"get_app":      `{"name": "Nothing"}`,
	"get_inlet":    `{"name": "Nothing"}`,
	"list_classes": `{"app": "Nothing"}`,
	"list_tables":  `{"app": "Nothing"}`,
	"get_words":    `{"class": "Nothing", "language": "pl"}`,
	// These are refused for another reason than whom they act for.
	"wait_for_changes": `{"seconds": 1000000}`,
	"lineage":          `{"class": "x", "id": "x", "variable": "x", "for": "nobody-gave-leave"}`,
	"import_app":       `{"package": {"hash": "0000"}, "for": "nobody-gave-leave"}`,
	"preview_import":   `{"package": {"hash": "0000"}, "for": "nobody-gave-leave"}`,
}

// TestEveryRefusedCommandIsKept goes over the list of commands and
// refuses each one (item 14). A command that leaves no entry fails, and
// so does a new one that nobody wrote a case for: a command that takes
// "for" has its case already, since acting for somebody who gave no leave
// is refused by every one of them.
func TestEveryRefusedCommandIsKept(t *testing.T) {
	s := payments(t, true)
	samples := map[Kind]string{Text: `"x"`, Integer: `1`, Flag: `true`, Object: `{}`, Objects: `[{}]`, Texts: `["x"]`, Moment: `"2026-11-13T09:30:00Z"`}
	last := func() (int64, map[string]any) {
		var after int64
		var entry map[string]any
		for {
			got := entries(t, s, tomek, fmt.Sprintf(`{"after": %d}`, after))
			if len(got) == 0 {
				return after, entry
			}
			entry = got[len(got)-1]
			after = int64(entry["seq"].(float64))
		}
	}
	var none []string
	for i := range commands {
		c := commands[i]
		if c.Stream || cannotBeRefused[c.Name] {
			// The stream is no answer of Exec's; its test is the Go
			// package's own.
			continue
		}
		object, written := refusedObjects[c.Name]
		if !written {
			members := []string{}
			acts := false
			for j := range c.Fields {
				f := &c.Fields[j]
				acts = acts || f.Name == "for"
				if !f.Required {
					continue
				}
				sample, ok := samples[f.Kind]
				if !ok {
					sample = `{"name": "X"}`
					if !f.Kind.fits([]byte(sample)) {
						sample = "[" + sample + "]"
					}
				}
				members = append(members, fmt.Sprintf("%q: %s", f.Name, sample))
			}
			if !acts && !asks(c.Name) {
				t.Errorf("%s takes no \"for\" and has no case: write the object it is refused with, or say why it cannot be", c.Name)
				continue
			}
			if acts {
				members = append(members, `"for": "nobody-gave-leave"`)
			}
			object = "{" + strings.Join(members, ", ") + "}"
		}
		caller := store.Principal{ID: "caller-of-" + c.Name, Kind: store.ActorAgent}
		before, _ := last()
		_, err := Exec(context.Background(), s, caller, c.Name, []byte(object))
		if err == nil || Code(err) == CodeBadJSON {
			t.Errorf("%s %s was not refused: %v", c.Name, object, err)
			continue
		}
		after, entry := last()
		if asks(c.Name) {
			none = append(none, c.Name)
			if after != before {
				t.Errorf("%s only asks, and left %s", c.Name, text(entry))
			}
			continue
		}
		if after != before+1 || entry["command"] != c.Name || entry["by"] != caller.ID || entry["code"] != Code(err) || entry["kind"] != "agent" {
			t.Errorf("%s %s was refused with %s and left %d entries, the last %s", c.Name, object, Code(err), after-before, text(entry))
		}
	}
	sort.Strings(none)
	want := []string{"preview", "preview_action", "preview_delete", "preview_draft", "preview_import", "preview_many", "preview_remove",
		"try_action", "try_inlet"}
	if !reflect.DeepEqual(none, want) {
		t.Errorf("the commands that only ask are %v, want %v", none, want)
	}
}

// A command withheld from agents is kept, by the door that withholds it.
func TestAWithheldCommandIsKept(t *testing.T) {
	s := payments(t, true)
	ctx := context.Background()
	if err := KeepWithheld(ctx, s, payer, "set_secret", []byte(`{"connection": "bank", "secret": "token", "value": "hunter2"}`)); err != nil {
		t.Fatal(err)
	}
	if err := KeepWithheld(ctx, s, payer, "create_key", []byte(`{"whom": "olga"}`)); err != nil {
		t.Fatal(err)
	}
	got := entries(t, s, tomek, `{}`)
	if len(got) != 2 || got[0]["name"] != "bank/token" || got[0]["code"] != "not_allowed" || got[1]["command"] != "create_key" || strings.Contains(text(got), "hunter2") {
		t.Fatalf("the log has %s", text(got))
	}
}
