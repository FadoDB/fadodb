package model

import (
	"strings"
	"testing"
)

// whitelistCheck is the class of ADR-0131, whole: two makings, one of
// which also leaves a state, a save the class writes for its draft, the
// command set closed to everybody, and a row of the rights for start.
const whitelistCheck = `{
  "name": "WhitelistCheck",
  "label": "Whitelist check",
  "plural": "Whitelist checks",
  "description": "One check of a bank account on the Polish Ministry of Finance's list of VAT payers, kept as the proof that it was made.",
  "title": "nip & \" · \" & TEXT(day)",
  "variables": {
    "nip":        {"type": "text", "required": true, "label": "NIP", "list": true,
                   "description": "The tax number, NIP, of the company to be paid."},
    "account":    {"type": "text", "required": true, "label": "Account", "list": true,
                   "description": "The bank account the payment goes to, 26 digits."},
    "day":        {"type": "date", "required": true, "label": "Day asked about", "list": true, "format": "d mmm yyyy",
                   "description": "The day the question is about: the day of the payment."},
    "answer":     {"type": "text", "label": "The Ministry's answer", "list": true,
                   "description": "TAK or NIE, as the Ministry gave it. Nobody types it."},
    "request_id": {"type": "text", "label": "Request id", "list": true,
                   "description": "The Ministry's own id of the request: the proof of the check."},
    "asked_at":   {"type": "text", "label": "Answered at",
                   "description": "When the Ministry answered, as it writes it."},
    "error":      {"type": "text", "label": "Why it failed",
                   "description": "The code the call ended with when no answer came."}
  },
  "states": {
    "list": ["draft", "asked", "on_the_list", "not_on_the_list", "failed"],
    "final": ["on_the_list", "not_on_the_list"],
    "labels": {"draft": "Draft", "asked": "Asked", "on_the_list": "On the list", "not_on_the_list": "Not on the list", "failed": "Failed"},
    "descriptions": {
      "draft":           "Finance writes the question, or corrects it. Nothing has been asked.",
      "asked":           "The Ministry is asked on the way in; the answer takes a few seconds.",
      "on_the_list":     "The Ministry answered TAK. The check changes no more.",
      "not_on_the_list": "The Ministry answered NIE. The check changes no more.",
      "failed":          "No answer came. Finance corrects the question, or asks again."
    }
  },
  "transitions": [
    {"name": "keep_draft", "label": "Keep as a draft", "from": "start", "to": "draft",
     "description": "Makes the check as a draft. Nothing is asked."},
    {"name": "ask", "label": "Ask the Ministry", "from": ["start", "draft"], "to": "asked",
     "description": "Makes the check, if it is new, and asks the Ministry."},
    {"name": "save", "label": "Save", "from": "draft",
     "description": "Stores what was typed. The check stays a draft."},
    {"name": "confirmed", "label": "Confirmed", "automatic": true, "from": "asked", "to": "on_the_list",
     "guard": "answer = \"TAK\"",
     "description": "Taken by the document itself when the Ministry answers TAK."},
    {"name": "denied", "label": "Denied", "automatic": true, "from": "asked", "to": "not_on_the_list",
     "guard": "answer = \"NIE\"",
     "description": "Taken by the document itself when the Ministry answers NIE."},
    {"name": "no_answer", "label": "No answer", "automatic": true, "from": "asked", "to": "failed",
     "guard": "NOT ISBLANK(error)",
     "description": "Taken by the document itself when the call failed."},
    {"name": "correct", "label": "Correct", "from": "failed", "to": "draft",
     "description": "Finance takes the check back to correct the question."},
    {"name": "ask_again", "label": "Ask again", "from": "failed", "to": "asked",
     "description": "Finance sends the same question once more."}
  ],
  "access": {
    "read": "INGROUP(\"finance\")",
    "update": "FALSE",
    "delete": "INGROUP(\"finance\") AND STATE() = \"draft\"",
    "transition": {"keep_draft": "INGROUP(\"finance\")", "ask": "INGROUP(\"finance\")", "save": "INGROUP(\"finance\")",
                   "confirmed": "FALSE", "denied": "FALSE", "no_answer": "FALSE",
                   "correct": "INGROUP(\"finance\")", "ask_again": "INGROUP(\"finance\")"}
  },
  "rights": {
    "*":     {"*": {"write": "FALSE"}},
    "start": {"nip": {"write": ["finance"]}, "account": {"write": ["finance"]}, "day": {"write": ["finance"]}},
    "draft": {"nip": {"write": ["finance"]}, "account": {"write": ["finance"]}, "day": {"write": ["finance"]}}
  }
}`

