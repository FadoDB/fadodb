package model

import (
	"strings"
)

// DesignRecordClass is the name of the second class the engine brings to
// every database (ADR-0114): a document of it is a part of an app's
// design, its plan, a decision with its reason, or a note, about the
// app, a class, a table or one of their parts. The name is the engine's,
// and no definition a designer sends may take it.
const DesignRecordClass = "DesignRecord"

// The kinds of a design record, its states and the transitions the
// engine knows by name (ADR-0114, items 2, 4 and 12).
const (
	DesignPlan     = "plan"
	DesignDecision = "decision"
	DesignNote     = "note"

	DesignProposed  = "proposed"
	DesignConfirmed = "confirmed"
	DesignToReview  = "to_review"
	DesignWithdrawn = "withdrawn"

	DesignConfirm  = "confirm"
	DesignRevise   = "revise"
	DesignReview   = "review"
	DesignWithdraw = "withdraw"
)

// DesignRecordDefinition is the definition of the class as the engine
// defines it when it opens a database: the one ADR-0114, item 17, shows
// whole.
func DesignRecordDefinition() []byte { return []byte(designRecordJSON) }

// A link of a design record names the thing it is about, by name
// (ADR-0114, item 7): the app, a class or a table whole, or a part of
// one.
type DesignLink struct {
	// Kind is app, class or table.
	Kind string
	// Name is the name of the app, the class or the table.
	Name string
	// Part is what part of it, empty for the thing whole: variables,
	// states, transitions, access or rules of a class; columns or access
	// of a table.
	Part string
	// Item is the name of the variable, state, transition or column; empty
	// for access and rules, and for the thing whole.
	Item string
}

// The kinds of thing a link names.
const (
	LinkApp   = "app"
	LinkClass = "class"
	LinkTable = "table"
)

// DesignLinkForms is said with a link that is refused: every form a link
// may take.
const DesignLinkForms = "app:Name; class:Name, class:Name/variables/v, class:Name/states/s, class:Name/transitions/t, class:Name/access, class:Name/rules; table:Name, table:Name/columns/c, table:Name/access"

// ParseDesignLink reads a link, and reports whether it is one of the ten
// forms. A name is any text without a slash, a colon or a control
// character, so that a link to a thing not built yet is taken: whether
// the thing is there is not asked.
func ParseDesignLink(link string) (DesignLink, bool) {
	kind, rest, ok := strings.Cut(link, ":")
	if !ok {
		return DesignLink{}, false
	}
	parts := strings.Split(rest, "/")
	for _, p := range parts {
		if !linkName(p) {
			return DesignLink{}, false
		}
	}
	l := DesignLink{Kind: kind, Name: parts[0]}
	switch kind {
	case LinkApp:
		return l, len(parts) == 1
	case LinkClass:
		switch len(parts) {
		case 1:
			return l, true
		case 2:
			l.Part = parts[1]
			return l, l.Part == "access" || l.Part == "rules"
		case 3:
			l.Part, l.Item = parts[1], parts[2]
			return l, l.Part == "variables" || l.Part == "states" || l.Part == "transitions"
		}
	case LinkTable:
		switch len(parts) {
		case 1:
			return l, true
		case 2:
			l.Part = parts[1]
			return l, l.Part == "access"
		case 3:
			l.Part, l.Item = parts[1], parts[2]
			return l, l.Part == "columns"
		}
	}
	return DesignLink{}, false
}

// String writes the link as a record keeps it.
func (l DesignLink) String() string {
	s := l.Kind + ":" + l.Name
	if l.Part != "" {
		s += "/" + l.Part
	}
	if l.Item != "" {
		s += "/" + l.Item
	}
	return s
}

