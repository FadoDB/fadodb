package store

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/FadoDB/fadodb/internal/model"
)

// A user that talks to people outside the company, a voice or chat agent
// customers call or a form on the company's site, is answered plainly
// (ADR-0127). Its refusals keep their code and their variable and lose
// the hint and the place that carry the text of a line or a guard; their
// message is said in the class's words. It reads a class and a table
// without their lines, and actions and inlets not at all. Nobody else
// hears anything new.

// It is shown none of the company's people (ADR-0151). The calls that
// show them, or how the company's work runs, refuse it: the users and
// the groups, the comments, where a value comes from, the flow, the
// throughput, the paths and what is due, and the history of a row. In
// what it is answered of a document nobody else is named: who made it,
// who changed it and who moved it are left out, but for itself and
// whoever it acts for.

// OutsideClosed is what a user that talks to people outside the company
// is told of what is not open to it (ADR-0151, item 1).
const OutsideClosed = "This is not open to a caller that talks to people outside the company."

// closedToOutside refuses a caller that talks to outsiders a call that
// shows the company's people or its work (ADR-0151, item 3), and lets
// every other caller through.
func closedToOutside(p Principal) *Error {
	if !p.Outside {
		return nil
	}
	return &Error{Code: CodeForbidden, Message: OutsideClosed}
}

// says reports whether an id of a user may be said to the caller
// (ADR-0151, item 4): any id to a caller inside the company; to one that
// talks to outsiders its own, and that of whoever it acts for.
func (p *Principal) says(id string) bool {
	return !p.Outside || id == p.ID || id == p.For
}

// unname takes out of a document who made it, who changed it and who
// moved it into its state, for a caller that talks to outsiders.
func (p *Principal) unname(d *Document) {
	if !p.Outside {
		return
	}
	if !p.says(d.CreatedBy) {
		d.CreatedBy = ""
	}
	if !p.says(d.UpdatedBy) {
		d.UpdatedBy = ""
	}
	if !p.says(d.StateEnteredBy) {
		d.StateEnteredBy = ""
	}
}

// unnameEvent takes out of an event who did it, whom they acted for and
// who played them, for a caller that talks to outsiders; and with them
// the rules a content administrator got past and the reason they gave,
// which are the company's own words, and the key of a command that was
// not the caller's own, which is its sender's. What the actor was stays.
func (p *Principal) unnameEvent(ev *Event) {
	if !p.Outside {
		return
	}
	if ev.ActorID != p.ID {
		ev.CommandKey = ""
	}
	if !p.says(ev.ActorID) {
		ev.ActorID = ""
	}
	if !p.says(ev.ActorFor) {
		ev.ActorFor = ""
	}
	if !p.says(ev.PlayedBy) {
		ev.PlayedBy = ""
	}
	ev.Override, ev.Reason = "", ""
}

// loadOutside reads which users talk to outsiders into the users just
// read.
func (s *Store) loadOutside(ctx context.Context, users map[string]*User) error {
	rows, err := s.writer.QueryContext(ctx, "SELECT user FROM fado_user_outside")
	if err != nil {
		return storageErr("read which users talk to outsiders", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return storageErr("read a user that talks to outsiders", err)
		}
		if u := users[id]; u != nil {
			u.Outside = true
		}
	}
	return rows.Err()
}

// writeOutside keeps whether a user talks to outsiders: a row when it
// does, none when it does not.
func writeOutside(ctx context.Context, be backend, w execer, u *User) error {
	if !u.Outside {
		if _, err := w.ExecContext(ctx, "DELETE FROM fado_user_outside WHERE user = ?", u.ID); err != nil {
			return storageErr("store whether the user talks to outsiders", err)
		}
		return nil
	}
	if _, err := w.ExecContext(ctx, be.replaceInto("fado_user_outside", []string{"user"}, "user"), u.ID); err != nil {
		return storageErr("store whether the user talks to outsiders", err)
	}
	return nil
}

// checkOutside refuses a user that would talk to outsiders and hold a
// system group: a designer, an administrator, a content administrator
// and an analyst work with the lines (ADR-0127, item 1).
func checkOutside(u *User) *Error {
	if !u.Outside || len(u.System) == 0 {
		return nil
	}
	e := hintf(CodeBadValue, "", "a user that talks to outsiders holds no system group, and "+strconv.Quote(u.ID)+" would hold "+strings.Join(u.System, ", "),
		"give an agent that customers call a user of its own, with groups and no system group")
	e.Path = "/outside"
	return e
}

// ForOutside is a refusal as an outside caller is answered with it
// (ADR-0127, item 2): forbidden and guard_false keep their code, their
// variable, their message and what was brought, and lose the hint and
// the place, which carry the text of a line or a guard. Every other
// error is answered as it is. The refusals of a class's lines are worded
// for an outside caller where they are made; this is the net under every
// other one, for a door that answers a caller who is outside.
func ForOutside(err error) error {
	e, ok := err.(*Error)
	if !ok || (e.Code != CodeForbidden && e.Code != CodeGuardFalse) || (e.Hint == "" && e.Path == "") {
		return err
	}
	plain := *e
	plain.Hint, plain.Path = "", ""
	return &plain
}

