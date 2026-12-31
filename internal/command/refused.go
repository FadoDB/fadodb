package command

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/FadoDB/fadodb/internal/store"
)

// A refused command is kept (ADR-0136). Exec is the one place every
// command sent by its name passes, whatever door it came by, so it is
// here that the store is told of a refusal: what the command would have
// done, read from the members of its object. A command that is carried
// out does nothing here.

// Note is what ExecNoted tells its door of the log of refusals, beside the
// answer: how many documents of a batch were refused, which the answer of
// the batch says document by document, and why the entry of a refusal
// could not be written. Both are for whoever runs the server.
//
// Sandbox is the sandbox the command was handed on to, empty for one the
// database carried out itself, and As the person it was played as there,
// empty for one of the caller's own.
type Note struct {
	Refused int
	Missing error
	Sandbox string
	As      string
}

// asks reports whether a command only asks what would happen, or tries
// something out: that it would be refused is its answer, and no refusal
// (ADR-0136, item 2).
func asks(name string) bool {
	return strings.HasPrefix(name, "preview") || strings.HasPrefix(name, "validate_") || strings.HasPrefix(name, "try_")
}

// KeepWithheld keeps that an agent called a command the door for agents
// does not offer it (ADR-0136, item 2): the command was sent, and was not
// given to the database.
func KeepWithheld(ctx context.Context, s *store.Store, p store.Principal, name string, object []byte) error {
	cmd, ok := byName[name]
	if !ok || cmd.Users && !s.KeepsUsers() {
		return nil
	}
	c := &call{ctx: ctx, s: s, cmd: cmd, caller: p}
	if e := c.read(object); e != nil {
		// What it named is not known then; that it was called is.
		c.raw = [maxFields][]byte{}
	}
	return c.keep(&store.Error{Code: store.CodeNotAllowed})
}

// keep tells the store that the command was refused with err, and answers
// why the entry could not be written, when it could not.
func (c *call) keep(err error) error {
	if asks(c.cmd.Name) {
		return nil
	}
	p := c.acting()
	t := c.tried()
	if c.cmd.Name == "transition_many" {
		// The call was refused, and so each document it named: every one
		// has its entry, where whoever reads the document finds it.
		refusal, ok := err.(*store.Error)
		if ids, e := c.texts("ids"); ok && e == nil && len(ids) > 0 {
			moves := make([]store.MoveOutcome, len(ids))
			for i, id := range ids {
				moves[i] = store.MoveOutcome{ID: id, Refusal: refusal}
			}
			_, missing := c.s.KeepMoves(c.ctx, p, t, moves)
			return missing
		}
	}
	return c.s.KeepRefusal(c.ctx, p, t, err)
}

// kept keeps the refusal of the command and tells the door when its entry
// could not be written.
func (c *call) kept(err error) {
	c.note.Missing = c.keep(err)
}

// moved tells the store which documents of a batch were refused.
func (c *call) moved(moves []store.MoveOutcome) {
	for i := range moves {
		if moves[i].Refusal == nil {
			continue
		}
		refused, missing := c.s.KeepMoves(c.ctx, c.acting(), c.tried(), moves)
		c.note = Note{Refused: refused, Missing: missing}
		return
	}
}

// acting is the caller with whom the command says it acts for.
func (c *call) acting() store.Principal {
	p := c.caller
	if value := c.given("for"); value != nil {
		p.For = unquote(value)
	}
	return p
}