// TestMakingAndStaying_TheRecordsClass compiles the class of ADR-0131 as
// the record writes it, but for its call to the Ministry, and reads what
// the class format says of each of its moves.
func TestMakingAndStaying_TheRecordsClass(t *testing.T) {
	cls := mustDefine(t, whitelistCheck)
	if cls.States.Initial != "" || cls.DefaultCreate() || cls.HasCreate() {
		t.Errorf("the class names no initial state and writes no making create: initial %q, default create %v, create %v", cls.States.Initial, cls.DefaultCreate(), cls.HasCreate())
	}
	if got := strings.Join(cls.Makings(), " "); got != "keep_draft ask" {
		t.Errorf("the makings: %s", got)
	}
	byName := map[string]*Transition{}
	for _, tr := range cls.Transitions {
		byName[tr.Name] = tr
	}
	if tr := byName["keep_draft"]; !tr.Making || tr.Stays || len(tr.From) != 0 || tr.To != "draft" {
		t.Errorf("keep_draft only makes: %+v", tr)
	}
	// One name leaves the circle and a state alike (item 2).
	if tr := byName["ask"]; !tr.Making || tr.Stays || strings.Join(tr.From, " ") != "draft" || tr.To != "asked" {
		t.Errorf("ask makes, and leaves draft: %+v", tr)
	}
	if tr := byName["save"]; tr.Making || !tr.Stays || strings.Join(tr.From, " ") != "draft" || tr.To != "" {
		t.Errorf("save stays in draft: %+v", tr)
	}
	if tr := byName["correct"]; tr.Making || tr.Stays {
		t.Errorf("correct is a transition as before: %+v", tr)
	}
	if cls.Save() != byName["save"] || cls.DefaultSave() {
		t.Errorf("the class writes its save: %+v, default %v", cls.Save(), cls.DefaultSave())
	}
	if cls.Making("ASK") != byName["ask"] || cls.Making("save") != nil || cls.Making("create") != nil {
		t.Error("a making is found by its name, whatever its case, and a move that makes nothing is none")
	}
	// The row of start is a row of the rights as a state's is (item 7).
	if r := cls.WriteRule(Start, "nip"); r == nil || r.State != Start || strings.Join(r.Groups, " ") != "finance" {
		t.Errorf("the write right of nip at a making: %+v", r)
	}
	if r := cls.WriteRule(Start, "answer"); r == nil || r.State != "*" || !r.Nobody() {
		t.Errorf("the write right of answer at a making falls to the row of every state: %+v", r)
	}
	for _, n := range cls.Notes {
		if n.Code == CodeReservedName {
			t.Errorf("a class with no state named start is told nothing of one: %+v", n)
		}
		// Every making has a line of its own, so nobody is asked the
		// create rule the class leaves out.
		if n.Code == CodeRuleLeftOut && n.Path == "/access/create" {
			t.Errorf("the class is told it leaves out a rule nothing asks: %+v", n)
		}
	}
	// A making without a line asks the create rule, and the class is
	// told when it leaves that out.
	unlined := mustDefine(t, strings.Replace(whitelistCheck, `"keep_draft": "INGROUP(\"finance\")", `, ``, 1))
	told := false
	for _, n := range unlined.Notes {
		told = told || n.Code == CodeRuleLeftOut && n.Path == "/access/create"
	}
	if !told {
		t.Errorf("a class with a making that asks the create rule it leaves out is not told: %+v", unlined.Notes)
	}
}