// The words of a class, as a person reads them (ADR-0068): a thing
// without a label is named by its name.

func (c *class) classWords() string {
	if c.cls.Label != "" {
		return c.cls.Label
	}
	return c.cls.Name
}

func (c *class) stateWords(state string) string {
	if st := c.cls.Def.States; st != nil {
		if l := st.Labels[state]; l != "" {
			return l
		}
	}
	return state
}

func (c *class) variableWords(name string) string {
	for n, v := range c.cls.Def.Variables {
		if strings.EqualFold(n, name) && v != nil && v.Label != "" {
			return v.Label
		}
	}
	return name
}

// transitionWords is a transition's label and its description.
func (c *class) transitionWords(t *model.Transition) (string, string) {
	for i := range c.cls.Def.Transitions {
		if d := &c.cls.Def.Transitions[i]; d.Name != "" && d.Name == t.Name {
			if d.Label != "" {
				return d.Label, d.Description
			}
			return t.Name, d.Description
		}
	}
	return t.Name, ""
}

// withDescription adds a description after a sentence, as a sentence.
func withDescription(sentence, description string) string {
	description = strings.TrimSpace(description)
	if description == "" {
		return sentence
	}
	if !strings.HasSuffix(description, ".") && !strings.HasSuffix(description, "!") && !strings.HasSuffix(description, "?") {
		description += "."
	}
	return sentence + " " + description
}

// capitalArticle is "An" before a word that begins with a vowel, "A"
// otherwise, to begin a sentence.
func capitalArticle(word string) string {
	if first, _ := utf8.DecodeRuneInString(word); strings.ContainsRune("aeiou", unicode.ToLower(first)) {
		return "An"
	}
	return "A"
}

// plainTransition is the message of a transition the lines refuse to an
// outside caller (ADR-0127, item 3).
func plainTransition(c *class, t *model.Transition, state string) string {
	label, description := c.transitionWords(t)
	return withDescription(label+" is not open to this caller while the "+c.classWords()+" is "+c.stateWords(state)+".", description)
}

// plainMaking is the message of a making that is not open to an outside
// caller (ADR-0131, item 4); t is nil for the making create a class has
// without writing it, which the create rule answers for.
func plainMaking(c *class, t *model.Transition) string {
	if t == nil {
		return plainRule(c, ruleCreate)
	}
	label, description := c.transitionWords(t)
	return withDescription(label+" is not open to this caller.", description)
}

// plainGuard is the message of a transition whose guard does not hold,
// to an outside caller.
func plainGuard(c *class, t *model.Transition) string {
	label, description := c.transitionWords(t)
	return withDescription(label+" cannot be taken now: its condition does not hold.", description)
}

// plainWrite is the message of a variable the write right refuses to an
// outside caller; again says it was to be brought again (refresh).
func plainWrite(c *class, variables []string, state string, again bool) string {
	words := make([]string, len(variables))
	for i, v := range variables {
		words[i] = c.variableWords(v)
	}
	verb := "changed"
	if again {
		verb = "brought again"
	}
	var msg string
	if len(words) == 1 {
		msg = words[0] + " cannot be " + verb + " by this caller"
	} else {
		msg = "None of " + strings.Join(words, ", ") + " can be " + verb + " by this caller"
	}
	if state != "" {
		msg += " while the " + c.classWords() + " is " + c.stateWords(state)
	}
	return msg + "."
}

// plainRule is the message of a rule of the class that refuses an
// outside caller to make, change, delete or see a document.
func plainRule(c *class, k accessRule) string {
	name := c.classWords()
	switch k {
	case ruleCreate:
		return capitalArticle(name) + " " + name + " cannot be made by this caller."
	case ruleUpdate:
		return "This " + name + " cannot be changed by this caller."
	case ruleDelete:
		return "This " + name + " cannot be deleted by this caller."
	default:
		return "This " + name + " cannot be seen by this caller."
	}
}

// plainRefusal is a refusal of the class's lines to an outside caller:
// its code and variable, the message given, and none of the hint and the
// place.
func plainRefusal(code, variable, message string) *Error {
	return &Error{Code: code, Variable: variable, Message: message}
}

