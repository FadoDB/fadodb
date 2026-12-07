package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"

	"github.com/FadoDB/fadodb/internal/command"
)

// A flow shown in the conversation (ADR-0119). Dan tells an agent how
// purchases are approved; the agent drafts the class and shows its flow
// where Dan is talking, before anything is defined. The door offers one
// tool more for it, on the page it already offers (ADR-0109): the page
// draws a document or the flow of a class, by what it is handed. The
// engine draws nothing: it hands the page the class, and with it the
// numbers of its flow or what the check of a draft finds.

// ToolShowFlow shows the flow of a class on the page.
const ToolShowFlow = "show_flow"

// showFlow is the tool, described as a command of the table is. It
// takes the name of a class the database holds, or a definition that is
// not stored, and one of the two (ADR-0119, item 3).
var showFlow = &command.Command{Name: ToolShowFlow, Mark: command.Reads,
	Does: "Shows the flow of a class to the person, drawn as a chart on the server's page inside the conversation, where the agent's program shows pages: its states, its transitions and who may take each. Give class, the name of a class the database holds, and the page is handed how many documents the caller may read stand in each state now; or give definition, a class that is not stored, and the page is handed what validate_class finds, and nothing is stored. Give one of the two. Nothing is changed from the chart: change the definition and show it again.",
	Fields: []command.Field{
		{Name: "class", Kind: command.Text, Does: "the name of a class the database holds; the text of the answer is then what get_class answers"},
		{Name: "definition", Kind: command.JSON, Does: "the definition of a class that is not stored, as JSON, as define_class takes it; the text of the answer is then what validate_class answers"},
	},
	Answer: []command.Member{
		{Name: "class", Does: "for a class the database holds: the class, as get_class answers it"},
		{Name: "diagnostics", Does: "for a definition: the findings, as validate_class answers them; an empty list when nothing is wrong"},
	},
}

// flowHint says what show_flow takes, to an agent that gave neither or
// both.
const flowHint = `give one of the two: {"class": "Invoice"} for a class the database holds, or {"definition": {"name": "Invoice", ...}} for a class that is not stored`

// flowArguments reads the arguments of show_flow as strictly as a
// command's object is read (ADR-0055, item 5): a member it does not
// take, a member given twice and a member of the wrong JSON type are
// each refused with bad_json and the place; and so are neither of its
// two members, and both.
func flowArguments(object []byte) (class string, definition json.RawMessage, refusal []byte) {
	bad := func(path, message, hint string) (string, json.RawMessage, []byte) {
		return "", nil, Refusal(command.CodeBadJSON, path, message, hint)
	}
	dec := json.NewDecoder(bytes.NewReader(object))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return bad("", "the arguments of "+ToolShowFlow+" are one JSON object", flowHint)
	}
	seen := map[string]bool{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return bad("", "the arguments of "+ToolShowFlow+" are not JSON: "+err.Error(), "")
		}
		name, _ := t.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return bad("/"+name, "the value of "+name+" is not JSON: "+err.Error(), "")
		}
		switch {
		case name != "class" && name != "definition":
			return bad("/"+name, ToolShowFlow+" takes no member "+strconv.Quote(name), "it takes class or definition")
		case seen[name]:
			return bad("/"+name, name+" is given twice", "give each member once")
		}
		seen[name] = true
		value = bytes.TrimSpace(value)
		if bytes.Equal(value, []byte("null")) {
			continue
		}
		switch name {
		case "class":
			if json.Unmarshal(value, &class) != nil {
				return bad("/class", "class is text: the name of a class", "")
			}
		case "definition":
			if value[0] != '{' {
				return bad("/definition", "definition is a JSON object: the definition of a class, as define_class takes it", "")
			}
			definition = value
		}
	}
	if _, err := dec.Token(); err != nil {
		return bad("", "the arguments of "+ToolShowFlow+" are not JSON: "+err.Error(), "")
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return bad("", "the arguments of "+ToolShowFlow+" are one JSON object, and something follows it", "")
	}
	switch {
	case class == "" && definition == nil:
		return bad("", ToolShowFlow+" needs class or definition, and neither was given", flowHint)
	case class != "" && definition != nil:
		return bad("/definition", ToolShowFlow+" takes class or definition, and both were given", flowHint)
	}
	return class, definition, nil
}

// showFlow runs show_flow (ADR-0119, items 3 to 5). For a class the
// database holds, its text is what get_class answers, and the page is
// handed the class and its flow: the documents in each state now and
// the moves along each transition, as the command flow answers the
// caller. For a definition, its text is what validate_class answers,
// and the page is handed the definition as it was given and the
// findings; nothing is stored. A refusal of get_class or of
// validate_class is the answer. There is never a document: that is how
// the page tells a flow from a document.
func (d *Door) showFlow(ctx context.Context, send Send, object []byte) map[string]any {
	class, definition, refusal := flowArguments(object)
	if refusal != nil {
		return called(string(refusal), true)
	}
	if definition != nil {
		return d.showDraft(ctx, send, definition)
	}
	ask, _ := json.Marshal(map[string]string{"name": class})
	answer, refused, err := send(ctx, "get_class", ask)
	if err != nil {
		return called(noAnswer(ToolShowFlow, err), true)
	}
	text := string(trimmed(answer))
	if refused {
		return called(text, true)
	}
	var got struct {
		Class json.RawMessage `json:"class"`
	}
	if json.Unmarshal(answer, &got) != nil || len(got.Class) == 0 {
		return called(text, false)
	}
	structured := map[string]any{"class": got.Class}
	// The numbers are left out when flow answers none: a class with no
	// states has no flow, and the page says so of the class it is handed.
	ask, _ = json.Marshal(map[string]string{"class": class})
	if counted, refused, err := send(ctx, "flow", ask); err == nil && !refused {
		var flow struct {
			Flow json.RawMessage `json:"flow"`
		}
		if json.Unmarshal(counted, &flow) == nil && len(flow.Flow) > 0 {
			structured["flow"] = flow.Flow
		}
	}
	if d.url != "" {
		structured["server"] = d.url
	}
	result := called(text, false)
	result["structuredContent"] = structured
	return result
}

// showDraft shows a definition that is not stored: the check of the
// class, and for the page the definition and what the check found.
func (d *Door) showDraft(ctx context.Context, send Send, definition json.RawMessage) map[string]any {
	// The definition goes on as it was given: a formula's < and > stay
	// as they are written (ADR-0055).
	ask, _ := command.Marshal(map[string]json.RawMessage{"definition": definition})
	answer, refused, err := send(ctx, "validate_class", ask)
	if err != nil {
		return called(noAnswer(ToolShowFlow, err), true)
	}
	text := string(trimmed(answer))
	if refused {
		return called(text, true)
	}
	var got struct {
		Diagnostics json.RawMessage `json:"diagnostics"`
	}
	if json.Unmarshal(answer, &got) != nil || len(got.Diagnostics) == 0 {
		return called(text, false)
	}
	structured := map[string]any{
		"class":    map[string]json.RawMessage{"definition": definition},
		"findings": got.Diagnostics,
	}
	if d.url != "" {
		structured["server"] = d.url
	}
	result := called(text, false)
	result["structuredContent"] = structured
	return result
}