// TestMakingAndStaying_TheBundle is what a page is handed of the two
// forms (ADR-0070): the row of start among the rights, for a document
// that is not made yet, and the line and the guard of a making by its
// name.
func TestMakingAndStaying_TheBundle(t *testing.T) {
	c := Compiled(mustDefine(t, whitelistCheck))
	start, ok := c.Rights[Start]
	if !ok || start["nip"].Write == nil || start["answer"].Write == nil {
		t.Fatalf("the rights of start in the bundle: %+v", c.Rights)
	}
	if _, ok := c.Rights["draft"]; !ok || len(c.Rights) != 6 {
		t.Errorf("the rights by state, and start beside them: %d rows", len(c.Rights))
	}
	if c.Access == nil || c.Access.Transition["keep_draft"] == nil || c.Access.Transition["save"] == nil {
		t.Errorf("the lines of a making and of a move that stays: %+v", c.Access)
	}
	// A class with no row for start is handed none.
	if today := Compiled(mustDefine(t, invoice)); today.Rights[Start] != nil {
		t.Errorf("a class of today is handed rights of start: %+v", today.Rights[Start])
	}
}

// TestMakingAndStaying_AClassOfToday holds a class that writes neither
// a making nor a move that stays to what it was: the two moves it always
// had, under their names.
func TestMakingAndStaying_AClassOfToday(t *testing.T) {
	cls := mustDefine(t, invoice)
	if !cls.DefaultCreate() || !cls.HasCreate() || !cls.DefaultSave() || cls.Save() != nil {
		t.Errorf("a class of today has create and save without writing them: %v %v %v %v", cls.DefaultCreate(), cls.HasCreate(), cls.DefaultSave(), cls.Save())
	}
	if got := strings.Join(cls.Makings(), " "); got != "create" {
		t.Errorf("its makings: %s", got)
	}
	for _, tr := range cls.Transitions {
		if tr.Making || tr.Stays {
			t.Errorf("%s is a making or stays: %+v", tr.Name, tr)
		}
	}
	// A class that closes set to everybody has no save of its own left.
	closed := mustDefine(t, `{"name": "T", "variables": {"a": {"type": "int"}}, "states": {"initial": "s", "list": ["s"]}, "access": {"update": " false "}}`)
	if closed.DefaultSave() || !closed.DefaultCreate() {
		t.Errorf("update FALSE closes the save and leaves the create: %v %v", closed.DefaultSave(), closed.DefaultCreate())
	}
	// A class without states has no documents, and so neither move.
	sheet := mustDefine(t, `{"name": "Sheet", "variables": {"a": {"type": "int"}}}`)
	if sheet.DefaultCreate() || sheet.HasCreate() || sheet.DefaultSave() || len(sheet.Makings()) != 0 {
		t.Error("a class without states has a making or a save")
	}
}

// TestMakingAndStaying_CreateWritten is item 5: a class gives create
// another caption by writing it, and has it beside its other makings.
func TestMakingAndStaying_CreateWritten(t *testing.T) {
	cls := mustDefine(t, `{"name": "T", "variables": {"a": {"type": "int"}}, "states": {"initial": "draft", "list": ["draft", "sent"]},
 "transitions": [{"name": "create", "label": "Add", "from": "start", "to": "draft"}, {"name": "send_now", "from": "start", "to": "sent"}]}`)
	if cls.DefaultCreate() || !cls.HasCreate() || cls.Making("create") == nil {
		t.Errorf("the class writes its create: default %v, create %v", cls.DefaultCreate(), cls.HasCreate())
	}
	if got := strings.Join(cls.Makings(), " "); got != "create send_now" {
		t.Errorf("its makings: %s", got)
	}
	// An initial state and its own makings: create beside them.
	both := mustDefine(t, `{"name": "T", "variables": {"a": {"type": "int"}}, "states": {"initial": "draft", "list": ["draft", "sent"]},
 "transitions": [{"name": "send_now", "from": "start", "to": "sent"}]}`)
	if got := strings.Join(both.Makings(), " "); got != "create send_now" || !both.DefaultCreate() {
		t.Errorf("a class with an initial state and a making of its own: %s", got)
	}
}

