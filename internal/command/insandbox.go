package command

import (
	"strconv"

	"github.com/FadoDB/fadodb/internal/store"
)

// A command meant for a sandbox (ADR-0137, items 13 and 14). Whoever
// works on the server says in one member where a command is carried out:
//
//	{"class": "Expense", "values": {"what": "Train"}, "sandbox": "sandbox"}
//
// The server checks that the caller is in its sandboxes and that there is
// one of the name, and hands the command on without the member. What the
// command may do is the sandbox's to say, by the groups the caller has
// there, and it is in the sandbox's log, and in its log of refusals.
//
// Beside it a second member says that the command is played as a person
// made in that sandbox (item 23): the server hands it on with the
// command, and the sandbox looks at whether they may be played, notes who
// plays them, and carries the command out as theirs. A sandbox takes it
// from its server alone.
//
//	{"class": "Expense", "id": "E-1", "transition": "approve", "sandbox": "sandbox", "as": "test-ann"}

// InSandbox is the member that says in which sandbox of the server a
// command is carried out.
const InSandbox = "sandbox"

// PlayedAs is the member that says whom a command is played as in the
// sandbox it names.
const PlayedAs = "as"

// What the two members are.
const (
	inSandboxDoes = "a sandbox of the server to carry it out in"
	playedAsDoes  = "with sandbox: a test person made there, to do it as"
)

// removesSandbox is the command that has a member of the same name with a
// meaning of its own: the sandbox whose removal is asked about.
const removesSandbox = "preview_remove"

// GoesToSandbox reports whether a command may say that it is meant for a
// sandbox: every one but a stream, which is one connection to one
// database.
func (cmd *Command) GoesToSandbox() bool { return !cmd.Stream }

// SandboxSchema adds to the schema of the command's object the members
// that say in which sandbox it is carried out, and as whom it is played
// there.
func (cmd *Command) SandboxSchema() map[string]any {
	schema := cmd.Schema()
	if !cmd.GoesToSandbox() {
		return schema
	}
	member := Text.Schema()
	member["description"] = inSandboxDoes
	if cmd.Name == removesSandbox {
		member["description"] = "the name of a sandbox; beside a class, an app or a table, " + inSandboxDoes
	}
	as := Text.Schema()
	as["description"] = playedAsDoes
	members := schema["properties"].(map[string]any)
	members[InSandbox], members[PlayedAs] = member, as
	return schema
}

// meant reads the member.
func (c *call) meant(value []byte) *store.Error {
	if c.sandbox != nil {
		return badJSON(pointer(InSandbox), InSandbox+" is given twice", "")
	}
	if isNull(value) {
		return nil
	}
	if !Text.fits(value) {
		return badJSON(pointer(InSandbox), InSandbox+" is a "+Text.String()+", got "+short(value), "list_sandboxes lists the sandboxes by their names")
	}
	c.sandbox = value
	return nil
}

// playedAs reads the member that says whom the command is played as.
func (c *call) playedAs(value []byte) *store.Error {
	if c.as != nil {
		return badJSON(pointer(PlayedAs), PlayedAs+" is given twice", "")
	}
	if isNull(value) {
		return nil
	}
	if !Text.fits(value) || unquote(value) == "" {
		return badJSON(pointer(PlayedAs), PlayedAs+" is the id of a person made in the sandbox, got "+short(value), "list_users with the same sandbox lists them")
	}
	c.as = value
	return nil
}

// ownSandbox tells the two meanings the member has in preview_remove
// apart: alone it names the sandbox whose removal is asked about, and
// beside another thing the sandbox that thing is in.
func (c *call) ownSandbox() {
	if c.cmd.Name != removesSandbox || c.given("class") == nil && c.given("app") == nil && c.given("table") == nil {
		return
	}
	for i := range c.cmd.Fields {
		if c.cmd.Fields[i].Name == InSandbox {
			c.sandbox, c.raw[i] = c.raw[i], nil
		}
	}
}

// inSandbox hands the command on and answers what the sandbox answered.
func (c *call) inSandbox(p store.Principal) ([]byte, Note, error) {
	name := unquote(c.sandbox)
	as := ""
	if c.as != nil {
		as = unquote(c.as)
	}
	answer, err := c.s.InSandbox(c.ctx, name, as, c.cmd.Name, c.object(), store.As(p))
	if answer != nil {
		// Its refusal is in its own log.
		c.note.Sandbox, c.note.As = name, as
		return answer, c.note, err
	}
	c.kept(err)
	if p.Outside {
		err = store.ForOutside(err)
	}
	answer, err = refuse(err)
	return answer, c.note, err
}

// object is the object of the command as it was sent, without the member
// that says where it is carried out. Whom it is played as goes along: the
// sandbox reads it.
func (c *call) object() []byte {
	size := len(c.as) + len(PlayedAs) + 6
	for i := range c.raw {
		if c.raw[i] != nil {
			size += len(c.cmd.Fields[i].Name) + len(c.raw[i]) + 4
		}
	}
	out := append(make([]byte, 0, size), '{')
	for i := range c.raw {
		if c.raw[i] == nil {
			continue
		}
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = strconv.AppendQuote(out, c.cmd.Fields[i].Name)
		out = append(out, ':')
		out = append(out, c.raw[i]...)
	}
	if c.as != nil {
		if len(out) > 1 {
			out = append(out, ',')
		}
		out = append(append(out, `"`+PlayedAs+`":`...), c.as...)
	}
	return append(out, '}')
}
