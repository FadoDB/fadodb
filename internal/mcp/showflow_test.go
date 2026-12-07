package mcp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// purchases is Acme with the class of its purchase requests, the flow
// of that class and the check of a draft, as get_class, flow and
// validate_class answer them.
func purchases() *database {
	db := acme()
	db.answers["get_class"] = `{"class":{"what":"class","name":"PurchaseRequest","version":2,"definition":{"name":"PurchaseRequest","states":{"initial":"draft","list":["draft","filed","approved"],"final":["approved"]},"transitions":[{"name":"file","from":"draft","to":"filed","guard":"amount > 0"},{"name":"approve","from":"filed","to":"approved"}]}}}`
	db.answers["flow"] = `{"flow":{"class":"PurchaseRequest","class_version":2,"created":3,"states":[{"name":"draft","initial":true,"documents":1},{"name":"filed","documents":2},{"name":"approved","final":true,"documents":0}],"transitions":[{"name":"file","from":"draft","to":"filed","moves":2}]}}`
	db.answers["validate_class"] = `{"diagnostics":[{"code":"unknown_state","path":"/transitions/1/to","message":"no state \"aproved\""}]}`
	return db
}

// The draft of the cases: the same class, with the name of a state
// misspelt, and a formula whose signs are to go on as they are written.
const purchaseDraft = `{"name":"PurchaseRequest","states":{"initial":"draft","list":["draft","filed","approved"],"final":["approved"]},"transitions":[{"name":"file","from":"draft","to":"filed","guard":"amount > 0 AND requester <> approver"},{"name":"approve","from":"filed","to":"aproved"}]}`

func callFlow(arguments string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"show_flow","arguments":` + arguments + `,` + modern + `}}`
}

// show_flow is listed after show_document, on the same page, with the
// marks of a tool that reads, and takes a class or a definition; the
// sign says so; a door with no page offers none (ADR-0119, items 1 to 3).
func TestShowFlowIsListed(t *testing.T) {
	d := paged(t, purchases(), Options{})
	a := talk(t, d, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{`+modern+`}}`)
	tools := a.result(t, "1")["tools"].([]any)
	var flow map[string]any
	at := map[string]int{}
	for i, tl := range tools {
		name, _ := tl.(map[string]any)["name"].(string)
		at[name] = i
		if name == ToolShowFlow {
			flow = tl.(map[string]any)
		}
	}
	if flow == nil {
		t.Fatalf("the tools: %v", tools)
	}
	if at[ToolShowFlow] != at[ToolShowDocument]+1 || at[ToolShowFlow] != len(tools)-1 {
		t.Errorf("show_flow is tool %d of %d, and show_document tool %d", at[ToolShowFlow], len(tools), at[ToolShowDocument])
	}
	if meta := mustJSON(flow["_meta"]); meta != `{"ui":{"resourceUri":"ui://fadodb/document"}}` {
		t.Errorf("the _meta of show_flow: %s", meta)
	}
	if hints := mustJSON(flow["annotations"]); hints != `{"destructiveHint":false,"openWorldHint":false,"readOnlyHint":true}` {
		t.Errorf("the marks of show_flow: %s", hints)
	}
	if flow["title"] != "Show flow" {
		t.Errorf("the title of show_flow: %v", flow["title"])
	}
	schema := flow["inputSchema"].(map[string]any)
	properties := schema["properties"].(map[string]any)
	if len(properties) != 2 || properties["class"].(map[string]any)["type"] != "string" || properties["definition"].(map[string]any)["type"] != "object" ||
		schema["additionalProperties"] != false || schema["required"] != nil {
		t.Errorf("show_flow takes %s", mustJSON(schema))
	}
	says, _ := flow["description"].(string)
	for _, want := range []string{"Give one of the two.", "Nothing is changed from the chart", "It answers class: ", "; diagnostics: "} {
		if !strings.Contains(says, want) {
			t.Errorf("the description of show_flow lacks %q: %s", want, says)
		}
	}
	// The sign: one sentence, after show_document's, and nothing before
	// it is moved.
	plain := door(t, purchases(), Options{})
	doc, flowSays := strings.Index(d.says, " show_document shows"), strings.Index(d.says, " show_flow shows the flow of a class to the person there as a chart")
	if doc < 0 || flowSays < doc || doc < 512 {
		t.Errorf("the sign: show_document at %d, show_flow at %d: %s", doc, flowSays, d.says)
	}
	if d.says[:512] != plain.says[:512] {
		t.Errorf("the first 512 characters of the sign changed with a page:\n%s\n%s", d.says[:512], plain.says[:512])
	}
	// A door with no page offers none, refuses to be told to, and does
	// not know the tool; a door told to offer only show_flow offers it.
	if plain.tools[ToolShowFlow] || strings.Contains(plain.says, ToolShowFlow) {
		t.Error("a door with no page offers show_flow")
	}
	if _, err := New(acme().send, Options{Only: []string{ToolShowFlow}}); err == nil || !strings.Contains(err.Error(), "conversation.html") {
		t.Errorf("a door with no page was told to offer show_flow: %v", err)
	}
	unknown := talk(t, plain, callFlow(`{"class":"PurchaseRequest"}`))
	if code, message, _ := unknown.failure(t, "1"); code != codeInvalidParams || !strings.Contains(message, "Unknown tool: show_flow") {
		t.Errorf("show_flow at a door with no page: %d %s", code, message)
	}
	only := paged(t, purchases(), Options{Only: []string{ToolShowFlow}})
	if !only.tools[ToolShowFlow] || only.tools[ToolShowDocument] || only.tools["get_class"] {
		t.Errorf("a door told to offer only show_flow offers %v", only.Tools())
	}
	if readOnly := paged(t, purchases(), Options{ReadOnly: true}); !readOnly.tools[ToolShowFlow] {
		t.Error("a door that offers only the tools that read does not offer show_flow")
	}
}

