package model

import (
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
)

// The columns the generated tables and views add, reserved for variables
// (ADR-0013), and the subset a rows child table adds, reserved for schema
// fields (ADR-0031). ADR-0031 also lists value, the one column an
// array's child table has; a rows child table never has it, and the
// Quantity schema of ADR-0032 has a field of that name, so value is not
// reserved for fields here. The two records disagree and the owner
// decides which one gives.
var (
	reservedVariableNames = map[string]bool{
		"id": true, "title": true, "state": true, "version": true, "created_at": true,
		"updated_at": true, "state_entered_at": true, "valid_from": true, "valid_to": true,
		"created_by": true, "updated_by": true, "state_entered_by": true, "state_entered_from": true,
		"actor_id": true, "event_id": true, "doc_id": true, "idx": true, "value": true,
	}
	reservedFieldNames = map[string]bool{"doc_id": true, "version": true, "idx": true}
)

// PathSeparator joins the parts of a field path in a column name
// (ADR-0031); it is reserved in every name.
const PathSeparator = "__"

// EngineBeginning is the beginning of every name the engine keeps for
// itself in SQL (ADR-0152): each table the engine adds is named so, and
// no class and no table of a database may be from now on. A database
// that holds one from before keeps it.
const EngineBeginning = "fado_"

// SecondNameMark ends the second name of a view (ADR-0152). No name a
// definition gives holds it, so a second name meets no other name.
const SecondNameMark = "$"

// EnginesName reports whether a name begins as the engine's own names
// do, whatever the case of its letters.
func EnginesName(name string) bool {
	return len(name) >= len(EngineBeginning) && strings.EqualFold(name[:len(EngineBeginning)], EngineBeginning)
}

// ViewName is the name SQL reads a view under (ADR-0152): the name the
// definition gives it, and for one that begins as the engine's own
// names do, that name with SecondNameMark after it. Such a view is of a
// class or a table a database held before the engine took the
// beginning, or a part of a class named fado; its first name is, or may
// one day be, a table of the engine's own. The second name depends on
// the first alone, so it is the same at every opening and under every
// later engine.
func ViewName(name string) string {
	if EnginesName(name) {
		return name + SecondNameMark
	}
	return name
}

// enginesWhole is the one name without the beginning that the engine
// keeps from a class: every view of a class named so would begin as
// the engine's own names do.
const enginesWhole = "fado"

// identReason says why a name is not an identifier, or "" when it is:
// a letter or underscore followed by letters, digits and underscores, not
// containing the path separator and not ending in the currency suffix.
func identReason(name string) string {
	if name == "" {
		return "a name is required"
	}
	for i, r := range name {
		switch {
		case r == '_', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
			if i == 0 {
				return "a name may not start with a digit"
			}
		default:
			return "a name is letters, digits and underscores"
		}
	}
	if strings.Contains(name, PathSeparator) {
		return "a name may not contain " + PathSeparator + ", the separator of field paths in column names"
	}
	if strings.HasSuffix(strings.ToLower(name), formula.CurrencySuffix) {
		return "a name may not end in " + formula.CurrencySuffix + ", the suffix of a money variable's currency column"
	}
	return ""
}

// NameReason says why a text is not a name a definition may give, such
// as the name of a connection or of a secret, or "" when it is. A program
// that keeps something under such a name, as a server keeps secrets,
// asks it before it makes a file or a variable of the name.
func NameReason(name string) string {
	if reason := identReason(name); reason != "" {
		return reason
	}
	if formula.IsKeyword(name) {
		return "a name may not be a keyword of the formula language"
	}
	return ""
}

// checkName validates a variable, state, transition, class or schema
// name at path and records what is wrong. reserved is the set of names
// the generated tables take, or nil.
func (c *collector) checkName(path, name string, reserved map[string]bool) bool {
	if reason := identReason(name); reason != "" {
		c.add(CodeBadName, path, reason+": "+quote(name))
		return false
	}
	if formula.IsKeyword(name) {
		c.addf(CodeReservedName, path, "%s is a keyword of the formula language", quote(name))
		return false
	}
	if reserved[strings.ToLower(name)] {
		c.addf(CodeReservedName, path, "%s is a column the generated tables add", quote(name))
		return false
	}
	return true
}

func quote(s string) string { return "\"" + s + "\"" }

// upper is the key names are compared by: case-insensitively (ADR-0013).
func upper(s string) string { return strings.ToUpper(s) }
