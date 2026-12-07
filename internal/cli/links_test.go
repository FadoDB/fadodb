package cli

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The chapter's "Where a document opens" (ADR-0111), played against a
// served database: with the chapter's links.json in the folder of pages
// and the url of amber in the settings, the document get answers holds
// the link the chapter shows, an id with a slash is one part of it, a
// document of a class of no app opens where the file says, and
// show_document's text holds the link too. Without the url, or without
// the file, no answer gives one; a file that does not read stops the
// server.
func TestTheChapterOnWhereADocumentOpens(t *testing.T) {
	chapter := fromTheManual(t, "serving-a-database.md")
	dir := t.TempDir()
	path := filepath.Join(dir, "amber.fado")
	for _, args := range [][]string{
		{"init", path},
		{"user", "add", "ann", "--kind", "person", "--system", "administrators", "--system", "designers", "--db", path},
	} {
		if code, _, said := tool(args...); code != 0 {
			t.Fatalf("%v: exit %d\n%s", args, code, said)
		}
	}
	_, key, _ := tool("key", "new", "ann", "--db", path)
	key = strings.TrimSpace(key)
	folder := func(name, links string) string {
		t.Helper()
		pages := filepath.Join(dir, name)
		if err := os.MkdirAll(pages, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pages, "index.html"), []byte("<!DOCTYPE html><html><body>Amber</body></html>"), 0o600); err != nil {
			t.Fatal(err)
		}
		if links != "" {
			if err := os.WriteFile(filepath.Join(pages, "links.json"), []byte(links), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return pages
	}
	settings := filepath.Join(dir, "amber.json")
	if err := os.WriteFile(settings, []byte(`{"url": "https://amber-ballad-27.fadodb.app"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	withLinks := folder("studio", blockOf(t, chapter, "links.json"))
	if err := os.WriteFile(filepath.Join(withLinks, "conversation.html"), []byte("<!DOCTYPE html><html><body>an order</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	web := &http.Client{Timeout: 10 * time.Second}
	documentOf := func(base, class, id string) map[string]any {
		t.Helper()
		_, body := ask(t, web, "POST", base+"/v1/get", key, `{"class": "`+class+`", "id": "`+id+`"}`)
		var got map[string]any
		if err := json.Unmarshal([]byte(body), &got); err != nil || got["document"] == nil {
			t.Fatalf("get %s %s: %s", class, id, body)
		}
		return got["document"].(map[string]any)
	}

	addr, said, stop := serving(t, "--listen", "127.0.0.1:0", "--pages", withLinks, "--settings", settings, path)
	base := "http://" + addr
	if !strings.Contains(said.String(), "every answer that holds a document gives its link, as https://amber-ballad-27.fadodb.app/people.html#/{app}/{class}/{id}") {
		t.Errorf("the server does not say where documents open:\n%s", said)
	}
	for _, c := range []struct{ command, object string }{
		{"define_app", `{"definition": {"name": "Sales"}}`},
		{"define_class", `{"definition": {"name": "Order", "app": "Sales", "variables": {"what": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]},
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}`},
		{"define_class", `{"definition": {"name": "Note", "variables": {"what": {"type": "text"}}, "states": {"initial": "kept", "list": ["kept"]},
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}`},
		{"create", `{"class": "Order", "id": "ORD-24001", "values": {"what": "a sofa"}}`},
		{"create", `{"class": "Order", "id": "ORD/24003", "values": {}}`},
		{"create", `{"class": "Note", "id": "N-1", "values": {}}`},
	} {
		if code, body := ask(t, web, "POST", base+"/v1/"+c.command, key, c.object); code != 200 {
			t.Fatalf("%s: %d %s", c.command, code, body)
		}
	}
	var shown map[string]any
	if err := json.Unmarshal([]byte(blockOf(t, chapter, "a document with its link")), &shown); err != nil {
		t.Fatal(err)
	}
	got := documentOf(base, "Order", "ORD-24001")
	for k, v := range shown["document"].(map[string]any) {
		if got[k] != v {
			t.Errorf("the order's %s is %v, and the chapter shows %v", k, got[k], v)
		}
	}
	if link := documentOf(base, "Order", "ORD/24003")["link"]; link != "https://amber-ballad-27.fadodb.app/people.html#/Sales/Order/ORD%2F24003" {
		t.Errorf("an id with a slash: %v", link)
	}
	if link := documentOf(base, "Note", "N-1")["link"]; link != "https://amber-ballad-27.fadodb.app/people.html#/Note/N-1" {
		t.Errorf("a document of a class of no app: %v", link)
	}
	// show_document: the text the model reads holds the link, and so
	// does the document the page is given.
	req, _ := http.NewRequest("POST", base+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"show_document","arguments":{"class":"Order","id":"ORD-24001"},"_meta":`+modernMeta+`}}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", "show_document")
	resp, err := web.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var door map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&door)
	resp.Body.Close()
	result, _ := door["result"].(map[string]any)
	if result == nil {
		t.Fatalf("show_document: %v", door)
	}
	text, _ := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, `"link":"https://amber-ballad-27.fadodb.app/people.html#/Sales/Order/ORD-24001"`) {
		t.Errorf("the text the model reads has no link:\n%s", text)
	}
	if page := result["structuredContent"].(map[string]any)["document"].(map[string]any); page["link"] != "https://amber-ballad-27.fadodb.app/people.html#/Sales/Order/ORD-24001" {
		t.Errorf("the page's document has the link %v", page["link"])
	}
	stop()

	// Without the url, and without the file, no answer gives a link.
	addr, said, stop = serving(t, "--listen", "127.0.0.1:0", "--pages", withLinks, path)
	if link, ok := documentOf("http://"+addr, "Order", "ORD-24001")["link"]; ok {
		t.Errorf("a server without url gave the link %v", link)
	}
	if !strings.Contains(said.String(), "the settings give no url: no answer gives a link; a message to a phone opens the document all the same, from the page the phone was added on") {
		t.Errorf("a server without url does not say it gives no link, and that a phone opens the document all the same:\n%s", said)
	}
	stop()
	// What the server then gives the database: no whole address, and the
	// address within the pages, which a message to a phone carries
	// (ADR-0118, item 8). With the url, both.
	if links, linked, err := documentLinks(withLinks, ""); err != nil || !linked || links.Document != "" || links.NoApp != "" ||
		links.Within != "people.html#/{app}/{class}/{id}" || links.WithinNoApp != "people.html#/{class}/{id}" {
		t.Errorf("without url the folder gives %+v, %v, %v", links, linked, err)
	}
	if links, _, err := documentLinks(withLinks, "https://amber-ballad-27.fadodb.app/"); err != nil || links.Document != "https://amber-ballad-27.fadodb.app/people.html#/{app}/{class}/{id}" ||
		links.Within != "people.html#/{app}/{class}/{id}" || links.WithinNoApp != "people.html#/{class}/{id}" {
		t.Errorf("with url the folder gives %+v, %v", links, err)
	}
	// A server whose phones are off says nothing of phones.
	quiet := filepath.Join(t.TempDir(), "quiet.json")
	if err := os.WriteFile(quiet, []byte(`{"notify": {"push": false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, said, stop = serving(t, "--listen", "127.0.0.1:0", "--pages", withLinks, "--settings", quiet, path)
	if text := said.String(); !strings.Contains(text, "the settings give no url: no answer gives a link\n") || strings.Contains(text, "a message to a phone") {
		t.Errorf("a server without url whose phones are off says:\n%s", text)
	}
	stop()
	addr, _, stop = serving(t, "--listen", "127.0.0.1:0", "--pages", folder("bare", ""), "--settings", settings, path)
	if link, ok := documentOf("http://"+addr, "Order", "ORD-24001")["link"]; ok {
		t.Errorf("a server without links.json gave the link %v", link)
	}
	stop()

	// A file that does not read stops the server, which says why.
	for name, links := range map[string]string{
		"nothing":  `{"page": "people.html#/{id}"}`,
		"no id":    `{"document": "people.html#/{app}/{class}"}`,
		"a hole":   `{"document": "people.html#/{kind}/{id}"}`,
		"whole":    `{"document": "https://elsewhere.example/{id}"}`,
		"no json":  `document: people.html`,
		"no app's": `{"document": "people.html#/{app}/{class}/{id}", "document_of_no_app": "people.html#/{app}/{id}"}`,
	} {
		code, _, said := tool("serve", "--listen", "127.0.0.1:0", "--pages", folder(strings.ReplaceAll(name, " ", "-"), links), "--settings", settings, path)
		if code != 2 || !strings.Contains(said, "links.json") {
			t.Errorf("links.json with %s: exit %d\n%s", name, code, said)
		}
	}
}