// OutsideDefinition is a definition as an outside caller reads it
// (ADR-0127, item 4): for a class, what it needs to work with documents,
// its name, label and description, each variable's type, label,
// description, whether it is required and its list of values, each
// state with its label and description, and each transition with its
// name, label, description, from and to; for a table, its columns and
// its key; for an app, its words, without who may make a free class in
// it; a schema and words in another language as they were defined, which
// hold no line (ADR-0151). The lines, the guards, the rules, the
// formulas, who defined it, the notes and the design records are left
// out. Any other kind of definition is answered as nothing.
func OutsideDefinition(what string, d *StoredDefinition) *StoredDefinition {
	if d == nil {
		return nil
	}
	out := &StoredDefinition{Name: d.Name, Version: d.Version, Predefined: d.Predefined}
	switch what {
	case DefinitionClass:
		var def model.Definition
		if json.Unmarshal(d.Definition, &def) != nil {
			out.Definition = json.RawMessage(`{}`)
			return out
		}
		out.Definition, _ = json.Marshal(outsideClass(&def))
	case DefinitionTable:
		var def model.TableDef
		if json.Unmarshal(d.Definition, &def) != nil {
			out.Definition = json.RawMessage(`{}`)
			return out
		}
		out.Definition, _ = json.Marshal(outsideTable(&def))
	case DefinitionApp:
		var def model.AppDef
		if json.Unmarshal(d.Definition, &def) != nil {
			out.Definition = json.RawMessage(`{}`)
			return out
		}
		def.Classes = nil
		out.Definition, _ = json.Marshal(&def)
	case DefinitionSchema, DefinitionWords:
		out.Definition = d.Definition
	default:
		out.Definition = json.RawMessage(`{}`)
	}
	return out
}

type outsideClassDef struct {
	Name        string                         `json:"name"`
	Version     int                            `json:"version,omitempty"`
	Label       string                         `json:"label,omitempty"`
	Plural      string                         `json:"plural,omitempty"`
	Description string                         `json:"description,omitempty"`
	App         string                         `json:"app,omitempty"`
	Variables   map[string]*outsideVariableDef `json:"variables"`
	States      *outsideStatesDef              `json:"states,omitempty"`
	Transitions []outsideTransitionDef         `json:"transitions,omitempty"`
}

type outsideVariableDef struct {
	Type        string                         `json:"type"`
	Scale       *int                           `json:"scale,omitempty"`
	Class       model.ClassList                `json:"class,omitempty"`
	Schema      map[string]*outsideVariableDef `json:"schema,omitempty"`
	Required    bool                           `json:"required,omitempty"`
	Values      []string                       `json:"values,omitempty"`
	Label       string                         `json:"label,omitempty"`
	Description string                         `json:"description,omitempty"`
	List        bool                           `json:"list,omitempty"`
	Format      string                         `json:"format,omitempty"`
}

type outsideStatesDef struct {
	Initial      string            `json:"initial"`
	List         []string          `json:"list"`
	Final        []string          `json:"final,omitempty"`
	Labels       map[string]string `json:"labels,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
}

type outsideTransitionDef struct {
	Name        string          `json:"name,omitempty"`
	From        json.RawMessage `json:"from"`
	To          string          `json:"to,omitempty"`
	Label       string          `json:"label,omitempty"`
	Description string          `json:"description,omitempty"`
}

func outsideClass(def *model.Definition) *outsideClassDef {
	out := &outsideClassDef{Name: def.Name, Version: def.Version, Label: def.Label, Plural: def.Plural, Description: def.Description,
		App: def.App, Variables: outsideVariables(def.Variables)}
	if st := def.States; st != nil {
		out.States = &outsideStatesDef{Initial: st.Initial, List: st.List, Final: st.Final, Labels: st.Labels, Descriptions: st.Descriptions}
	}
	for _, t := range def.Transitions {
		if t.Name == "" || t.Automatic {
			// Nobody takes it by name: it is the engine's.
			continue
		}
		out.Transitions = append(out.Transitions, outsideTransitionDef{Name: t.Name, From: t.From, To: t.To, Label: t.Label, Description: t.Description})
	}
	return out
}

func outsideVariables(vars map[string]*model.VariableDef) map[string]*outsideVariableDef {
	out := make(map[string]*outsideVariableDef, len(vars))
	for name, v := range vars {
		if v == nil {
			continue
		}
		o := &outsideVariableDef{Type: v.Type, Scale: v.Scale, Class: v.Class, Required: v.Required, Values: v.Values,
			Label: v.Label, Description: v.Description, List: v.List, Format: v.Format}
		if len(v.Schema) > 0 {
			var schema map[string]*model.VariableDef
			if json.Unmarshal(v.Schema, &schema) == nil {
				o.Schema = outsideVariables(schema)
			}
		}
		out[name] = o
	}
	return out
}

type outsideTableDef struct {
	Name        string                    `json:"name"`
	App         string                    `json:"app,omitempty"`
	Version     int                       `json:"version,omitempty"`
	Label       string                    `json:"label,omitempty"`
	Description string                    `json:"description,omitempty"`
	Columns     map[string]model.FieldDef `json:"columns"`
	Key         []string                  `json:"key"`
}

func outsideTable(def *model.TableDef) *outsideTableDef {
	return &outsideTableDef{Name: def.Name, App: def.App, Version: def.Version, Label: def.Label, Description: def.Description,
		Columns: def.Columns, Key: def.Key}
}
