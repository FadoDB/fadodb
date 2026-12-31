package mcp

import (
	"context"
	"encoding/json"

	"github.com/FadoDB/fadodb/internal/command"
)

// A document shown in the conversation (ADR-0109). The agents' programs
// that show a page inside a conversation do it by MCP Apps, the
// extension io.modelcontextprotocol/ui: a page is a resource whose
// address begins ui://, of the kind text/html;profile=mcp-app, and a
// tool names it in _meta.ui.resourceUri of its entry in tools/list. The
// door offers one page, the server's own conversation.html, and one tool
// that shows a document on it; a second tool shows the flow of a class
// on the same page (ADR-0119, showflow.go). The engine writes no page
// and draws no face: the page is whoever made it, Studio's.

// The page and its tool.
const (
	// PageURI is the address of the one page the door offers.
	PageURI = "ui://fadodb/document"
	// PageKind is the kind of a page of MCP Apps, with no space.
	PageKind = "text/html;profile=mcp-app"
	// ToolShowDocument shows a document on the page.
	ToolShowDocument = "show_document"
	// extensionUI is the key of the extension, in the capabilities.
	extensionUI = "io.modelcontextprotocol/ui"
	// pageFor is how long an agent's program may keep the page, in
	// milliseconds: five minutes, after which a new page in the folder
	// is the page (ADR-0109, item 8).
	pageFor = 300_000
	// codeNotFound is the code of a resource the door does not have in
	// the greeted form; the modern form answers codeInvalidParams.
	codeNotFound = -32002
)

// showDocument is the tool, described as a command of the table is, so
// that an agent reads it as it reads the others. It takes what get
// takes and answers what get answers (ADR-0109, item 4).
var showDocument = func() *command.Command {
	get, _ := command.Lookup("get")
	return &command.Command{Name: ToolShowDocument, Mark: command.Reads,
		Does:   "Shows a document to the person, drawn on the server's page inside the conversation, where the agent's program shows pages; it reads the document as get does, with the same rights, and its text is what get answers. Use get to read a document for yourself.",
		Fields: get.Fields, Answer: get.Answer}
}()

// showSchema is what show_document takes: what get takes, all of it.
var showSchema = func() map[string]any {
	get, _ := command.Lookup("get")
	return get.Schema()
}()

// pageMeta is what the page asks of the frame it is shown in: nothing
// from outside, since it is whole in one file, and a border (ADR-0109,
// item 3).
var pageMeta = map[string]any{"ui": map[string]any{"csp": map[string]any{}, "prefersBorder": true}}

// capabilities are what the door says it can do, in its greeting and in
// server/discover: its tools, and with a page its resources and the
// extension that shows pages (ADR-0109, item 7).
func (d *Door) capabilities() map[string]any {
	caps := map[string]any{"tools": map[string]any{}}
	if d.page != nil {
		caps["resources"] = map[string]any{}
		caps["extensions"] = map[string]any{extensionUI: map[string]any{}}
	}
	return caps
}

// resources answers resources/list: the one page, or none. The page
// draws a document or the flow of a class, by what it is handed
// (ADR-0119, item 2); its address and its name stay as they were.
func (d *Door) resources(modern bool) map[string]any {
	list := []map[string]any{}
	if d.page != nil {
		list = append(list, map[string]any{
			"uri":         PageURI,
			"name":        "document",
			"title":       "A document, or the flow of a class",
			"description": "The server's page that draws one document of the database, in its face, with the buttons the person may press, or the flow of a class as a chart",
			"mimeType":    PageKind,
		})
	}
	result := map[string]any{"resources": list}
	if modern {
		result["ttlMs"], result["cacheScope"] = pageFor, "public"
	}
	return result
}

// templates answers resources/templates/list: the door has none.
func templates(modern bool) map[string]any {
	result := map[string]any{"resourceTemplates": []any{}}
	if modern {
		result["ttlMs"], result["cacheScope"] = pageFor, "public"
	}
	return result
}

// readPage answers resources/read: the page, read from its file now, or
// the failure of an address the door does not have. The page holds no
// one's data, so an agent's program may keep it for everybody.
func (d *Door) readPage(modern bool, uri string) (map[string]any, *failure) {
	notFound := func() *failure {
		code := codeNotFound
		if modern {
			code = codeInvalidParams
		}
		return &failure{Code: code, Message: "Resource not found", Data: map[string]any{"uri": uri}}
	}
	if d.page == nil || uri != PageURI {
		return nil, notFound()
	}
	text, err := d.page()
	if err != nil || len(text) == 0 {
		return nil, notFound()
	}
	result := map[string]any{"contents": []map[string]any{{
		"uri":      PageURI,
		"mimeType": PageKind,
		"text":     string(text),
		"_meta":    pageMeta,
	}}}
	if modern {
		result["ttlMs"], result["cacheScope"] = pageFor, "public"
	}
	return result, nil
}

// show runs show_document: get, and the class of the document, so that
// the page draws it. The text is what get answers; structuredContent
// holds the document and its class as get and get_class answer them, and
// the server's address, when it was given one, for the page's link to
// the server's own page of the document (ADR-0109, items 4 and 6). A
// refusal of get is the answer, as for get.
//
// A document of a sandbox is not shown: the buttons of the page send their
// commands to the server.
func (d *Door) show(ctx context.Context, send Send, object []byte) map[string]any {
	var asked map[string]json.RawMessage
	if json.Unmarshal(object, &asked) == nil && len(asked[command.InSandbox]) > 0 {
		return called(string(Refusal(command.CodeBadJSON, "/"+command.InSandbox, ToolShowDocument+" shows documents of the server alone, and takes no "+command.InSandbox,
			"get reads a document of a sandbox")), true)
	}
	answer, refused, err := send(ctx, "get", object)
	if err != nil {
		return called(noAnswer(ToolShowDocument, err), true)
	}
	text := string(trimmed(answer))
	if refused {
		return called(text, true)
	}
	var got struct {
		Document json.RawMessage `json:"document"`
	}
	if json.Unmarshal(answer, &got) != nil || len(got.Document) == 0 {
		return called(text, false)
	}
	var doc struct {
		Class string `json:"class"`
	}
	_ = json.Unmarshal(got.Document, &doc)
	structured := map[string]any{"document": got.Document}
	if doc.Class != "" {
		ask, _ := json.Marshal(map[string]string{"name": doc.Class})
		if def, refused, err := send(ctx, "get_class", ask); err == nil && !refused {
			var cls struct {
				Class json.RawMessage `json:"class"`
			}
			if json.Unmarshal(def, &cls) == nil && len(cls.Class) > 0 {
				structured["class"] = cls.Class
			}
		}
	}
	if d.url != "" {
		structured["server"] = d.url
	}
	result := called(text, false)
	result["structuredContent"] = structured
	return result
}

// trimmed is an answer without the space around it.
func trimmed(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == ' ' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}
