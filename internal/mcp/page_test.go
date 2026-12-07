package mcp

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// conversationPage is the page of the cases, and a door that offers it.
const conversationPage = "<!DOCTYPE html><html><head><title>Acme</title></head><body>an invoice of Acme</body></html>"

func paged(t *testing.T, db *database, o Options) *Door {
	t.Helper()
	page := conversationPage
	o.Page = func() ([]byte, error) { return []byte(page), nil }
	return door(t, db, o)
}

// withClass is Acme as the cases have it, with the class of its
// invoices.
func withClass() *database {
	db := acme()
	db.answers["get_class"] = `{"class":{"name":"Invoice","version":3,"variables":{"total":{"type":"money","scale":2}}}}`
	return db
}

// The door says it can show a page, as the extension's overview prints
// it: in its greeting, and in server/discover; and only when it has one
// (ADR-0109, items 1, 2 and 7).
func TestTheDoorSaysItShowsAPage(t *testing.T) {
	d := paged(t, withClass(), Options{})
	a := talk(t, d,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{"extensions":{"io.modelcontextprotocol/ui":{"mimeTypes":["text/html;profile=mcp-app"]}}},"clientInfo":{"name":"ExampleClient","version":"1.0.0"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"server/discover","params":{`+modern+`}}`,
	)
	want := `{"extensions":{"io.modelcontextprotocol/ui":{}},"resources":{},"tools":{}}`
	for _, id := range []string{"1", "2"} {
		if got, _ := json.Marshal(a.result(t, id)["capabilities"]); string(got) != want {
			t.Errorf("request %s: the capabilities %s, want %s", id, got, want)
		}
	}
	plain := talk(t, door(t, acme(), Options{}), `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{}}}`)
	if got, _ := json.Marshal(plain.result(t, "1")["capabilities"]); string(got) != `{"tools":{}}` {
		t.Errorf("a door with no page says it can do %s", got)
	}
}

// show_document is listed as the extension's tools are, with the page
// it is shown on, and takes what get takes (ADR-0109, item 4).
func TestShowDocumentIsListed(t *testing.T) {
	d := paged(t, withClass(), Options{})
	a := talk(t, d, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{`+modern+`}}`)
	var show, get map[string]any
	for _, tl := range a.result(t, "1")["tools"].([]any) {
		switch tl.(map[string]any)["name"] {
		case ToolShowDocument:
			show = tl.(map[string]any)
		case "get":
			get = tl.(map[string]any)
		}
	}
	if show == nil || get == nil {
		t.Fatalf("the tools: %v", a.result(t, "1")["tools"])
	}
	if meta, _ := json.Marshal(show["_meta"]); string(meta) != `{"ui":{"resourceUri":"ui://fadodb/document"}}` {
		t.Errorf("the _meta of show_document: %s", meta)
	}
	if hints, _ := json.Marshal(show["annotations"]); string(hints) != `{"destructiveHint":false,"openWorldHint":false,"readOnlyHint":true}` {
		t.Errorf("the marks of show_document: %s", hints)
	}
	if s, g := mustJSON(show["inputSchema"]), mustJSON(get["inputSchema"]); s != g {
		t.Errorf("show_document takes %s, and get %s", s, g)
	}
	if _, has := get["_meta"]; has {
		t.Errorf("get is shown on a page: %v", get)
	}
	if !strings.Contains(d.says, "show_document shows a document to the person on the server's page") {
		t.Errorf("the sign says nothing of show_document: %s", d.says)
	}
	// A door with no page offers none, and refuses to be told to.
	if plain := door(t, acme(), Options{}); plain.tools[ToolShowDocument] || strings.Contains(plain.says, ToolShowDocument) {
		t.Error("a door with no page offers show_document")
	}
	if _, err := New(acme().send, Options{Only: []string{ToolShowDocument}}); err == nil {
		t.Error("a door with no page was told to offer show_document")
	}
}

func mustJSON(v any) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

