package model

import (
	"encoding/json"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
)

// What others depend on is not deleted (ADR-0133). A class says in one
// word whether its documents may be deleted, a pointer says what becomes
// of it when the document it names is deleted, and a variable of the type
// definition names an app, a class or a table and says the same of its
// removal.

// The words of a class on deleting its documents.
const (
	// DeletingAny: in any state. It is the word of a class that says none.
	DeletingAny = "any"
	// DeletingNever: in no state, by nobody.
	DeletingNever = "never"
	// DeletingFinished: only in a state of final.
	DeletingFinished = "finished"
	// DeletingUnfinished: only in a state that is not in final.
	DeletingUnfinished = "unfinished"
)

// The words of a pointer on the delete of the document it names.
const (
	// OnDeleteBlock: the delete is refused while the pointer names the
	// document. It is the word of a pointer that says none.
	OnDeleteBlock = "block"
	// OnDeleteCascade: the document that holds the pointer goes too.
	OnDeleteCascade = "cascade"
	// OnDeleteEmpty: the pointer is emptied, and its document stays.
	OnDeleteEmpty = "empty"
)

// TypeDefinition is the type of a variable that names an app, a class or
// a table: app:Expenses, class:Vendor, table:Rates.
const TypeDefinition = "definition"

// DefinitionForms is said with a value that names no definition.
const DefinitionForms = "app:Name, class:Name or table:Name"

// Deletable reports whether the word of the class lets a document in the
// state be deleted. It is asked of everybody.
func (c *Class) Deletable(state string) bool {
	switch c.Deleting {
	case DeletingNever:
		return false
	case DeletingFinished:
		return c.States.IsFinal(state)
	case DeletingUnfinished:
		return !c.States.IsFinal(state)
	}
	return true
}

// compileDeleting reads the word of a class on deleting its documents.
func compileDeleting(c *collector, word string) string {
	switch word {
	case "":
		return DeletingAny
	case DeletingAny, DeletingNever, DeletingFinished, DeletingUnfinished:
		return word
	}
	c.hint(CodeBadValue, "/deleting", "deleting is any, never, finished or unfinished, got "+quote(word),
		"any: in any state; never: in none; finished: only in a final state; unfinished: only in a state that is not final")
	return DeletingAny
}

// onDeleteWord reads the word of one pointer, block when it says none.
func onDeleteWord(c *collector, path, word string) string {
	switch word {
	case "":
		return OnDeleteBlock
	case OnDeleteBlock, OnDeleteCascade, OnDeleteEmpty:
		return word
	}
	c.hint(CodeBadValue, path, "on_delete is block, cascade or empty, got "+quote(word),
		"block: the delete is refused; cascade: this document is deleted too; empty: the pointer is emptied")
	return OnDeleteBlock
}

// compileOnDelete reads what becomes of the pointers of a variable when
// what they name is deleted.
func compileOnDelete(c *collector, path string, v *Variable, schemas *SchemaSet) {
	at, word := path+"/on_delete", v.Def.OnDelete
	kind := v.Type.Kind
	if kind == formula.KindArray {
		kind = v.Type.Elem
	}
	switch {
	case v.Names && v.Computed:
		c.hint(CodeNotAllowed, path+"/type", "a formula names no definition", `write the type as "text", or leave the formula out`)
	case v.Names || kind == formula.KindRef:
		if v.Live() {
			if word != "" {
				c.hint(CodeNotAllowed, at, "a live variable is kept nowhere, so nothing becomes of it", `remove "on_delete"`)
			}
			return
		}
		if v.Computed {
			// Worked out from values, as a LOOKUP finds a document: it holds
			// none, and nothing can be said of it.
			if word != "" {
				c.hint(CodeNotAllowed, at, "a computed pointer is worked out, so it cannot say what becomes of it", `remove "on_delete", or make the variable an input`)
			}
			return
		}
		v.OnDelete = onDeleteWord(c, at, word)
		if v.OnDelete == OnDeleteEmpty && v.Required {
			c.hint(CodeNotAllowed, at, "a required pointer is never empty", `remove "required", or write "on_delete": "block" or "cascade"`)
		}
	default:
		if word != "" {
			c.hint(CodeNotAllowed, at, "only a ref, a list of refs and a definition say what becomes of them", `remove "on_delete"; a ref inside an object or rows says it in the schema, beside its type`)
		}
		if v.Computed || schemas == nil || len(v.Def.Schema) == 0 {
			return
		}
		out := map[string]string{}
		var name string
		if json.Unmarshal(v.Def.Schema, &name) == nil {
			if sch, ok := schemas.Lookup(name); ok {
				schemas.fieldWords(sch, "", out)
			}
		} else {
			var cols map[string]FieldDef
			if json.Unmarshal(v.Def.Schema, &cols) == nil {
				for _, f := range v.Type.Fields() {
					schemas.fieldWord(f, cols[f.Name], "", out)
				}
			}
		}
		if len(out) > 0 {
			v.FieldOnDelete = out
		}
	}
}

// fieldWords gathers the words of the pointers of a schema that say
// another than block, by their upper-cased path.
func (s *SchemaSet) fieldWords(sch *Schema, prefix string, out map[string]string) {
	defs := map[string]FieldDef{}
	for at, seen := sch, map[string]bool{}; at != nil && !seen[at.Name]; {
		seen[at.Name] = true
		for name, f := range at.Def.Fields {
			if _, own := defs[upper(name)]; !own {
				defs[upper(name)] = f
			}
		}
		at, _ = s.Lookup(at.Extends)
	}
	for _, f := range sch.Type.Fields() {
		s.fieldWord(f, defs[upper(f.Name)], prefix, out)
	}
}

// fieldWord gathers the word of one field, or of the pointers of the
// object it is.
func (s *SchemaSet) fieldWord(f formula.Field, def FieldDef, prefix string, out map[string]string) {
	path := prefix + upper(f.Name)
	switch f.Type.Kind {
	case formula.KindRef:
		if def.OnDelete != "" && def.OnDelete != OnDeleteBlock {
			out[path] = def.OnDelete
		}
	case formula.KindObject:
		if name, ok := strings.CutPrefix(def.Type, "object<"); ok {
			if sub, ok := s.Lookup(strings.TrimSuffix(name, ">")); ok {
				s.fieldWords(sub, path+".", out)
			}
		}
	}
}

// WordAt is what becomes of the pointer at a path of the variable: the
// variable's own word, or that of the field.
func (v *Variable) WordAt(field string) string {
	if v.OnDelete != "" {
		return v.OnDelete
	}
	if w := v.FieldOnDelete[upper(field)]; w != "" {
		return w
	}
	return OnDeleteBlock
}

// ParseDefinitionName reads what a value of the type definition names: an
// app, a class or a table, and no part of one.
func ParseDefinitionName(value string) (DesignLink, bool) {
	l, ok := ParseDesignLink(value)
	return l, ok && l.Part == ""
}
