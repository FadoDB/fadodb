package mcp

import (
	"encoding/json"
	"strings"

	"github.com/FadoDB/fadodb/internal/command"
	"github.com/FadoDB/fadodb/skills"
)

// The guide (the method of 2026-12-06): one text every agent is given,
// whatever program brings it, that says how to work with an
// organisation and build what it needs, as a consultant and an engineer
// at once. It is the designer's skill, carried in the program: its core,
// its parts and the other hats' skills, read by name. The door offers it
// to every agent, as it reads nothing of the database.

// ToolGuide answers the guide, or a part of it.
const ToolGuide = "guide"

// guideTool is the tool, described as a command of the table is.
var guideTool = &command.Command{Name: ToolGuide, Mark: command.Reads,
	Does: "Answers the guide to building with FadoDB: how to learn how an organisation works and build the applications that support its processes, as a business process consultant and a software engineer at once, step by step, from the first conversation to the app in use. Call it with no part before you design, build or change anything, and read the part a step names when you come to it; a link guide:NAME in the text is the part NAME.",
	Fields: []command.Field{
		{Name: "part", Kind: command.Text, Does: "the part to read, as organisation, look, ask, shapes, plan, class, automation, status, screens, prove, hand-over, watch, shapes/children or operate; the core when left out"},
	},
}

// guideSays is what the tool says of itself: what it does, and what it
// answers, which is no object of the database but a page.
var guideSays = guideTool.Does + " It answers the part in Markdown, and under it the names of every part."

// guide answers the tool: the part asked for, or the refusal that names
// the parts there are.
func (d *Door) guide(object []byte) map[string]any {
	var ask struct {
		Part string `json:"part"`
	}
	if len(object) > 0 {
		if err := json.Unmarshal(object, &ask); err != nil {
			return called(guideRefusal("bad_json", "the arguments are no object with a part: "+err.Error()), true)
		}
	}
	part, err := skills.Guide(ask.Part, d.version)
	if err != nil {
		return called(guideRefusal("unknown_part", err.Error()), true)
	}
	names := skills.Parts()
	text := strings.TrimRight(part.Text, "\n") + "\n\n---\n\nThe parts of the guide, each read with guide and its name: core, " + strings.Join(names, ", ") + ".\n"
	// The text alone: an agent's program that finds structuredContent
	// shows its model that in place of the text, and the guide is the
	// text (found by the stories of 2026-12-06).
	return called(text, false)
}

// guideRefusal is a refusal of the tool, in the form of the database's,
// so that an agent reads one form.
func guideRefusal(code, message string) string {
	text, _ := command.Marshal(map[string]any{"error": map[string]string{
		"code": code, "message": message,
		"hint": "call guide with no part for the core, which names every part",
	}})
	return string(text)
}