// linkName reports whether a piece of a link may be a name: not empty,
// and without a colon, white space at either end or a control character.
func linkName(p string) bool {
	if p == "" || strings.TrimSpace(p) != p || strings.ContainsRune(p, ':') {
		return false
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

const designRecordJSON = `{
  "name": "DesignRecord",
  "app": "System",
  "label": "Design record",
  "plural": "Design records",
  "description": "What was decided about an app, and why: its plan, a decision with its reason, or a note, about the app, a class, a table or one of their parts (ADR-0114). A designer or an agent proposes it, a person confirms it, and the agents that come next read it before they change the app. The engine brings this class and sends a confirmed record to review when a thing it is about changes.",
  "title": "heading",
  "variables": {
    "app":          {"type": "text", "required": true, "index": true, "label": "App",
                     "description": "The app the record belongs to."},
    "kind":         {"type": "text", "required": true, "values": ["plan", "decision", "note"], "label": "Kind",
                     "description": "plan: what the app is for and how it is built; decision: a choice and its reason; note: what the next one should know."},
    "heading":      {"type": "text", "required": true, "label": "Heading",
                     "description": "A few words."},
    "text":         {"type": "text", "label": "Text",
                     "description": "The record itself, in Markdown. Short: what is necessary and enough to build the app."},
    "reason":       {"type": "text", "label": "Reason",
                     "description": "Why it was decided so: for a decision."},
    "about":        {"type": "array<text>", "label": "About",
                     "description": "The things it is about, each as app:Name, class:Name, table:Name, or a part of one: class:Name/variables/v, /states/s, /transitions/t, /access, /rules; table:Name/columns/c, /access."},
    "source":       {"type": "text", "label": "Source",
                     "description": "Where it came from: a conversation by its id, a meeting, a file."},
    "confirmed_by": {"type": "text", "label": "Confirmed by",
                     "description": "The person who confirmed it last; written by the rule at confirm."},
    "changes":      {"type": "array<text>", "label": "What changed",
                     "description": "Written by the engine when it sends the record to review: each link whose thing changed, and the version that changed it."}
  },
  "states": {"initial": "proposed", "list": ["proposed", "confirmed", "to_review", "withdrawn"], "final": ["withdrawn"],
             "labels": {"proposed": "Proposed", "confirmed": "Confirmed", "to_review": "To review", "withdrawn": "Withdrawn"},
             "descriptions": {
               "proposed":  "Written down; nobody confirmed it yet.",
               "confirmed": "A person confirmed it: what is built is built from it, and the agents that come next are told it.",
               "to_review": "A thing it is about changed after it was confirmed: a person confirms it again or revises it.",
               "withdrawn": "It no longer holds. It is kept, and changes no more."}},
  "transitions": [
    {"name": "confirm",  "from": ["proposed", "to_review"], "to": "confirmed", "label": "Confirm",
     "description": "A person confirms the record as it stands."},
    {"name": "revise",   "from": ["confirmed", "to_review"], "to": "proposed", "label": "Revise",
     "description": "Taken back to be changed, and confirmed again."},
    {"name": "review",   "from": "confirmed", "to": "to_review", "label": "Changed since",
     "description": "Taken by the engine alone, in the commit that defines a new version of a thing the record is about."},
    {"name": "withdraw", "from": ["proposed", "confirmed", "to_review"], "to": "withdrawn", "label": "Withdraw",
     "description": "A person says it no longer holds."}
  ],
  "rules": [
    {"on": "transition", "name": "confirm", "do": [{"action": "set", "values": {"confirmed_by": "USER()"}}]}
  ],
  "access": {
    "read":   "INGROUP(\"designers\")",
    "create": "INGROUP(\"designers\")",
    "update": "INGROUP(\"designers\") AND STATE() = \"proposed\" AND (USERKIND() = \"person\" OR (CREATEDBY() = USER() AND ISBLANK(confirmed_by)))",
    "delete": "FALSE",
    "transition": {
      "confirm":  "INGROUP(\"designers\") AND USERKIND() = \"person\"",
      "revise":   "INGROUP(\"designers\") AND USERKIND() = \"person\"",
      "review":   "FALSE",
      "withdraw": "INGROUP(\"designers\") AND USERKIND() = \"person\""
    }
  },
  "rights": {
    "*": {"confirmed_by": {"write": "FALSE"}, "changes": {"write": "FALSE"}}
  }
}`
