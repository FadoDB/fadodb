package model

import (
	"fmt"
	"sort"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
)

// A free class is one a person makes without being a designer
// (ADR-0142). Whoever may define a class can read any document through
// it (ADR-0051), since a kept formula reads other documents and tables
// with the engine's eyes (ADR-0046). So a free class is held to the one
// way of reading that is safe whoever wrote it: a live variable, which
// is worked out for its reader and kept nowhere (ADR-0076). It asks,
// keeps nothing it asked, and does not act.

// The hints of what a free class may not hold.
const (
	freeAsks  = `make the variable live, with "mode": "live": it is then worked out for whoever reads it, with what they may read; a value that is kept and read with the engine's eyes belongs in a designer's class`
	freeLine  = `let the line read the document and the caller, as owner = USER(); what it needs of another document is no line of a free class`
	freeGuard = `let the guard read the document, the caller and the clock; a move that waits for other documents belongs in a designer's class`
)

// compileFree holds a free class to what it may say (ADR-0142, items 2
// and 3): it names an app, a lookup or a list stands in a live variable
// and nowhere else, it has no rules, no pointer of it holds what it
// names, and its documents are no part of an app's design. A stored
// definition was checked when it was defined, and is taken as written.
func compileFree(c *collector, cls *Class, def *Definition) {
	if !def.Free {
		return
	}
	cls.Free = true
	if c.env.Lenient {
		return
	}
	switch {
	case def.App == "":
		c.hint(CodeMissing, "/app", "a free class names the app it belongs to: the app says who may make one",
			`add "app", the name of an app whose definition says who may, under classes.define`)
	case strings.EqualFold(def.App, SystemApp):
		c.hint(CodeNotAllowed, "/app", "a free class is no part of "+SystemApp+", the engine's own app",
			"name an app of the database's own")
	}
	if len(def.Rules) > 0 {
		c.hint(CodeNotAllowed, "/rules", "a free class has no rules: it asks, and does not act",
			`leave "rules" out; who took a step, and when, is kept by a triggered variable, as {"formula": "USER()", "mode": "triggered", "on": ["transition:check"]}; a class whose moves act is a designer's`)
	}
	if def.DesignOf != "" {
		c.hint(CodeNotAllowed, "/design_of", "the documents of a free class are no part of the design of an app: what is part of it is a designer's to say",
			`leave "design_of" out`)
	}
	for _, v := range cls.Variables {
		path := "/variables/" + v.Name
		if v.Live() {
			continue
		}
		switch {
		case v.Kept != nil || v.queryCall != nil:
			c.hint(CodeNotAllowed, path+"/formula", "a free class keeps no list of other documents: a QUERY that is kept is asked with the engine's eyes, past what its reader may read", freeAsks)
		case v.Formula != nil && len(v.Formula.Queries) > 0:
			c.hint(CodeNotAllowed, path+"/formula", "a free class keeps nothing it looked up: "+v.Name+" is kept, and a lookup that is kept reads with the engine's eyes, past what its reader may read", freeAsks)
		case v.Default != nil && len(v.Default.Queries) > 0:
			c.hint(CodeNotAllowed, path+"/default", "a free class keeps nothing it looked up: a default is kept with the document, and its lookup reads with the engine's eyes", freeAsks)
		}
		for i, text := range v.Def.On {
			if kind, _, _ := strings.Cut(text, ":"); kind == "table" {
				c.hint(CodeNotAllowed, fmt.Sprintf("%s/on/%d", path, i), "nothing a free class keeps follows a table",
					`drop the trigger; a value read from a table is a live variable in a free class`)
			}
		}
		freePointers(c, path, v)
	}
	if cls.Title != nil && len(cls.Title.Queries) > 0 {
		c.hint(CodeNotAllowed, "/title", "the title of a free class reads its document alone", freeLine)
	}
	for i, t := range cls.Transitions {
		if t.Guard != nil && len(t.Guard.Queries) > 0 {
			c.hint(CodeNotAllowed, fmt.Sprintf("/transitions/%d/guard", i), "a guard of a free class reads its document alone: what it saw of other documents, it would see with the engine's eyes", freeGuard)
		}
	}
	if a := cls.Access; a != nil {
		for _, line := range []struct {
			name string
			prog *formula.Program
		}{{"create", a.Create}, {"update", a.Update}, {"delete", a.Delete}} {
			if line.prog != nil && len(line.prog.Queries) > 0 {
				c.hint(CodeNotAllowed, "/access/"+line.name, "a line of a free class reads its document and its caller: a lookup in it would answer with the engine's eyes", freeLine)
			}
		}
		names := make([]string, 0, len(a.Transition))
		for name := range a.Transition {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if len(a.Transition[name].Queries) > 0 {
				c.hint(CodeNotAllowed, "/access/transition/"+name, "a line of a free class reads its document and its caller: a lookup in it would answer with the engine's eyes", freeLine)
			}
		}
	}
	states := make([]string, 0, len(cls.Rights))
	for state := range cls.Rights {
		states = append(states, state)
	}
	sort.Strings(states)
	for _, state := range states {
		cells := cls.Rights[state]
		names := make([]string, 0, len(cells))
		for name := range cells {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if r := cells[name]; r != nil && r.Write != nil && r.Write.Formula != nil && len(r.Write.Formula.Queries) > 0 {
				c.hint(CodeNotAllowed, r.Write.Path("write"), "a right of a free class reads its document and its caller: a lookup in it would answer with the engine's eyes", freeLine)
			}
		}
	}
}

// freePointers refuses a pointer of a free class that holds what it
// names (ADR-0142, item 3): a document, or a definition, could not be
// deleted while a page somebody made for themselves names it.
func freePointers(c *collector, path string, v *Variable) {
	const hint = `write "on_delete": "empty", and the pointer is emptied when what it names is deleted, or "cascade", and this document goes with it; a required pointer takes "cascade"`
	if v.Computed {
		return
	}
	if v.OnDelete == OnDeleteBlock {
		c.hint(CodeNotAllowed, path+"/on_delete", "a pointer of a free class does not hold what it names: "+v.Name+" would keep a document from being deleted", hint)
		return
	}
	var fields []string
	refFields(v.Type, "", &fields)
	for _, f := range fields {
		if v.WordAt(f) == OnDeleteBlock {
			c.hint(CodeNotAllowed, path+"/schema", "a pointer of a free class does not hold what it names: "+v.Name+"."+strings.ToLower(f)+" would keep a document from being deleted",
				`say it in the schema, beside the type of the field: {"type": "ref", "on_delete": "empty"} or "cascade"`)
			return
		}
	}
}

// refFields lists the pointers inside an object or the lines of rows, by
// their upper-cased paths.
func refFields(t formula.Type, prefix string, out *[]string) {
	if t.Kind != formula.KindObject && t.Kind != formula.KindRows {
		return
	}
	for _, f := range t.Fields() {
		at := prefix + upper(f.Name)
		switch f.Type.Kind {
		case formula.KindRef:
			*out = append(*out, at)
		case formula.KindArray:
			if f.Type.Elem == formula.KindRef {
				*out = append(*out, at)
			}
		case formula.KindObject:
			refFields(f.Type, at+".", out)
		}
	}
}