// tried is what the command would have done, by the members of its
// object. What is secret or long is not among it: the value of a secret,
// the words of a comment, a statement, a definition and a message; what
// they are of is.
//
// Of a command that was to be handed on to a sandbox it holds the name of
// the sandbox alone: what else it names is there and not here.
func (c *call) tried() store.Tried {
	if c.sandbox != nil {
		return store.Tried{Command: c.cmd.Name, Change: c.cmd.Mark != Reads, Name: unquote(c.sandbox)}
	}
	t := store.Tried{Command: c.cmd.Name, Change: c.cmd.Mark != Reads,
		Class: c.text("class"), ID: c.text("id"), Table: c.text("table"), User: c.text("user"), Group: c.text("group"),
		ValuesText: c.given("values")}
	name := c.text("name")
	switch c.cmd.Name {
	case "create":
		// The making it named (ADR-0131, item 3), as a transition's name.
		t.Name = c.text("transition")
	case "create_many":
		t.RowsText, t.RowsUnder = c.given("documents"), "values"
		t.Name = c.text("transition")
	case "import_rows":
		t.RowsText = c.given("rows")
	case "delete_rows":
		t.RowsText = c.given("keys")
	case "row_history":
		t.ValuesText = c.given("key")
	case "transition", "transition_many":
		t.Name = c.text("transition")
	case "reset", "refresh":
		t.Variables, _ = c.texts("variables")
	case "comment", "live", "lineage":
		t.Variables = one(c.text("variable"))
	case "resolve":
		t.Name = c.text("thread")
	case "accept", "reject":
		t.Name = c.text("suggestion")
	case "define_class", "define_table", "define_schema", "define_app", "define_action", "define_inlet":
		t.Name = named(c.given("definition"))
	case "define_classes":
		t.Name = namedAll(c.given("definitions"))
	case "define_words":
		t.Class, t.Table, t.Name = wordsOf(c.given("definition"))
	case "get_words", "list_words", "remove_words":
		if t.Name = c.text("schema"); t.Name == "" {
			t.Name = c.text("language")
		}
	case "remove_class", "get_class":
		t.Class = name
	case "remove_table", "get_table":
		t.Table = name
	case "create_group", "set_group", "get_group", "remove_group", "group_changes":
		t.Group = name
	case "create_user", "set_user", "get_user", "user_changes":
		t.User, t.ID = c.text("id"), ""
		t.Groups, t.System = c.groups("groups"), c.groups("system_groups")
	case "set_secret", "remove_secret":
		t.Name = c.text("connection") + "/" + c.text("secret")
	case "set_connection":
		t.Name = c.text("connection")
	case "revoke_key":
		t.Name = c.text("key")
	case "add_client":
		t.Name, t.ID = c.text("id"), ""
	case "preview_import", "import_app":
		t.Name = c.text("from_sandbox")
	default:
		// The one thing the command names, whatever it is called.
		if t.Name = name; t.Name == "" {
			for _, member := range [...]string{"inlet", "action_key", "passkey", "phone", "session", "client", "grant", "app"} {
				if t.Name = c.text(member); t.Name != "" {
					break
				}
			}
		}
	}
	switch c.cmd.Name {
	case "define_class":
		t.Class, t.Name = t.Name, ""
	case "define_table":
		t.Table, t.Name = t.Name, ""
	case "definitions":
		switch c.text("what") {
		case store.DefinitionClass:
			t.Class, t.Name = t.Name, ""
		case store.DefinitionTable:
			t.Table, t.Name = t.Name, ""
		}
	}
	return t
}

func one(name string) []string {
	if name == "" {
		return nil
	}
	return []string{name}
}

// groups are the groups a command asks for a user, nil when it asks for
// none.
func (c *call) groups(member string) *[]string {
	if c.given(member) == nil {
		return nil
	}
	list, e := c.texts(member)
	if e != nil {
		return nil
	}
	if list == nil {
		list = []string{}
	}
	return &list
}

// named is the name a definition gives itself, "" when it has none.
func named(definition []byte) string {
	var d struct {
		Name json.RawMessage `json:"name"`
	}
	if json.Unmarshal(definition, &d) != nil || len(d.Name) == 0 || d.Name[0] != '"' {
		return ""
	}
	return unquote(d.Name)
}

// namedAll are the names of several definitions, with commas between.
func namedAll(definitions []byte) string {
	var list []json.RawMessage
	if json.Unmarshal(definitions, &list) != nil {
		return ""
	}
	names := make([]string, 0, len(list))
	for _, d := range list {
		if name := named(d); name != "" {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// wordsOf is what a definition of words is of: the class or the table,
// and otherwise the schema, as the name.
func wordsOf(definition []byte) (class, table, name string) {
	var d struct {
		Class, Table, Schema any
	}
	if json.Unmarshal(definition, &d) != nil {
		return "", "", ""
	}
	class, _ = d.Class.(string)
	table, _ = d.Table.(string)
	name, _ = d.Schema.(string)
	return class, table, name
}