// TestMakingAndStaying_AStateNamedStart is the second half of item 1: in
// a class that has a state named start the word is that state, the
// class is told so, and it writes no making.
func TestMakingAndStaying_AStateNamedStart(t *testing.T) {
	cls := mustDefine(t, `{"name": "Race", "variables": {"a": {"type": "int"}}, "states": {"initial": "start", "list": ["start", "run", "finish"]},
 "transitions": [{"name": "go", "from": "start", "to": "run"}, {"name": "end", "from": ["start", "run"], "to": "finish"}],
 "rights": {"start": {"a": {"write": "TRUE"}}}}`)
	for _, tr := range cls.Transitions {
		if tr.Making || tr.From[0] != "start" {
			t.Errorf("%s leaves the state start, and makes nothing: %+v", tr.Name, tr)
		}
	}
	if got := strings.Join(cls.Makings(), " "); got != "create" {
		t.Errorf("its makings: %s", got)
	}
	noted := false
	for _, n := range cls.Notes {
		if n.Code == CodeReservedName && n.Path == "/states/list/0" && n.Note && strings.Contains(n.Message, "start") {
			noted = true
		}
	}
	if !noted {
		t.Errorf("the class is not told what the name of its state costs it: %+v", cls.Notes)
	}
	// Without an initial state such a class has no making at all.
	expectDiag(t, "a state named start and no initial", `{"name": "Race", "variables": {"a": {"type": "int"}}, "states": {"list": ["start", "run"]},
 "transitions": [{"name": "go", "from": "start", "to": "run"}]}`, CodeMissing, "/states/initial")
}

// TestMakingAndStaying_Diagnostics is what the class format refuses of
// the two new forms (items 5, 6, 8, 11 and 17).
func TestMakingAndStaying_Diagnostics(t *testing.T) {
	class := func(states, transitions string) string {
		return `{"name": "T", "variables": {"a": {"type": "int"}, "due": {"type": "date"}}, "states": ` + states + `, "transitions": [` + transitions + `]}`
	}
	const made = `{"list": ["draft", "sent", "done"], "final": ["done"]}`
	const keep = `{"name": "keep", "from": "start", "to": "draft"}`
	cases := map[string]struct {
		def        string
		code, path string
		says       string
	}{
		"neither an initial state nor a making": {class(made, `{"name": "send", "from": "draft", "to": "sent"}`), CodeMissing, "/states/initial", ""},
		"the move on the circle":                {class(made, keep+`, {"name": "try", "from": "start"}`), CodeNotSupported, "/transitions/1/to", "item 17"},
		"an automatic making":                   {class(made, `{"name": "keep", "automatic": true, "guard": "a > 0", "from": "start", "to": "draft"}`), CodeNotAllowed, "/transitions/0/automatic", "makes a document when a caller takes it"},
		"a making after a time":                 {class(made, `{"name": "keep", "from": ["start", "sent"], "to": "draft", "after": "3d"}`), CodeNotAllowed, "/transitions/0/after", ""},
		"a making at a moment":                  {class(made, `{"name": "keep", "from": "start", "to": "draft", "at": "due"}`), CodeNotAllowed, "/transitions/0/at", ""},
		"a making without a name":               {class(made, `{"from": "start", "to": "draft", "guard": "a > 0"}`), CodeMissing, "/transitions/0/name", ""},
		"a making into no state of the class":   {class(made, `{"name": "keep", "from": "start", "to": "nowhere"}`), CodeUnknownState, "/transitions/0/to", ""},
		"an automatic move that stays":          {class(made, keep+`, {"name": "save", "automatic": true, "guard": "a > 0", "from": "draft"}`), CodeNotAllowed, "/transitions/1/automatic", "stays in its state when a caller takes it"},
		"a move that stays after a time":        {class(made, keep+`, {"name": "remind", "from": "draft", "after": "3d"}`), CodeNotAllowed, "/transitions/1/after", "ADR-0047"},
		"a move that stays at a moment":         {class(made, keep+`, {"name": "remind", "from": "draft", "at": "due"}`), CodeNotAllowed, "/transitions/1/at", ""},
		"a move that stays without a name":      {class(made, keep+`, {"from": "draft", "guard": "a > 0"}`), CodeMissing, "/transitions/1/name", ""},
		"a move that stays in a terminal state": {class(made, keep+`, {"name": "save", "from": ["draft", "done"]}`), CodeNotAllowed, "/transitions/1/from", "terminal"},
		"a move that stays in no state":         {class(made, keep+`, {"name": "save", "from": "nowhere"}`), CodeUnknownState, "/transitions/1/from", ""},
		"create into another state than the initial": {class(`{"initial": "draft", "list": ["draft", "sent"]}`, `{"name": "create", "from": "start", "to": "sent"}`),
			CodeNotAllowed, "/transitions/0/to", "initial"},
		"a row of the rights for no state": {`{"name": "T", "variables": {"a": {"type": "int"}}, "states": {"initial": "draft", "list": ["draft"]}, "rights": {"begin": {"a": {"write": "TRUE"}}}}`,
			CodeUnknownState, "/rights/begin", ""},
		"a line for a making the class has not": {`{"name": "T", "variables": {"a": {"type": "int"}}, "states": {"initial": "draft", "list": ["draft"]}, "access": {"transition": {"create": "TRUE"}}}`,
			CodeUnknownTransition, "/access/transition/create", ""},
	}
	for name, c := range cases {
		diags := expectDiag(t, name, c.def, c.code, c.path)
		if c.says != "" && !strings.Contains(diags.Error(), c.says) {
			t.Errorf("%s: the findings do not say %q:\n%s", name, c.says, diags.Error())
		}
	}
	// What is taken: a line and a rule on a making, a row of start in a
	// class of today, a trigger of a making and of a move that stays, and
	// a making straight into a terminal state.
	mustDefine(t, `{"name": "T", "variables": {"a": {"type": "int"}, "seen": {"type": "int", "formula": "a + 1", "mode": "triggered", "on": ["transition:keep", "transition:save", "before:send_now"]}},
 "states": {"list": ["draft", "sent", "done"], "final": ["done"]},
 "transitions": [{"name": "keep", "from": "start", "to": "draft", "guard": "a > 0", "in_person": true}, {"name": "send_now", "from": "start", "to": "sent"},
                 {"name": "file", "from": "start", "to": "done"}, {"name": "save", "from": ["draft", "sent"], "guard": "a > 0"}],
 "rules": [{"on": "transition", "name": "keep", "do": [{"action": "emit", "event": "kept"}]}, {"on": "transition", "name": "save", "do": [{"action": "emit", "event": "saved"}]},
           {"on": "create", "do": [{"action": "emit", "event": "made"}]}],
 "access": {"create": "TRUE", "transition": {"keep": "INGROUP(\"sales\")", "save": "INGROUP(\"sales\")"}},
 "rights": {"start": {"a": {"write": "TRUE"}}}}`)
	mustDefine(t, `{"name": "T", "variables": {"a": {"type": "int"}}, "states": {"initial": "draft", "list": ["draft"]}, "rights": {"start": {"a": {"write": "TRUE"}}}}`)
}

