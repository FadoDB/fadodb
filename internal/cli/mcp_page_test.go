package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The chapter's "A document shown in the conversation" (ADR-0109),
// played against a server whose folder of pages holds conversation.html:
// the capabilities, show_document as it is listed, the page as it is
// read, and what show_document answers, with the server's address from
// its settings; and a new page in the folder is the page at the next
// reading.
func TestTheChapterOnADocumentShown(t *testing.T) {
	chapter := doorChapter(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "acme.fado")
	for _, args := range [][]string{
		{"init", path},
		{"user", "add", "olga", "--kind", "person", "--system", "administrators", "--system", "designers", "--db", path},
	} {
		if code, _, said := tool(args...); code != 0 {
			t.Fatalf("%v: exit %d\n%s", args, code, said)
		}
	}
	_, key, _ := tool("key", "new", "olga", "--db", path)
	key = strings.TrimSpace(key)
	// The page the chapter shows, in the folder of pages.
	var answer map[string]any
	if err := json.Unmarshal([]byte(blockOf(t, chapter, "the page, the answer")), &answer); err != nil {
		t.Fatal(err)
	}
	page := answer["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)["text"].(string)
	pages := filepath.Join(dir, "pages")
	if err := os.MkdirAll(pages, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pages, "conversation.html"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pages, "index.html"), []byte("<!DOCTYPE html><html><body>Acme</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(dir, "acme.json")
	if err := os.WriteFile(settings, []byte(`{"url": "https://fado.acme.example"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	addr, _, stop := serving(t, "--listen", "127.0.0.1:0", "--pages", pages, "--settings", settings, path)
	defer stop()
	base := "http://" + addr
	web := &http.Client{Timeout: 10 * time.Second}
	toDoor := func(body, method, name string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest("POST", base+"/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("MCP-Protocol-Version", "2026-07-28")
		req.Header.Set("Mcp-Method", method)
		if name != "" {
			req.Header.Set("Mcp-Name", name)
		}
		resp, err := web.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		text, _ := io.ReadAll(resp.Body)
		var got map[string]any
		if err := json.Unmarshal(text, &got); err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", method, resp.StatusCode, text)
		}
		return got
	}
	result := func(got map[string]any) map[string]any {
		t.Helper()
		r, ok := got["result"].(map[string]any)
		if !ok {
			t.Fatalf("no result: %v", got)
		}
		return r
	}

	// The capabilities.
	var caps any
	_ = json.Unmarshal([]byte(blockOf(t, chapter, "a page, the capabilities")), &caps)
	discovered := result(toDoor(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{"_meta":`+modernMeta+`}}`, "server/discover", ""))
	if !reflect.DeepEqual(discovered["capabilities"], caps) {
		t.Errorf("the capabilities: %v, the chapter shows %v", discovered["capabilities"], caps)
	}
	// show_document as it is listed: each member the chapter shows.
	var listed map[string]any
	_ = json.Unmarshal([]byte(blockOf(t, chapter, "show_document, listed")), &listed)
	var shown map[string]any
	for _, tl := range result(toDoor(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{"_meta":`+modernMeta+`}}`, "tools/list", ""))["tools"].([]any) {
		if tl.(map[string]any)["name"] == "show_document" {
			shown = tl.(map[string]any)
		}
	}
	for k, v := range listed {
		if !reflect.DeepEqual(shown[k], v) {
			t.Errorf("show_document's %s is %v, and the chapter shows %v", k, shown[k], v)
		}
	}
	// The page as the chapter reads it, and its answer, but the version
	// of the program.
	read := blockOf(t, chapter, "the page, read")
	got := toDoor(read, "resources/read", "ui://fadodb/document")
	got["result"].(map[string]any)["_meta"].(map[string]any)["io.modelcontextprotocol/serverInfo"].(map[string]any)["version"] = "…"
	if !reflect.DeepEqual(got, answer) {
		t.Errorf("the page read:\n%v\nthe chapter shows\n%v", got, answer)
	}
	// A new page in the folder is the page at the next reading.
	if err := os.WriteFile(filepath.Join(pages, "conversation.html"), []byte("<!DOCTYPE html><html><body>a new face</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	again := result(toDoor(read, "resources/read", "ui://fadodb/document"))
	if text := again["contents"].([]any)[0].(map[string]any)["text"]; text != "<!DOCTYPE html><html><body>a new face</body></html>" {
		t.Errorf("the page after it changed: %v", text)
	}

	// show_document answers what get answers, and for the page the
	// document, its class and the server's address.
	if code, body := ask(t, web, "POST", base+"/v1/define_class", key, `{"definition": {"name": "Invoice", "variables": {"total": {"type": "money", "scale": 2}},
 "states": {"initial": "review", "list": ["review", "approved"]}, "transitions": [{"name": "approve", "from": "review", "to": "approved"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}`); code != 200 {
		t.Fatalf("define_class: %d %s", code, body)
	}
	if code, body := ask(t, web, "POST", base+"/v1/create", key, `{"class": "Invoice", "id": "FV/2026/11/0042", "values": {"total": "1250.50 PLN"}}`); code != 200 {
		t.Fatalf("create: %d %s", code, body)
	}
	_, gotten := ask(t, web, "POST", base+"/v1/get", key, `{"class": "Invoice", "id": "FV/2026/11/0042"}`)
	called := result(toDoor(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"show_document","arguments":{"class":"Invoice","id":"FV/2026/11/0042"},"_meta":`+modernMeta+`}}`, "tools/call", "show_document"))
	content := called["content"].([]any)[0].(map[string]any)["text"]
	if strings.TrimSpace(content.(string)) != strings.TrimSpace(gotten) || called["isError"] != false {
		t.Errorf("the text of show_document: %v\nget answers %s", content, gotten)
	}
	structured, _ := called["structuredContent"].(map[string]any)
	if structured["server"] != "https://fado.acme.example" || structured["document"].(map[string]any)["id"] != "FV/2026/11/0042" ||
		structured["class"].(map[string]any)["name"] != "Invoice" || len(structured) != 3 {
		t.Errorf("the structuredContent: %v", structured)
	}
	if !strings.Contains(chapter, `"server":   "https://fado.acme.example"`) {
		t.Error("the chapter does not show the server's address in the answer")
	}
}