// The page is read as the specification of resources prints it, in both
// forms; an address the door does not have is refused with the code of
// each form, and never with empty contents (ADR-0109, item 7).
func TestThePageIsRead(t *testing.T) {
	read := `"method":"resources/read","params":{"uri":"ui://fadodb/document"`
	page := conversationPage
	d := paged(t, withClass(), Options{})
	d.page = func() ([]byte, error) { return []byte(page), nil }
	a := talk(t, d,
		`{"jsonrpc":"2.0","id":1,"method":"resources/list","params":{`+modern+`}}`,
		`{"jsonrpc":"2.0","id":2,`+read+`,`+modern+`}}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"ui://fadodb/list",`+modern+`}}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/templates/list","params":{`+modern+`}}`,
	)
	listed := a.result(t, "1")
	if got := mustJSON(listed["resources"]); got != `[{"description":"The server's page that draws one document of the database, in its face, with the buttons the person may press, or the flow of a class as a chart","mimeType":"text/html;profile=mcp-app","name":"document","title":"A document, or the flow of a class","uri":"ui://fadodb/document"}]` ||
		listed["cacheScope"] != "public" || listed["ttlMs"] != float64(300000) || listed["resultType"] != "complete" {
		t.Errorf("resources/list: %v", listed)
	}
	r := a.result(t, "2")
	if got := mustJSON(r["contents"]); got != `[{"_meta":{"ui":{"csp":{},"prefersBorder":true}},"mimeType":"text/html;profile=mcp-app","text":"`+conversationPage+`","uri":"ui://fadodb/document"}]` {
		t.Errorf("the contents read: %s", got)
	}
	if r["resultType"] != "complete" || r["ttlMs"] != float64(300000) || r["cacheScope"] != "public" || mustJSON(r["_meta"]) != `{"io.modelcontextprotocol/serverInfo":{"name":"fadodb","title":"FadoDB","version":"0.6.0"}}` {
		t.Errorf("resources/read of the modern form: %v", r)
	}
	if code, message, data := a.failure(t, "3"); code != -32602 || message != "Resource not found" || data["uri"] != "ui://fadodb/list" {
		t.Errorf("an address the door does not have, modern: %d %s %v", code, message, data)
	}
	if templates := a.result(t, "4"); mustJSON(templates["resourceTemplates"]) != `[]` {
		t.Errorf("resources/templates/list: %v", templates)
	}

	// The greeted form: no hints of caching, and -32002 for an address
	// the door does not have. The file is read at each reading.
	page = "<!DOCTYPE html><html><body>a new page</body></html>"
	g := talk(t, d,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{}}}`,
		`{"jsonrpc":"2.0","id":2,`+read+`}}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"https://fado.acme.example/"}}`,
	)
	r = g.result(t, "2")
	if got := mustJSON(r); got != `{"contents":[{"_meta":{"ui":{"csp":{},"prefersBorder":true}},"mimeType":"text/html;profile=mcp-app","text":"<!DOCTYPE html><html><body>a new page</body></html>","uri":"ui://fadodb/document"}]}` {
		t.Errorf("resources/read of the greeted form: %s", got)
	}
	if code, _, data := g.failure(t, "3"); code != -32002 || data["uri"] != "https://fado.acme.example/" {
		t.Errorf("an address the door does not have, greeted: %d %v", code, data)
	}
	// A page that is gone is no resource, never empty contents.
	d.page = func() ([]byte, error) { return nil, errors.New("the folder has no conversation.html") }
	gone := talk(t, d, `{"jsonrpc":"2.0","id":1,`+read+`,`+modern+`}}`)
	if code, _, _ := gone.failure(t, "1"); code != -32602 {
		t.Errorf("a page that is gone: %d", code)
	}
}

// show_document reads as get does: its text is get's answer, and its
// structuredContent the document, its class and the server's address,
// for the page (ADR-0109, items 4 and 6). A refusal of get is its answer.
func TestShowDocumentReadsAsGetDoes(t *testing.T) {
	db := withClass()
	d := paged(t, db, Options{URL: "https://fado.acme.example"})
	a := talk(t, d,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"show_document","arguments":{"class":"Invoice","id":"FV/2026/11/0042"},`+modern+`}}`,
	)
	text, failed := a.text(t, "1")
	if failed || text != db.answers["get"] {
		t.Errorf("the text of show_document: %v %s", failed, text)
	}
	r := a.result(t, "1")
	want := `{"class":{"name":"Invoice","variables":{"total":{"scale":2,"type":"money"}},"version":3},"document":{"class":"Invoice","id":"FV/2026/11/0042","state":"review","values":{"total":"1250.50 PLN"}},"server":"https://fado.acme.example"}`
	if got := mustJSON(r["structuredContent"]); got != want {
		t.Errorf("the structuredContent:\n%s\nwant\n%s", got, want)
	}
	if !db.was(`get {"class":"Invoice","id":"FV/2026/11/0042"}`) || !db.was(`get_class {"name":"Invoice"}`) {
		t.Errorf("what was sent: %v", db.sent)
	}
	// A refusal of get.
	db.answers["get"] = `{"error":{"code":"unknown_document","message":"no document FV/2026/11/0099 of Invoice"}}`
	db.refused["get"] = true
	refused := talk(t, d, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"show_document","arguments":{"class":"Invoice","id":"FV/2026/11/0099"},`+modern+`}}`)
	if text, failed := refused.text(t, "1"); !failed || !strings.Contains(text, "unknown_document") || refused.result(t, "1")["structuredContent"] != nil {
		t.Errorf("a refusal: %v %s %v", failed, text, refused.result(t, "1"))
	}
}

// Over HTTP, the header Mcp-Name holds the address a resources/read asks
// for, as it holds the name of the tool a tools/call calls.
func TestTheNameOfAResourceInTheHeader(t *testing.T) {
	db := withClass()
	d, err := New(nil, Options{Version: "0.7.0", AtServer: true, Page: func() ([]byte, error) { return []byte(conversationPage), nil }})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"jsonrpc":"2.0","id":7,"method":"resources/read","params":{"uri":"ui://fadodb/document",` + modern + `}}`
	ok := post{version: Modern, method: "resources/read", name: "ui://fadodb/document", body: body}.to(d, db)
	if ok.Status != http.StatusOK || !strings.Contains(string(ok.Body), `"mimeType":"text/html;profile=mcp-app"`) {
		t.Errorf("a read with the header: %d %s", ok.Status, ok.Body)
	}
	wrong := post{version: Modern, method: "resources/read", name: "ui://fadodb/other", body: body}.to(d, db)
	if code, message, _ := readAnswer(t, wrong).failure(t, "7"); wrong.Status != http.StatusBadRequest || code != codeHeaderMismatch || !strings.Contains(message, "Mcp-Name") {
		t.Errorf("a read whose header says another address: %d %d %s", wrong.Status, code, message)
	}
	show := post{version: Modern, method: "tools/call", name: ToolShowDocument,
		body: `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"show_document","arguments":{"class":"Invoice","id":"FV/2026/11/0042"},` + modern + `}}`}.to(d, db)
	if r := readAnswer(t, show).result(t, "8"); show.Tool != ToolShowDocument || r["structuredContent"] == nil {
		t.Errorf("show_document over HTTP: %s %v", show.Tool, r)
	}
}

// An answer's own _meta is kept beside the door's in the modern form.
func TestAnAnswersOwnMetaIsKept(t *testing.T) {
	d := door(t, acme(), Options{})
	r := d.result(json.RawMessage("1"), true, map[string]any{"content": []any{}, "_meta": map[string]any{"io.example/seen": true}})
	if got := mustJSON(r.Result.(map[string]any)["_meta"]); got != `{"io.example/seen":true,"io.modelcontextprotocol/serverInfo":{"name":"fadodb","title":"FadoDB","version":"0.6.0"}}` {
		t.Errorf("the _meta of the answer: %s", got)
	}
}
