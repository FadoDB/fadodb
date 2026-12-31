package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The chapter's "A flow shown in the conversation" (ADR-0119), played
// against a server whose folder of pages holds conversation.html:
// show_flow as it is listed; the draft the chapter shows, which is the
// class of the guide's case, word for word; a finding; the class once
// it is defined, with the numbers each person is shown; and what the
// door refuses.
func TestTheChapterOnAFlowShown(t *testing.T) {
	chapter := doorChapter(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "acme.fado")
	for _, args := range [][]string{
		{"init", path},
		{"user", "add", "olga", "--kind", "person", "--system", "administrators", "--system", "designers", "--group", "hr", "--db", path},
		{"user", "add", "ann", "--kind", "person", "--db", path},
		{"user", "add", "bob", "--kind", "person", "--db", path},
		{"user", "add", "cecilia", "--kind", "person", "--db", path},
	} {
		if code, _, said := tool(args...); code != 0 {
			t.Fatalf("%v: exit %d\n%s", args, code, said)
		}
	}
	keys := map[string]string{}
	for _, who := range []string{"olga", "ann", "bob", "cecilia"} {
		_, key, _ := tool("key", "new", who, "--db", path)
		keys[who] = strings.TrimSpace(key)
	}
	pages := filepath.Join(dir, "pages")
	if err := os.MkdirAll(pages, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"conversation.html", "index.html"} {
		if err := os.WriteFile(filepath.Join(pages, name), []byte("<!DOCTYPE html><html><body>Acme</body></html>"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	settings := filepath.Join(dir, "acme.json")
	if err := os.WriteFile(settings, []byte(`{"url": "https://fado.acme.example"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	addr, _, stop := serving(t, "--listen", "127.0.0.1:0", "--pages", pages, "--settings", settings, path)
	defer stop()
	base := "http://" + addr
	web := &http.Client{Timeout: 10 * time.Second}
	command := func(who, name, object string) string {
		t.Helper()
		code, body := ask(t, web, "POST", base+"/v1/"+name, keys[who], object)
		if code != 200 {
			t.Fatalf("%s as %s: %d %s", name, who, code, body)
		}
		return body
	}
	toDoor := func(who, method, name, params string) map[string]any {
		t.Helper()
		req, _ := http.NewRequest("POST", base+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":3,"method":"`+method+`","params":{`+params+`"_meta":`+modernMeta+`}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+keys[who])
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
		result, ok := got["result"].(map[string]any)
		if !ok {
			t.Fatalf("%s: no result: %s", method, text)
		}
		return result
	}
	// call sends a call of the chapter, or one made here, as somebody,
	// and answers the text, whether it is an error, and what the page is
	// handed.
	call := func(who, name, arguments string) (string, bool, map[string]any) {
		t.Helper()
		r := toDoor(who, "tools/call", name, `"name":"`+name+`","arguments":`+arguments+`,`)
		text := r["content"].([]any)[0].(map[string]any)["text"].(string)
		structured, _ := r["structuredContent"].(map[string]any)
		return strings.TrimSpace(text), r["isError"] == true, structured
	}
	shown := func(mark string) (name, arguments string) {
		t.Helper()
		var c struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal([]byte(blockOf(t, chapter, mark)), &c); err != nil {
			t.Fatalf("the block %q is no call: %v", mark, err)
		}
		return c.Name, string(c.Arguments)
	}
	same := func(a, b string) bool {
		var x, y any
		return json.Unmarshal([]byte(a), &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
	}

	// show_flow as it is listed: each member the chapter shows, and it
	// comes after show_document.
	var listed map[string]any
	_ = json.Unmarshal([]byte(blockOf(t, chapter, "show_flow, listed")), &listed)
	var tl map[string]any
	names := []string{}
	for _, one := range toDoor("olga", "tools/list", "", "")["tools"].([]any) {
		names = append(names, one.(map[string]any)["name"].(string))
		if names[len(names)-1] == "show_flow" {
			tl = one.(map[string]any)
		}
	}
	if n := len(names); n < 2 || names[n-2] != "show_document" || names[n-1] != "show_flow" {
		t.Fatalf("the last tools: %v", names)
	}
	for k, v := range listed {
		if !reflect.DeepEqual(tl[k], v) {
			t.Errorf("show_flow's %s is %v, and the chapter shows %v", k, tl[k], v)
		}
	}

	// Acme's table People, as the guide's page of the case shows it, and
	// who is whose manager.
	guide, err := os.ReadFile(filepath.Join("..", "..", "skills", "fadodb-design", "shapes", "a-decision.md"))
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```json\n(.*?)\n```").FindAllStringSubmatch(strings.ReplaceAll(string(guide), "\r\n", "\n"), -1)
	if len(blocks) < 2 || !strings.Contains(blocks[0][1], `"name": "People"`) || !strings.Contains(blocks[1][1], `"name": "PurchaseRequest"`) {
		t.Fatalf("the guide's page of the case no longer shows People and then PurchaseRequest")
	}
	command("olga", "define_table", `{"definition": `+blocks[0][1]+`}`)
	command("olga", "import_rows", `{"table": "People", "rows": [{"login": "ann", "name": "Ann", "manager": "bob"}, {"login": "bob", "name": "Bob", "manager": "cecilia"}, {"login": "cecilia", "name": "Cecilia", "manager": "cecilia"}]}`)

	// The draft: the chapter shows the class of the guide's case, whole.
	name, arguments := shown("show_flow: the draft")
	var draft struct {
		Definition json.RawMessage `json:"definition"`
	}
	if err := json.Unmarshal([]byte(arguments), &draft); err != nil || name != "show_flow" {
		t.Fatalf("the draft the chapter shows: %s %v", name, err)
	}
	if !same(string(draft.Definition), blocks[1][1]) {
		t.Error("the class the chapter shows is no longer the class of the guide's case")
	}
	text, failed, structured := call("olga", name, arguments)
	if checked := command("olga", "validate_class", arguments); failed || text != checked || !same(text, `{"diagnostics":[]}`) {
		t.Errorf("the text of show_flow for the draft: %v %s\nvalidate_class answers %s", failed, text, checked)
	}
	handed, _ := json.Marshal(structured["class"])
	if findings, _ := json.Marshal(structured["findings"]); !same(string(handed), `{"definition":`+string(draft.Definition)+`}`) || string(findings) != `[]` ||
		structured["server"] != "https://fado.acme.example" || len(structured) != 3 {
		t.Errorf("what the page is handed for the draft: %v", structured)
	}
	for _, line := range []string{
		`"content": [{"type": "text", "text": "{\"diagnostics\":[]}"}]`,
		`"class":    {"definition": {"name": "PurchaseRequest", "label": "Purchase request", …}}`,
		`"findings": []`,
		`"server":   "https://fado.acme.example"`,
	} {
		if !strings.Contains(blockOf(t, chapter, "show_flow: the draft, the answer"), line) {
			t.Errorf("the chapter's answer for the draft does not show %s", line)
		}
	}
	// Nothing was stored.
	if code, body := ask(t, web, "POST", base+"/v1/get_class", keys["olga"], `{"name": "PurchaseRequest"}`); code == 200 || !strings.Contains(body, "unknown_class") {
		t.Errorf("a draft was shown, and the class is there: %d %s", code, body)
	}

	// A finding: the state approve leads to, misspelt.
	misspelt := strings.Replace(arguments, `"to": "approved"`, `"to": "aproved"`, 1)
	if misspelt == arguments {
		t.Fatal("the draft has no transition to approved to misspell")
	}
	text, failed, structured = call("olga", name, misspelt)
	found, _ := structured["findings"].([]any)
	if failed || len(found) != 1 || !same(text, command("olga", "validate_class", misspelt)) {
		t.Fatalf("a misspelt state: %v %s %v", failed, text, structured["findings"])
	}
	if finding, _ := json.Marshal(found[0]); !same(string(finding), blockOf(t, chapter, "show_flow: a finding")) {
		t.Errorf("the finding is %s, and the chapter shows %s", finding, blockOf(t, chapter, "show_flow: a finding"))
	}

	// Dan confirms, the class is defined; Ann writes three requests and
	// files two.
	command("olga", "define_class", arguments)
	for _, id := range []string{"PR-1", "PR-2", "PR-3"} {
		command("ann", "create", `{"class": "PurchaseRequest", "id": "`+id+`", "values": {"what": "A laptop", "amount": "2400.00 PLN"}}`)
	}
	for _, id := range []string{"PR-1", "PR-2"} {
		command("ann", "transition", `{"class": "PurchaseRequest", "id": "`+id+`", "transition": "file"}`)
	}

	// The class, as Bob is shown it: the text is get_class's, and the
	// page is handed the class and the flow of the documents Bob reads.
	name, arguments = shown("show_flow: the class")
	numbers := func(structured map[string]any) (documents, moves []float64) {
		t.Helper()
		flow, ok := structured["flow"].(map[string]any)
		if !ok {
			t.Fatalf("no flow: %v", structured)
		}
		for _, s := range flow["states"].([]any) {
			documents = append(documents, s.(map[string]any)["documents"].(float64))
		}
		for _, tr := range flow["transitions"].([]any) {
			moves = append(moves, tr.(map[string]any)["moves"].(float64))
		}
		return documents, moves
	}
	text, failed, structured = call("bob", name, arguments)
	if failed || text != command("bob", "get_class", `{"name": "PurchaseRequest"}`) {
		t.Errorf("the text of show_flow for the class: %v %s", failed, text)
	}
	class, _ := structured["class"].(map[string]any)
	if got, _ := json.Marshal(class["definition"]); class["name"] != "PurchaseRequest" || class["version"] != float64(1) || !same(string(got), string(draft.Definition)) {
		t.Errorf("the class the page is handed: %v", class)
	}
	if _, document := structured["document"]; document || structured["server"] != "https://fado.acme.example" || len(structured) != 3 {
		t.Errorf("what the page is handed for the class: %v", keysOfMap(structured))
	}
	if documents, moves := numbers(structured); !reflect.DeepEqual(documents, []float64{1, 2, 0, 0}) || !reflect.DeepEqual(moves, []float64{2, 0, 0, 3, 0, 0}) ||
		structured["flow"].(map[string]any)["created"] != float64(3) {
		t.Errorf("the flow Bob is shown: %v in the states, %v moves", documents, moves)
	}
	answer := blockOf(t, chapter, "show_flow: the class, the answer")
	for _, line := range []string{
		`"class":  {"name": "PurchaseRequest", "version": 1, "definition": {"name": "PurchaseRequest", …}, …}`,
		`"flow":   {"class": "PurchaseRequest", "class_version": 1, "created": 3,`,
		`{"name": "draft", "initial": true, "documents": 1, …}`,
		`{"name": "filed", "documents": 2, …}`,
		`{"name": "approved", "final": true, "documents": 0, …}`,
		`{"name": "refused", "final": true, "documents": 0, …}`,
		`{"name": "file", "from": "draft", "to": "filed", "moves": 2}`,
		`{"name": "approve", "from": "filed", "to": "approved", "moves": 0}`,
		`{"name": "refuse", "from": "filed", "to": "refused", "moves": 0}`,
		// The two moves the class has without writing them (ADR-0131).
		`{"name": "create", "from": "start", "to": "draft", "moves": 3}`,
		`{"name": "save", "from": "draft", "moves": 0}`,
		`{"name": "save", "from": "filed", "moves": 0}`,
		`"server": "https://fado.acme.example"`,
	} {
		if !strings.Contains(answer, line) {
			t.Errorf("the chapter's answer for the class does not show %s", line)
		}
	}
	// The numbers are the caller's: Cecilia reads none of Ann's requests.
	_, failed, structured = call("cecilia", name, arguments)
	if documents, moves := numbers(structured); failed || !reflect.DeepEqual(documents, []float64{0, 0, 0, 0}) || !reflect.DeepEqual(moves, []float64{0, 0, 0, 0, 0, 0}) {
		t.Errorf("the flow Cecilia is shown: %v in the states, %v moves", documents, moves)
	}

	// A class with no states has no flow: the page is handed the class
	// alone.
	command("olga", "define_class", `{"definition": {"name": "Sum", "variables": {"a": {"type": "number"}, "b": {"type": "number"}, "total": {"formula": "a + b"}}}}`)
	text, failed, structured = call("olga", "show_flow", `{"class": "Sum"}`)
	if _, flow := structured["flow"]; failed || flow || len(structured) != 2 || text != command("olga", "get_class", `{"name": "Sum"}`) {
		t.Errorf("a class with no states: %v %s %v", failed, text, keysOfMap(structured))
	}
	// A refusal of get_class is the answer.
	if text, failed, structured = call("olga", "show_flow", `{"class": "Purchase"}`); !failed || !strings.Contains(text, "unknown_class") || structured != nil {
		t.Errorf("a class that is not there: %v %s %v", failed, text, structured)
	}

	// What the door refuses, as the chapter shows it.
	name, arguments = shown("show_flow: neither")
	text, failed, structured = call("olga", name, arguments)
	if !failed || structured != nil || !same(text, blockOf(t, chapter, "show_flow: neither, the answer")) {
		t.Errorf("neither a class nor a definition: %v %s\nthe chapter shows %s", failed, text, blockOf(t, chapter, "show_flow: neither, the answer"))
	}
}

// keysOfMap are the names of the members of an object, in no order, for
// a test's words.
func keysOfMap(m map[string]any) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	return names
}