// TestMakingAndStaying_AWayInNamesTheMove is item 12: a create that an
// action or an inlet sends names a making of its class, takes create
// when it names none, and is refused at its definition when the class
// has none.
func TestMakingAndStaying_AWayInNamesTheMove(t *testing.T) {
	check := mustDefine(t, whitelistCheck)
	receipt := mustDefine(t, `{"name": "Receipt", "variables": {"n": {"type": "int"}}, "states": {"initial": "issued", "list": ["issued", "sent"]},
 "transitions": [{"name": "send_now", "from": "start", "to": "sent"}, {"name": "send", "from": "issued", "to": "sent"}]}`)
	env := Env{Classes: func(name string) (*Class, bool) {
		switch strings.ToUpper(name) {
		case "WHITELISTCHECK":
			return check, true
		case "RECEIPT":
			return receipt, true
		}
		return nil, false
	}}
	payment := func(action string) string {
		return `{"name": "Payment", "variables": {"nip": {"type": "text"}, "account": {"type": "text"}, "pay_day": {"type": "date"}, "amount": {"type": "money", "scale": 2}},
 "states": {"initial": "planned", "list": ["planned", "checking", "paid"], "final": ["paid"]},
 "transitions": [{"name": "large", "automatic": true, "from": "planned", "to": "checking", "guard": "amount >= 15000"},
                 {"name": "due", "from": "planned", "to": "checking", "after": "3d"}, {"name": "pay", "from": "checking", "to": "paid"}],
 "rules": [{"on": "enter", "state": "checking", "do": [` + action + `]}]}`
	}
	const values = `"values": {"nip": "nip", "account": "account", "day": "pay_day"}`
	cls, diags := DefineIn([]byte(payment(`{"action": "create", "class": "WhitelistCheck", "transition": "ask", `+values+`}`)), env)
	if len(diags) > 0 {
		t.Fatal(diags.Error())
	}
	if a := cls.Rules[0].Actions[0]; a.Name != ActionCreate || a.Target != "WhitelistCheck" || a.Transition != "ask" {
		t.Errorf("the create of the payment: %+v", a)
	}
	for name, c := range map[string]struct{ action, code, says string }{
		"no making named, and the class has no create": {`{"action": "create", "class": "WhitelistCheck", ` + values + `}`, CodeMissing, "keep_draft, ask"},
		"a transition that makes nothing":              {`{"action": "create", "class": "WhitelistCheck", "transition": "save", ` + values + `}`, CodeUnknownTransition, "keep_draft, ask"},
		"create, which the class has not":              {`{"action": "create", "class": "WhitelistCheck", "transition": "create", ` + values + `}`, CodeUnknownTransition, ""},
		"a transition that only leaves a state":        {`{"action": "create", "class": "Receipt", "transition": "send", "values": {"n": "1"}}`, CodeUnknownTransition, "create, send_now"},
	} {
		_, diags := DefineIn([]byte(payment(c.action)), env)
		if !hasDiag(diags, c.code, "/rules/0/do/0/transition") || !strings.Contains(diags.Error(), c.says) {
			t.Errorf("%s: want %s at /rules/0/do/0/transition saying %q, got:\n%s", name, c.code, c.says, diags.Error())
		}
	}
	// A class of today is made as before, by create, named or not, and by
	// a making it writes.
	for _, action := range []string{`{"action": "create", "class": "Receipt", "values": {"n": "1"}}`,
		`{"action": "create", "class": "Receipt", "transition": "create", "values": {"n": "1"}}`,
		`{"action": "create", "class": "Receipt", "transition": "send_now", "values": {"n": "1"}}`} {
		if _, diags := DefineIn([]byte(payment(action)), env); len(diags) > 0 {
			t.Errorf("%s: %s", action, diags.Error())
		}
	}
	// A stored definition is taken as written: its class may have been
	// defined again since, and the create is refused when it runs.
	lenient := env
	lenient.Lenient = true
	if _, diags := DefineIn([]byte(payment(`{"action": "create", "class": "WhitelistCheck", `+values+`}`)), lenient); len(diags) > 0 {
		t.Errorf("a stored class whose create names no making: %s", diags.Error())
	}

	// An inlet's create (ADR-0065) names the making the same way.
	inlet := func(object string) string {
		return `{"name": "bank.check", "as": "bank-in", "connection": {"name": "bank", "secrets": ["key"]},
 "proof": {"form": "shown", "header": "X-Key", "secret": "key"}, "command": "create", "object": ` + object + `}`
	}
	const fields = `"values": {"nip": "JSONVALUE(BODY, \"nip\")", "account": "JSONVALUE(BODY, \"account\")", "day": "DATEVALUE(JSONVALUE(BODY, \"day\"))"}`
	in, diags := DefineInlet([]byte(inlet(`{"class": "WhitelistCheck", "transition": "ask", `+fields+`}`)), env)
	if len(diags) > 0 {
		t.Fatal(diags.Error())
	}
	if in.Command != InletCreate || in.Transition != "ask" {
		t.Errorf("the inlet's create: %+v", in)
	}
	if _, diags := DefineInlet([]byte(inlet(`{"class": "WhitelistCheck", `+fields+`}`)), env); !hasDiag(diags, CodeMissing, "/object/transition") {
		t.Errorf("an inlet's create that names no making of a class without create: %s", diags.Error())
	}
	if _, diags := DefineInlet([]byte(inlet(`{"class": "WhitelistCheck", "transition": "correct", `+fields+`}`)), env); !hasDiag(diags, CodeUnknownTransition, "/object/transition") {
		t.Errorf("an inlet's create that names a transition that makes nothing: %s", diags.Error())
	}
	if in, diags := DefineInlet([]byte(inlet(`{"class": "Receipt", "values": {"n": "1"}}`)), env); len(diags) > 0 || in.Transition != "" {
		t.Errorf("an inlet's create of a class of today: %+v %s", in, diags.Error())
	}
	// A set still names none.
	set := strings.Replace(inlet(`{"class": "Receipt", "id": "JSONVALUE(BODY, \"id\")", "transition": "send", "values": {"n": "1"}}`), `"command": "create"`, `"command": "set"`, 1)
	if _, diags := DefineInlet([]byte(set), env); !hasDiag(diags, CodeNotAllowed, "/object/transition") {
		t.Errorf("an inlet's set that names a transition: %s", diags.Error())
	}
}