// For a class the database holds, the text of show_flow is what
// get_class answers, and the page is handed the class, its flow as the
// command flow answers it, and the server's address; never a document
// (ADR-0119, items 4 and 5). In both forms of the protocol.
func TestShowFlowOfAStoredClass(t *testing.T) {
	db := purchases()
	d := paged(t, db, Options{URL: "https://fado.acme.example"})
	want := `{"class":{"definition":{"name":"PurchaseRequest","states":{"final":["approved"],"initial":"draft","list":["draft","filed","approved"]},"transitions":[{"from":"draft","guard":"amount > 0","name":"file","to":"filed"},{"from":"filed","name":"approve","to":"approved"}]},"name":"PurchaseRequest","version":2,"what":"class"},` +
		`"flow":{"class":"PurchaseRequest","class_version":2,"created":3,"states":[{"documents":1,"initial":true,"name":"draft"},{"documents":2,"name":"filed"},{"documents":0,"final":true,"name":"approved"}],"transitions":[{"from":"draft","moves":2,"name":"file","to":"filed"}]},` +
		`"server":"https://fado.acme.example"}`
	for form, a := range map[string]answered{
		"modern": talk(t, d, callFlow(`{"class":"PurchaseRequest"}`)),
		"greeted": talk(t, d,
			`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{}}}`,
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"show_flow","arguments":{"class":"PurchaseRequest"}}}`),
	} {
		text, failed := a.text(t, "1")
		if failed || text != db.answers["get_class"] {
			t.Errorf("%s: the text of show_flow: %v %s", form, failed, text)
		}
		if got := mustJSON(a.result(t, "1")["structuredContent"]); got != want {
			t.Errorf("%s: the structuredContent:\n%s\nwant\n%s", form, got, want)
		}
	}
	if !db.was(`get_class {"name":"PurchaseRequest"}`) || !db.was(`flow {"class":"PurchaseRequest"}`) || db.was(`get {"class":"PurchaseRequest"}`) {
		t.Errorf("what was sent: %v", db.sent)
	}

	// A class with no states has no flow: flow refuses, and the page is
	// handed the class alone. So it is when no answer of flow comes
	// through. The text is get_class's each time, and no error.
	stateless := purchases()
	stateless.answers["flow"] = `{"error":{"code":"stateless","message":"Rates declares no states: it is a stateless application and has no flow"}}`
	stateless.refused["flow"] = true
	unreached := purchases()
	unreached.gone["flow"] = errors.New("the server was not reached")
	for name, db := range map[string]*database{"a class with no states": stateless, "flow not reached": unreached} {
		a := talk(t, paged(t, db, Options{}), callFlow(`{"class":"PurchaseRequest"}`))
		text, failed := a.text(t, "1")
		structured, _ := a.result(t, "1")["structuredContent"].(map[string]any)
		if failed || text != db.answers["get_class"] || len(structured) != 1 || structured["class"] == nil {
			t.Errorf("%s: %v %s %v", name, failed, text, structured)
		}
	}

	// A refusal of get_class is the answer, and the page is handed
	// nothing; flow is not asked.
	db = purchases()
	db.answers["get_class"] = `{"error":{"code":"unknown_class","message":"no class is named Purchase","path":"/name"}}`
	db.refused["get_class"] = true
	refused := talk(t, paged(t, db, Options{}), callFlow(`{"class":"Purchase"}`))
	if text, failed := refused.text(t, "1"); !failed || text != db.answers["get_class"] || refused.result(t, "1")["structuredContent"] != nil {
		t.Errorf("a refusal of get_class: %v %s %v", failed, text, refused.result(t, "1"))
	}
	if db.was(`flow {"class":"Purchase"}`) {
		t.Errorf("flow was asked of a class that is not there: %v", db.sent)
	}

	// No answer of get_class: the door's own refusal, which says that
	// asking again is safe.
	db = purchases()
	db.gone["get_class"] = errors.New("the server was not reached")
	gone := talk(t, paged(t, db, Options{}), callFlow(`{"class":"PurchaseRequest"}`))
	if text, failed := gone.text(t, "1"); !failed || !strings.Contains(text, `"code":"no_answer"`) || !strings.Contains(text, "the tool only reads, so nothing was changed: ask again") {
		t.Errorf("no answer of get_class: %v %s", failed, text)
	}
}

// For a definition, the text of show_flow is what validate_class
// answers, and the page is handed the definition as it was given and
// the findings; nothing is stored, and neither get_class nor flow is
// asked (ADR-0119, items 3 to 5).
func TestShowFlowOfADraft(t *testing.T) {
	db := purchases()
	d := paged(t, db, Options{URL: "https://fado.acme.example"})
	a := talk(t, d, callFlow(`{"definition": `+purchaseDraft+`}`))
	text, failed := a.text(t, "1")
	if failed || text != db.answers["validate_class"] {
		t.Errorf("the text of show_flow: %v %s", failed, text)
	}
	want := `{"class":{"definition":{"name":"PurchaseRequest","states":{"final":["approved"],"initial":"draft","list":["draft","filed","approved"]},"transitions":[{"from":"draft","guard":"amount > 0 AND requester <> approver","name":"file","to":"filed"},{"from":"filed","name":"approve","to":"aproved"}]}},` +
		`"findings":[{"code":"unknown_state","message":"no state \"aproved\"","path":"/transitions/1/to"}],` +
		`"server":"https://fado.acme.example"}`
	if got := mustJSON(a.result(t, "1")["structuredContent"]); got != want {
		t.Errorf("the structuredContent:\n%s\nwant\n%s", got, want)
	}
	// The definition is sent on as it was given, its formula unescaped.
	if !db.was(`validate_class {"definition":` + purchaseDraft + `}`) {
		t.Errorf("what was sent: %v", db.sent)
	}
	for _, sent := range db.sent {
		if !strings.HasPrefix(sent, "validate_class ") {
			t.Errorf("a draft was shown, and the door sent %s", sent)
		}
	}
	// A draft the check finds nothing in: an empty list of findings.
	db.answers["validate_class"] = `{"diagnostics":[]}`
	clean := talk(t, d, callFlow(`{"definition": `+purchaseDraft+`}`))
	if got := mustJSON(clean.result(t, "1")["structuredContent"].(map[string]any)["findings"]); got != `[]` {
		t.Errorf("the findings of a draft with none: %s", got)
	}
	// A refusal of validate_class is the answer.
	db.answers["validate_class"] = `{"error":{"code":"forbidden","message":"this door may not check a class"}}`
	db.refused["validate_class"] = true
	refused := talk(t, d, callFlow(`{"definition": `+purchaseDraft+`}`))
	if text, failed := refused.text(t, "1"); !failed || text != db.answers["validate_class"] || refused.result(t, "1")["structuredContent"] != nil {
		t.Errorf("a refusal of validate_class: %v %s", failed, text)
	}
}

// What show_flow does not take is refused by the door, in the form of a
// refusal of the database: bad_json, the place and a hint; and nothing
// is sent (ADR-0119, item 3).
func TestWhatShowFlowDoesNotTake(t *testing.T) {
	for _, c := range []struct{ arguments, path, message, hint string }{
		{`{}`, "", "show_flow needs class or definition, and neither was given", `{"class": "Invoice"}`},
		{`{"class": null, "definition": null}`, "", "neither was given", "give one of the two"},
		{`{"class": ""}`, "", "neither was given", "give one of the two"},
		{`{"class": "PurchaseRequest", "definition": ` + purchaseDraft + `}`, "/definition", "show_flow takes class or definition, and both were given", "give one of the two"},
		{`{"class": 7}`, "/class", "class is text: the name of a class", ""},
		{`{"definition": "PurchaseRequest"}`, "/definition", "definition is a JSON object", ""},
		{`{"definition": [` + purchaseDraft + `]}`, "/definition", "definition is a JSON object", ""},
		{`{"class": "PurchaseRequest", "id": "PR-1"}`, "/id", `show_flow takes no member "id"`, "it takes class or definition"},
		{`{"class": "PurchaseRequest", "class": "Invoice"}`, "/class", "class is given twice", "give each member once"},
	} {
		db := purchases()
		a := talk(t, paged(t, db, Options{}), callFlow(c.arguments))
		text, failed := a.text(t, "1")
		var refusal struct {
			Error struct{ Code, Path, Message, Hint string } `json:"error"`
		}
		if err := json.Unmarshal([]byte(text), &refusal); err != nil {
			t.Fatalf("%s: the refusal is not JSON: %s", c.arguments, text)
		}
		e := refusal.Error
		if !failed || e.Code != "bad_json" || !strings.Contains(e.Message, c.message) || !strings.Contains(e.Hint, c.hint) || e.Path != c.path {
			t.Errorf("%s: %v %s", c.arguments, failed, text)
		}
		if a.result(t, "1")["structuredContent"] != nil || len(db.sent) != 0 {
			t.Errorf("%s: the page was handed %v, and the door sent %v", c.arguments, a.result(t, "1")["structuredContent"], db.sent)
		}
	}
}

// Over HTTP the header Mcp-Name names show_flow as it names any tool,
// and the call is the caller's own.
func TestShowFlowOverHTTP(t *testing.T) {
	db := purchases()
	d, err := New(nil, Options{Version: "0.11.0", AtServer: true, URL: "https://fado.acme.example", Page: func() ([]byte, error) { return []byte(conversationPage), nil }})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"show_flow","arguments":{"definition":` + purchaseDraft + `},` + modern + `}}`
	shown := post{version: Modern, method: "tools/call", name: ToolShowFlow, body: body}.to(d, db)
	r := readAnswer(t, shown).result(t, "8")
	structured, _ := r["structuredContent"].(map[string]any)
	if shown.Status != http.StatusOK || shown.Tool != ToolShowFlow || structured["findings"] == nil || structured["document"] != nil || structured["server"] != "https://fado.acme.example" {
		t.Errorf("show_flow over HTTP: %d %s %v", shown.Status, shown.Tool, r)
	}
	wrong := post{version: Modern, method: "tools/call", name: ToolShowDocument, body: body}.to(d, db)
	if code, message, _ := readAnswer(t, wrong).failure(t, "8"); wrong.Status != http.StatusBadRequest || code != codeHeaderMismatch || !strings.Contains(message, "Mcp-Name") {
		t.Errorf("show_flow under another tool's name in the header: %d %d %s", wrong.Status, code, message)
	}
}
