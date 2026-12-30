package model

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
)

// AppDef is an app as written in JSON (ADR-0077): a name for the classes
// that belong together, such as those of Expenses or of a help desk,
// with what the app says of itself to people. A class names its app; the
// app does not list its classes.
type AppDef struct {
	Name        string `json:"name"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
	// Icon and Color are as in the header of a class: a face's to read,
	// and nothing to the engine.
	Icon  string `json:"icon,omitempty"`
	Color string `json:"color,omitempty"`
	// Classes says who may make a free class in the app (ADR-0142); nil
	// for an app that has no free classes.
	Classes *AppClassesDef `json:"classes,omitempty"`
}

// AppClassesDef is the block classes of an app as written (ADR-0142): a
// free class is one a person the app lets through defines without being
// a designer.
type AppClassesDef struct {
	// Define says who may make a free class in the app: a list of
	// groups, or a condition over the caller and the clock, as text. Left
	// out, nobody may.
	Define json.RawMessage `json:"define,omitempty"`
	// Who is Define compiled; nil when it is left out.
	Who *RightRule `json:"-"`
}

// DefineForm is the hint of a line of classes that is not written as one.
const DefineForm = `write "define": ["sales"], a list of groups, or "define": "INGROUP(\"sales\") AND USERKIND() = \"person\"", a condition over the caller and the clock; it reads no column, no table and no document`

// ParseApp decodes the definition of an app and checks it. Unknown
// properties are findings, so that a misspelt property never passes as
// an absent one.
func ParseApp(data []byte) (*AppDef, Diagnostics) {
	var c collector
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var def AppDef
	if err := dec.Decode(&def); err != nil {
		c.add(CodeBadJSON, "", jsonMessage(err))
		return nil, c.list
	}
	if !c.checkName("/name", def.Name, nil) {
		return nil, c.list
	}
	if def.Classes != nil {
		def.Classes.Who = defineRule(&c, "/classes/define", def.Classes.Define)
		if c.failed() {
			return nil, c.list
		}
	}
	return &def, nil
}

// defineRule reads who may make a free class in an app (ADR-0142, item
// 1): a list of groups, or a condition over the caller and the clock. It
// is asked of a caller before a class is there, so it reads nothing of a
// document, a table or a class. A line left out is nil, and lets nobody
// through.
func defineRule(c *collector, path string, raw json.RawMessage) *RightRule {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var src string
	if json.Unmarshal(raw, &src) == nil {
		prog, err := formula.Bind(src, noColumns, formula.BindOptions{Mode: formula.ModeAny})
		if err != nil {
			c.hint(CodeBadFormula, path, "who may make a free class: "+err.Error(), DefineForm)
			return nil
		}
		if prog.Result.Kind != formula.KindBool && prog.Result.Kind != formula.KindNull {
			c.hint(CodeNotACondition, path, "who may make a free class must be a condition, got "+prog.Result.String(), DefineForm)
			return nil
		}
		return &RightRule{Formula: prog, Src: src}
	}
	var groups []string
	if json.Unmarshal(raw, &groups) == nil {
		if len(groups) == 0 {
			c.hint(CodeBadValue, path, "a group list names at least one group", DefineForm)
			return nil
		}
		for _, g := range groups {
			if g == "" {
				c.hint(CodeBadValue, path, "a group has a name", DefineForm)
				return nil
			}
		}
		return &RightRule{Groups: groups, Src: strings.Join(groups, ", ")}
	}
	c.hint(CodeBadValue, path, "who may make a free class is a list of group names or a condition as text", DefineForm)
	return nil
}
