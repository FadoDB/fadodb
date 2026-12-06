package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

// Every door hands out the guide (the method of 2026-12-06): first among
// its tools, named on its sign, read by part, sent to no database.
func TestTheGuide(t *testing.T) {
	db := acme()
	d := door(t, db, Options{Version: "0.10.0"})
	var listed []struct {
		Name, Description string
		Annotations       hints
	}
	if err := json.Unmarshal(d.listed, &listed); err != nil {
		t.Fatal(err)
	}
	if listed[0].Name != ToolGuide || !listed[0].Annotations.ReadOnly || !strings.Contains(listed[0].Description, "consultant and a software engineer") {
		t.Errorf("the first tool is %+v", listed[0])
	}
	if !strings.Contains(d.says, "call guide and follow it") {
		t.Errorf("the sign does not name the guide: %s", d.says)
	}

	a := talk(t, d,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"guide","arguments":{},`+modern+`}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"guide","arguments":{"part":"hand-over"},`+modern+`}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"guide","arguments":{"part":"shapes/children"},`+modern+`}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"guide","arguments":{"part":"recipes"},`+modern+`}}`,
	)
	core, failed := a.text(t, "1")
	for _, want := range []string{"# Build what an organisation needs", "## The test: three gains", "Get to know the organisation", "](guide:look)",
		"https://github.com/FadoDB/fadodb/blob/v0.10.0/docs/manual/class.md", "The parts of the guide, each read with guide and its name: core, ask, automation"} {
		if failed || !strings.Contains(core, want) {
			t.Errorf("the core lacks %q (error %v):\n%.600s", want, failed, core)
		}
	}
	if strings.HasPrefix(core, "---") {
		t.Errorf("the core keeps its front matter")
	}
	// The text alone: a program that finds structuredContent shows its
	// model that in place of the text.
	if got, has := a.result(t, "1")["structuredContent"]; has {
		t.Errorf("the guide answers structuredContent %v", got)
	}
	if text, failed := a.text(t, "2"); failed || !strings.HasPrefix(text, "# Hand over and go live") {
		t.Errorf("the part hand-over: %.200s", text)
	}
	if text, failed := a.text(t, "3"); failed || !strings.Contains(text, `"name": "OrderLine"`) {
		t.Errorf("the part shapes/children: %.200s", text)
	}
	if text, failed := a.text(t, "4"); !failed || !strings.Contains(text, `"unknown_part"`) || !strings.Contains(text, "hand-over") {
		t.Errorf("an unknown part: %v %s", failed, text)
	}
	if len(db.sent) != 0 {
		t.Errorf("the guide sent the database %v", db.sent)
	}

	// A door that only reads offers it; one started with a list of tools
	// offers it only when the list names it.
	if !door(t, db, Options{ReadOnly: true}).tools[ToolGuide] {
		t.Errorf("a door that only reads has no guide")
	}
	if door(t, db, Options{Only: []string{"get"}}).tools[ToolGuide] || !door(t, db, Options{Only: []string{"get", "guide"}}).tools[ToolGuide] {
		t.Errorf("a door of a list of tools offers the guide against its list")
	}
	if few := door(t, db, Options{Only: []string{"get"}}); strings.Contains(few.says, "guide") {
		t.Errorf("a door without the guide names it: %s", few.says)
	}
}
