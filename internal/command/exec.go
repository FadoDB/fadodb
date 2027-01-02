package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/store"
)

// OutsideClosed is what a user that talks to people outside the company
// is told of a command the table does not open to it (ADR-0151, item 1).
const OutsideClosed = store.OutsideClosed

// maxFields is the most members the object of a command has: 13 since
// create_user took outside (ADR-0127).
const maxFields = 13

// call is one command while it runs: who sent it, its members as they
// were given, the options made of them and the answer being written.
type call struct {
	ctx  context.Context
	s    *store.Store
	cmd  *Command
	raw  [maxFields][]byte
	opts []store.Option
	out  []byte
	// caller is who calls, for a command that takes no option and still
	// answers what depends on them: the design records a definition
	// counts (ADR-0114, item 10).
	caller store.Principal
	// note is what the door is told beside the answer (ExecNoted).
	note Note
	// sandbox is the member of that name, of a command meant for a sandbox
	// of the server (insandbox.go); nil for every other.
	sandbox []byte
	// as is the member of that name beside it: whom the command is played
	// as there.
	as []byte
}

// given is the value of a member, nil when it was not given.
func (c *call) given(name string) []byte {
	for i := range c.cmd.Fields {
		if c.cmd.Fields[i].Name == name {
			return c.raw[i]
		}
	}
	return nil
}

// Exec runs one command (ADR-0055, item 10): it takes the caller, the
// name of the command and its object, makes the call of the engine the
// command is, and returns the answer, one JSON object.
//
// A command that was refused answers {"error": …}, and the error says
// so to the door that carries the answer: a *store.Error, whose code the
// caller branches on; model.Diagnostics for a definition that was
// refused, whose findings are in the answer; or, for a failure that is
// no refusal, any other error, whose words are for the server's log and
// are not in the answer. Code gives the code of each.
//
// The caller is the door's to know (item 4). The one thing the object
// says about it is for, whom it acts for, which the engine checks.
//
// Every refusal is kept in the log of refusals before it is answered
// (ADR-0136), but that of a command that could not be read, or that only
// asks.
func Exec(ctx context.Context, s *store.Store, p store.Principal, name string, object []byte) ([]byte, error) {
	answer, _, err := ExecNoted(ctx, s, p, name, object)
	return answer, err
}

// ExecNoted is Exec for a door that tells whoever runs it what came of
// the log of refusals. The note is a value and not a pointer to fill, so
// that a command that is carried out costs its door no allocation.
func ExecNoted(ctx context.Context, s *store.Store, p store.Principal, name string, object []byte) ([]byte, Note, error) {
	cmd, ok := byName[name]
	if !ok {
		answer, err := refuse(unknownCommand(name))
		return answer, Note{}, err
	}
	if cmd.Users && !s.KeepsUsers() {
		// A database whose program says itself who is calling keeps no
		// users: the lists these commands keep would be read by nobody
		// (ADR-0057, item 9).
		answer, err := refuse(&store.Error{Code: CodeUnknownCommand, Message: "this database does not offer " + name + ": it keeps no users of its own",
			Hint: "the program that serves it says itself who is calling; users, groups and keys are kept by a database a server opens for callers of its own, as fadodb serve does"})
		return answer, Note{}, err
	}
	c := &call{ctx: ctx, s: s, cmd: cmd}
	if p.Outside && !cmd.Outside {
		return c.closed(p, object)
	}
	if e := c.read(object); e != nil {
		answer, err := refuse(e)
		return answer, Note{}, err
	}
	c.caller = p
	if c.sandbox != nil {
		return c.inSandbox(p)
	}
	if c.as != nil {
		if !p.HandedOn() {
			answer, err := refuse(badJSON(pointer(PlayedAs), "a command is played as somebody else in a sandbox alone, and this one names none",
				"a server that makes sandboxes takes "+InSandbox+" beside "+PlayedAs+"; a command is otherwise of whoever sends it"))
			return answer, Note{}, err
		}
		// A server handed the command on to be played (ADR-0137, item 23):
		// from here on it is of the person who is played.
		played, err := s.Play(ctx, p, unquote(c.as), c.tried())
		if err != nil {
			c.kept(err)
			answer, err := refuse(err)
			return answer, c.note, err
		}
		p, c.caller = played, played
		if p.Outside && !cmd.Outside {
			// The person played talks to outsiders, and the command is
			// not open to them there either.
			return c.closed(p, nil)
		}
	}
	if e := c.options(p); e != nil {
		c.kept(e)
		answer, err := refuse(e)
		return answer, c.note, err
	}
	c.out = make([]byte, 0, 512)
	if err := cmd.run(c); err != nil {
		c.kept(err)
		if p.Outside {
			// An outside caller hears no line of the class (ADR-0127,
			// item 2): the refusals of the lines were worded for it where
			// they were made, and this takes the hint and the place from
			// every other forbidden and guard_false.
			err = store.ForOutside(err)
		}
		answer, err := refuse(err)
		return answer, c.note, err
	}
	return c.out, c.note, nil
}

// closed refuses a command the table does not open to a caller that
// talks to people outside the company (ADR-0151, item 1), before
// anything of the database is read and whatever its object holds: such a
// caller is told the same of a command it sent well and of one it sent
// badly. The refusal is kept as every other is, with what the command
// named where its object could be read; object is nil for a command
// already read.
func (c *call) closed(p store.Principal, object []byte) ([]byte, Note, error) {
	if object != nil {
		if e := c.read(object); e != nil {
			// What it named is not known then; that it was sent is.
			c.raw, c.sandbox, c.as = [maxFields][]byte{}, nil, nil
		}
	}
	c.caller = p
	err := &store.Error{Code: store.CodeForbidden, Message: OutsideClosed}
	c.kept(err)
	answer, _ := refuse(err)
	return answer, c.note, err
}

// Code is the code of an error Exec returned, as a door needs it to pick
// a status: the code of a refusal, bad_definition for a definition that
// was refused, and internal for anything else.
func Code(err error) string {
	if err == nil {
		return ""
	}
	var refusal *store.Error
	if errors.As(err, &refusal) {
		return refusal.Code
	}
	var findings model.Diagnostics
	if errors.As(err, &findings) {
		return CodeBadDefinition
	}
	return CodeInternal
}

// refuse writes the answer of a command that did not run.
func refuse(err error) ([]byte, error) {
	var refusal *store.Error
	if errors.As(err, &refusal) {
		text, _ := Marshal(refusal)
		out := make([]byte, 0, len(text)+12)
		out = append(out, `{"error":`...)
		out = append(out, text...)
		return append(out, '}'), err
	}
	var findings model.Diagnostics
	if errors.As(err, &findings) {
		refusing := 0
		for _, d := range findings {
			if !d.Note {
				refusing++
			}
		}
		message := strconv.Itoa(refusing) + " findings refuse the definition"
		if refusing == 1 {
			message = "1 finding refuses the definition"
		}
		text, _ := Marshal(struct {
			Error       *store.Error      `json:"error"`
			Diagnostics model.Diagnostics `json:"diagnostics"`
		}{&store.Error{Code: CodeBadDefinition, Message: message}, findings})
		return text, err
	}
	return []byte(`{"error":{"code":"internal","message":"the command failed in the engine; the program that runs it has the words"}}`), err
}

func unknownCommand(name string) *store.Error {
	e := &store.Error{Code: CodeUnknownCommand, Message: "no command is named " + strconv.Quote(name)}
	// A name that is a call of the Go API, or a command in another case,
	// is one edit away.
	lower := strings.ToLower(name)
	for _, c := range commands {
		if c.Name == lower || strings.EqualFold(c.Call, name) || strings.ReplaceAll(c.Name, "_", "") == strings.ReplaceAll(lower, "-", "") {
			e.Hint = "the command is " + c.Name
			return e
		}
	}
	e.Hint = "a command is a call of the Go API in lower case with underscores, such as create, transition or define_class"
	return e
}

// read takes the object apart, member by member.
func (c *call) read(object []byte) *store.Error {
	if !json.Valid(object) {
		return badJSON("", c.cmd.Name+" was sent something that is not JSON", "send one JSON object; {} for a command that takes nothing")
	}
	var seen [maxFields]bool
	isObject, e := members(object, func(name string, value []byte) *store.Error {
		for i := range c.cmd.Fields {
			f := &c.cmd.Fields[i]
			if f.Name != name {
				continue
			}
			if seen[i] {
				return badJSON(pointer(name), name+" is given twice", "")
			}
			seen[i] = true
			if isNull(value) {
				return nil
			}
			if !f.Kind.fits(value) {
				return badJSON(pointer(name), name+" is a "+f.Kind.String()+", got "+short(value), "")
			}
			c.raw[i] = value
			return nil
		}
		if name == InSandbox && c.cmd.GoesToSandbox() {
			return c.meant(value)
		}
		if name == PlayedAs && c.cmd.GoesToSandbox() {
			return c.playedAs(value)
		}
		return badJSON(pointer(name), c.cmd.Name+" takes no "+strconv.Quote(name), c.cmd.takesText())
	})
	if !isObject {
		return badJSON("", c.cmd.Name+" was sent JSON that is not an object", "send one JSON object; {} for a command that takes nothing")
	}
	if e != nil {
		return e
	}
	for i := range c.cmd.Fields {
		if f := &c.cmd.Fields[i]; f.Required && c.raw[i] == nil {
			return badJSON(pointer(f.Name), c.cmd.Name+" needs "+f.Name+": "+f.Does, c.cmd.takesText())
		}
	}
	c.ownSandbox()
	return nil
}

// takesText lists the members of the command's object, for a hint.
func (cmd *Command) takesText() string {
	if len(cmd.Fields) == 0 {
		return cmd.Name + " takes nothing: send {}"
	}
	names := make([]string, 0, len(cmd.Fields))
	for i := range cmd.Fields {
		if !cmd.Fields[i].Refused {
			names = append(names, cmd.Fields[i].Name)
		}
	}
	return cmd.Name + " takes " + strings.Join(names, ", ")
}

// short is a value as a refusal quotes it: whole when it is short.
func short(value []byte) string {
	if len(value) <= 40 {
		return string(value)
	}
	return string(value[:37]) + "…"
}

// options makes the options of the call from the caller and the six
// members that mean the same in every command (item 3).
func (c *call) options(p store.Principal) *store.Error {
	if c.cmd.takes == asNobody {
		return nil
	}
	if value := c.given("for"); value != nil {
		named := unquote(value)
		if p.For != "" && named != p.For {
			// An agent a person connected acts for that person alone, as
			// its pass says (ADR-0071, item 7).
			return &store.Error{Code: store.CodeForbidden, Path: "/for", Message: p.ID + " acts for " + p.For + " alone, as its pass says, and the command names " + strconv.Quote(named),
				Hint: "leave for out: the agent acts for the person who connected it"}
		}
		p.For = named
	}
	c.opts = make([]store.Option, 1, 6)
	c.opts[0] = store.As(p)
	if value := c.given("key"); value != nil {
		c.opts = append(c.opts, store.Key(unquote(value)))
	}
	if value := c.given("business_date"); value != nil {
		d, e := day(value)
		if e != nil {
			return e
		}
		c.opts = append(c.opts, store.BusinessDate(d))
	}
	if value := c.given("reason"); value != nil {
		c.opts = append(c.opts, store.Reason(unquote(value)))
	}
	if value := c.given("at"); value != nil {
		t, e := moment(value)
		if e != nil {
			return e
		}
		c.opts = append(c.opts, store.At(t))
	}
	if c.cmd.takes&takesVersion != 0 {
		if value := c.given("version"); value != nil {
			n, e := version("/version", value)
			if e != nil {
				return e
			}
			c.opts = append(c.opts, store.Saw(n))
		}
	}
	return nil
}

// The answers. A member is written under its name; a list that is empty
// is written [], never null.

func (c *call) open(member string) {
	c.out = append(c.out, '{', '"')
	c.out = append(c.out, member...)
	c.out = append(c.out, '"', ':')
}

func (c *call) next(member string) {
	c.out = append(c.out, ',', '"')
	c.out = append(c.out, member...)
	c.out = append(c.out, '"', ':')
}

func (c *call) close() { c.out = append(c.out, '}') }

// linked gives each document of a class its link (ADR-0111), when the
// program said where documents open: after the command, outside its
// transaction. The app and the class are filled in once for the lot.
func (c *call) linked(class string, ids int, set func(i int, link func(id string) string)) {
	if ids == 0 {
		return
	}
	if link := c.s.DocumentLink(class); link != nil {
		for i := 0; i < ids; i++ {
			set(i, link)
		}
	}
}

// linkedRows gives the documents behind a number their links, as a
// document's own (ADR-0111).
func (c *call) linkedRows(page *store.Documents) {
	if page != nil {
		c.linked(c.text("class"), len(page.Rows), func(i int, link func(string) string) { page.Rows[i].Link = link(page.Rows[i].ID) })
	}
}

// document answers {"document": …}.
func (c *call) document(d *store.Document, err error) error {
	if err != nil {
		return err
	}
	if d != nil {
		c.linked(d.Class, 1, func(_ int, link func(string) string) { d.Link = link(d.ID) })
	}
	c.open("document")
	if c.out, err = appendDocument(c.out, d); err != nil {
		return err
	}
	c.close()
	return nil
}

// answerDocuments answers {"documents": […]}.
func (c *call) answerDocuments(docs []*store.Document, err error) error {
	if err != nil {
		return err
	}
	if len(docs) > 0 && docs[0] != nil {
		// The documents of one command are of one class.
		c.linked(docs[0].Class, len(docs), func(i int, link func(string) string) {
			if docs[i] != nil {
				docs[i].Link = link(docs[i].ID)
			}
		})
	}
	c.open("documents")
	c.out = append(c.out, '[')
	for i, d := range docs {
		if i > 0 {
			c.out = append(c.out, ',')
		}
		if c.out, err = appendDocument(c.out, d); err != nil {
			return err
		}
	}
	c.out = append(c.out, ']')
	c.close()
	return nil
}

// outcomes answers the outcomes of a batch, each with its id and the
// document or the refusal.
func (c *call) outcomes(moves []store.MoveOutcome, err error) error {
	if err != nil {
		return err
	}
	for i := range moves {
		if d := moves[i].Document; d != nil {
			// A batch moves documents of one class.
			if link := c.s.DocumentLink(d.Class); link != nil {
				for j := range moves {
					if moves[j].Document != nil {
						moves[j].Document.Link = link(moves[j].Document.ID)
					}
				}
			}
			break
		}
	}
	c.open("outcomes")
	c.out = append(c.out, '[')
	for i := range moves {
		if i > 0 {
			c.out = append(c.out, ',')
		}
		m := &moves[i]
		c.out = append(c.out, `{"id":`...)
		c.out = appendString(c.out, m.ID)
		if m.Document != nil {
			c.out = append(c.out, `,"document":`...)
			if c.out, err = appendDocument(c.out, m.Document); err != nil {
				return err
			}
		}
		if m.Refusal != nil {
			text, _ := Marshal(m.Refusal)
			c.out = append(c.out, `,"refusal":`...)
			c.out = append(c.out, text...)
		}
		c.out = append(c.out, '}')
	}
	c.out = append(c.out, ']')
	c.close()
	return nil
}

// answer writes {"member": value} through encoding/json.
func (c *call) answer(member string, value any, err error) error {
	if err != nil {
		return err
	}
	text, err := Marshal(value)
	if err != nil {
		return err
	}
	c.open(member)
	c.out = append(c.out, text...)
	c.close()
	return nil
}

// empty answers {}.
func (c *call) empty(err error) error {
	if err != nil {
		return err
	}
	c.out = append(c.out, '{', '}')
	return nil
}

// whole answers a value whose members are the answer's own.
func (c *call) whole(value any, err error) error {
	if err != nil {
		return err
	}
	text, err := Marshal(value)
	if err != nil {
		return err
	}
	c.out = append(c.out, text...)
	return nil
}

// list is a list as an answer writes it: [] when it has nothing.
func list[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

// Documents.

func runCreate(c *call) error {
	values, e := c.values("values")
	if e != nil {
		return e
	}
	if id := c.given("id"); id != nil {
		c.opts = append(c.opts, store.WithID(unquote(id)))
	}
	// The making the create takes (ADR-0131, item 3).
	if making := c.text("transition"); making != "" {
		c.opts = append(c.opts, store.Making(making))
	}
	return c.document(c.s.Create(c.ctx, c.text("class"), values, c.opts...))
}

func runCreateMany(c *call) error {
	docs, e := c.documentValues("documents")
	if e != nil {
		return e
	}
	if making := c.text("transition"); making != "" {
		c.opts = append(c.opts, store.Making(making))
	}
	return c.answerDocuments(c.s.CreateMany(c.ctx, c.text("class"), docs, c.opts...))
}

func runGet(c *call) error {
	return c.document(c.s.Get(c.ctx, c.text("class"), c.text("id"), c.opts...))
}

func runSet(c *call) error {
	values, e := c.values("values")
	if e != nil {
		return e
	}
	return c.document(c.s.Set(c.ctx, c.text("class"), c.text("id"), values, c.opts...))
}

func runReset(c *call) error {
	variables, e := c.texts("variables")
	if e != nil {
		return e
	}
	return c.document(c.s.Reset(c.ctx, c.text("class"), c.text("id"), variables, c.opts...))
}

func runRefresh(c *call) error {
	variables, e := c.texts("variables")
	if e != nil {
		return e
	}
	return c.document(c.s.Refresh(c.ctx, c.text("class"), c.text("id"), variables, c.opts...))
}

func runTransition(c *call) error {
	values, e := c.values("values")
	if e != nil {
		return e
	}
	return c.document(c.s.Transition(c.ctx, c.text("class"), c.text("id"), c.text("transition"), values, c.opts...))
}

func runTransitionMany(c *call) error {
	ids, values, e := c.batch()
	if e != nil {
		return e
	}
	moves, err := c.s.TransitionMany(c.ctx, c.text("class"), c.text("transition"), ids, values, c.opts...)
	c.moved(moves)
	return c.outcomes(moves, err)
}

func runPreviewMany(c *call) error {
	ids, values, e := c.batch()
	if e != nil {
		return e
	}
	return c.outcomes(c.s.PreviewMany(c.ctx, c.text("class"), c.text("transition"), ids, values, c.opts...))
}

func (c *call) batch() ([]string, store.Values, *store.Error) {
	ids, e := c.texts("ids")
	if e != nil {
		return nil, nil, e
	}
	// The version of each document its sender read (ADR-0078, item 2).
	saw, e := c.versions("versions")
	if e != nil {
		return nil, nil, e
	}
	if saw != nil {
		c.opts = append(c.opts, store.SawEach(saw))
	}
	values, e := c.values("values")
	return ids, values, e
}

func runDelete(c *call) error {
	gone, err := c.s.DeleteAll(c.ctx, c.text("class"), c.text("id"), c.opts...)
	return c.whole(gone, err)
}

func runTransitions(c *call) error {
	infos, err := c.s.Transitions(c.ctx, c.text("class"), c.text("id"), c.opts...)
	return c.answer("transitions", list(infos), err)
}

// runLive works a live variable out for the caller (ADR-0076, item 7).
func runLive(c *call) error {
	r := store.LiveRead{Class: c.text("class"), ID: c.text("id"), Variable: c.text("variable"), Where: c.text("where")}
	var e *store.Error
	if r.Values, e = c.values("values"); e != nil {
		return e
	}
	if r.Order, e = c.texts("order"); e != nil {
		return e
	}
	if r.Fields, e = c.texts("fields"); e != nil {
		return e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	offset, e := c.integer("offset")
	if e != nil {
		return e
	}
	r.Limit, r.Offset = int(limit), int(offset)
	v, err := c.s.LivePage(c.ctx, r, c.opts...)
	if err != nil {
		return err
	}
	// One value answers {"value": …}; a list its columns, its rows and
	// whether rows follow, which the value writes itself.
	text, err := Marshal(v)
	if err != nil {
		return err
	}
	c.out = append(c.out, text...)
	return nil
}

func runDue(c *call) error {
	due, err := c.s.Due(c.ctx, c.text("class"), c.opts...)
	return c.answer("due", list(due), err)
}

// runWaiting answers what waits for the caller, or for whoever the
// caller acts for (ADR-0123).
func runWaiting(c *call) error {
	ask := store.WaitingAsk{Class: c.text("class"), App: c.text("app")}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	offset, e := c.integer("offset")
	if e != nil {
		return e
	}
	ask.Limit, ask.Offset = int(limit), int(offset)
	waiting, err := c.s.Waiting(c.ctx, ask, c.opts...)
	if waiting != nil {
		// The documents are of several classes: each class says once
		// where its documents open (ADR-0111).
		links := map[string]func(string) string{}
		for i := range waiting.Documents {
			d := &waiting.Documents[i]
			link, asked := links[d.Class]
			if !asked {
				link = c.s.DocumentLink(d.Class)
				links[d.Class] = link
			}
			if link != nil {
				d.Link = link(d.ID)
			}
		}
	}
	return c.answer("waiting", waiting, err)
}

func runHistory(c *call) error {
	rows, err := c.s.History(c.ctx, c.text("class"), c.text("id"), c.opts...)
	c.linked(c.text("class"), len(rows), func(i int, link func(string) string) { rows[i].Link = link(rows[i].ID) })
	return c.answer("versions", list(rows), err)
}

func runVersion(c *call) error {
	version, e := c.integer("version")
	if e != nil {
		return e
	}
	row, err := c.s.Version(c.ctx, c.text("class"), c.text("id"), version, c.opts...)
	if row != nil {
		c.linked(row.Class, 1, func(_ int, link func(string) string) { row.Link = link(row.ID) })
	}
	return c.answer("version", row, err)
}

func runEvents(c *call) error {
	events, err := c.s.Events(c.ctx, c.text("class"), c.text("id"), c.opts...)
	return c.answer("events", list(events), err)
}

// runComment writes a comment on a document (ADR-0098), on words of it,
// a suggestion or an answer in a thread (ADR-0121).
func runComment(c *call) error {
	ask := store.CommentAsk{Variable: c.text("variable"), Words: c.text("words"), ReplyTo: c.text("reply_to")}
	if c.given("replace_with") != nil {
		with := c.text("replace_with")
		ask.ReplaceWith = &with
	}
	made, err := c.s.CommentWith(c.ctx, c.text("class"), c.text("id"), c.text("text"), ask, c.opts...)
	return c.answer("comment", made, err)
}

// runResolve resolves a thread (ADR-0121).
func runResolve(c *call) error {
	made, err := c.s.Resolve(c.ctx, c.text("class"), c.text("id"), c.text("thread"), c.text("text"), c.opts...)
	return c.answer("comment", made, err)
}

// runAccept accepts a suggestion (ADR-0121).
func runAccept(c *call) error {
	return c.document(c.s.Accept(c.ctx, c.text("class"), c.text("id"), c.text("suggestion"), c.text("transition"), c.opts...))
}

// runReject rejects a suggestion (ADR-0121).
func runReject(c *call) error {
	made, err := c.s.Reject(c.ctx, c.text("class"), c.text("id"), c.text("suggestion"), c.text("text"), c.opts...)
	return c.answer("comment", made, err)
}

// runComments reads the comments on a document, oldest first.
func runComments(c *call) error {
	comments, err := c.s.Comments(c.ctx, c.text("class"), c.text("id"), c.opts...)
	return c.answer("comments", list(comments), err)
}

// runSubscribe refuses the stream of changes to Exec, which answers one
// object.
func runSubscribe(*call) error {
	return &store.Error{Code: store.CodeNotSupported, Message: "subscribe answers a stream of events, and a command run this way answers one object",
		Hint: "a Go program opens the stream with the call Subscribe; over HTTP it is POST /v1/subscribe, whose reply stays open"}
}

// runWaitForChanges answers the events after a place, waiting for the
// first when there is none yet (ADR-0064, ruling 3).
func runWaitForChanges(c *call) error {
	var f store.ChangeFilter
	var e *store.Error
	if f.Classes, e = c.texts("classes"); e != nil {
		return e
	}
	if f.Kinds, e = c.texts("kinds"); e != nil {
		return e
	}
	if f.ToStates, e = c.texts("to_states"); e != nil {
		return e
	}
	f.After = c.text("after")
	var w store.Wait
	seconds, e := c.integer("seconds")
	if e != nil {
		return e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	w.Seconds, w.Limit = clamp(seconds), clamp(limit)
	waited, err := c.s.WaitForChanges(c.ctx, f, w, c.opts...)
	if err != nil {
		return err
	}
	text, err := Marshal(waited)
	if err != nil {
		return err
	}
	c.out = append(c.out, text...)
	return nil
}

// clamp is a whole number of the object as an int, kept within what the
// engine refuses by its bounds so that a number too large for an int is
// refused as too large and not turned into another.
func clamp(n int64) int {
	const most = 1 << 30
	switch {
	case n > most:
		return most
	case n < -most:
		return -most
	}
	return int(n)
}

// Subscription reads the object of the command subscribe (ADR-0058,
// item 2), for the door that answers it with a stream: the filter of
// the stream, and the caller as the engine is told of it. An object
// that says for whom the caller acts is passed on, and the engine
// refuses it in its own words: a stream is heard as oneself.
func Subscription(p store.Principal, object []byte) (store.ChangeFilter, store.Principal, []store.Option, error) {
	var f store.ChangeFilter
	c := &call{cmd: byName["subscribe"]}
	if e := c.read(object); e != nil {
		return f, p, nil, e
	}
	var e *store.Error
	if f.Classes, e = c.texts("classes"); e != nil {
		return f, p, nil, e
	}
	if f.Kinds, e = c.texts("kinds"); e != nil {
		return f, p, nil, e
	}
	if f.ToStates, e = c.texts("to_states"); e != nil {
		return f, p, nil, e
	}
	f.After = c.text("after")
	if value := c.given("for"); value != nil {
		p.For = unquote(value)
	}
	// A content administrator hears past the read rule only with a
	// reason, which the log of reads keeps (ADR-0067).
	var opts []store.Option
	if reason := c.text("reason"); reason != "" {
		opts = append(opts, store.Reason(reason))
	}
	return f, p, opts, nil
}

func runPreview(c *call) error {
	values, e := c.values("values")
	if e != nil {
		return e
	}
	pv, err := c.s.Preview(c.ctx, c.text("class"), c.text("id"), values, c.text("transition"), c.opts...)
	return c.answer("preview", pv, err)
}

func runPreviewDelete(c *call) error {
	pv, err := c.s.PreviewDelete(c.ctx, c.text("class"), c.text("id"), c.opts...)
	return c.answer("preview", pv, err)
}

func (c *call) filter() (store.Filter, *store.Error) {
	f := store.Filter{Class: c.text("class"), Where: c.text("where")}
	var e *store.Error
	if f.Order, e = c.texts("order"); e != nil {
		return f, e
	}
	if f.Fields, e = c.texts("fields"); e != nil {
		return f, e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return f, e
	}
	offset, e := c.integer("offset")
	f.Limit, f.Offset = int(limit), int(offset)
	return f, e
}

func runQuery(c *call) error {
	f, e := c.filter()
	if e != nil {
		return e
	}
	return c.answerDocuments(c.s.Query(c.ctx, f, c.opts...))
}

func runCount(c *call) error {
	n, err := c.s.Count(c.ctx, store.Filter{Class: c.text("class"), Where: c.text("where")}, c.opts...)
	return c.answer("count", n, err)
}

// runFlow answers the flow of a class (ADR-0063).
func runFlow(c *call) error {
	var period store.FlowPeriod
	var e *store.Error
	if period.Since, e = c.moment("since"); e != nil {
		return e
	}
	if period.Until, e = c.moment("until"); e != nil {
		return e
	}
	period.Spread = c.flag("spread")
	ask, given, e := c.documentsAsk()
	if e != nil {
		return e
	}
	if given {
		documents, err := c.s.FlowDocuments(c.ctx, c.text("class"), period, ask, c.opts...)
		c.linkedRows(documents)
		return c.answer("documents", documents, err)
	}
	flow, err := c.s.Flow(c.ctx, c.text("class"), period, c.opts...)
	return c.answer("flow", flow, err)
}

// runThroughput answers how many documents of a class were made and how
// many finished in each period (ADR-0096).
func runThroughput(c *call) error {
	var ask store.ThroughputAsk
	var e *store.Error
	if ask.Since, e = c.moment("since"); e != nil {
		return e
	}
	if ask.Until, e = c.moment("until"); e != nil {
		return e
	}
	ask.By = c.text("by")
	documents, given, e := c.documentsAsk()
	if e != nil {
		return e
	}
	if given {
		page, err := c.s.ThroughputDocuments(c.ctx, c.text("class"), ask, documents, c.opts...)
		c.linkedRows(page)
		return c.answer("documents", page, err)
	}
	throughput, err := c.s.Throughput(c.ctx, c.text("class"), ask, c.opts...)
	return c.answer("throughput", throughput, err)
}

// runPaths answers the paths the documents of a class took (ADR-0097).
func runPaths(c *call) error {
	var ask store.PathsAsk
	var e *store.Error
	if ask.Since, e = c.moment("since"); e != nil {
		return e
	}
	if ask.Until, e = c.moment("until"); e != nil {
		return e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	ask.Limit = int(limit)
	documents, given, e := c.documentsAsk()
	if e != nil {
		return e
	}
	if given {
		page, err := c.s.PathsDocuments(c.ctx, c.text("class"), ask, documents, c.opts...)
		c.linkedRows(page)
		return c.answer("documents", page, err)
	}
	paths, err := c.s.Paths(c.ctx, c.text("class"), ask, c.opts...)
	return c.answer("paths", paths, err)
}

// runLineage answers where a value comes from (ADR-0099, part 2).
func runLineage(c *call) error {
	var ask store.LineageAsk
	version, e := c.integer("version")
	if e != nil {
		return e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	offset, e := c.integer("offset")
	if e != nil {
		return e
	}
	ask.Version, ask.Limit, ask.Offset = version, int(limit), int(offset)
	if c.flag("guard") {
		if c.text("variable") != "" {
			return badJSON("/variable", "lineage answers a value or what a guard saw, and not both", "leave variable out to ask about the guard")
		}
		lineage, err := c.s.GuardLineage(c.ctx, c.text("class"), c.text("id"), ask, c.opts...)
		return c.answer("lineage", lineage, err)
	}
	if c.text("variable") == "" {
		return badJSON("/variable", "lineage needs the variable whose value is asked about", "name the variable, or give guard: true to ask what the guard of a move saw")
	}
	lineage, err := c.s.Lineage(c.ctx, c.text("class"), c.text("id"), c.text("variable"), ask, c.opts...)
	return c.answer("lineage", lineage, err)
}

func runSQL(c *call) error {
	args, e := c.scalars("args")
	if e != nil {
		return e
	}
	rows, err := c.s.SQL(c.ctx, c.text("statement"), args, c.opts...)
	if err != nil {
		return err
	}
	columns, _ := Marshal(list(rows.Columns))
	data, err := Marshal(list(rows.Rows))
	if err != nil {
		return err
	}
	c.open("columns")
	c.out = append(c.out, columns...)
	c.next("rows")
	c.out = append(c.out, data...)
	c.close()
	return nil
}

// Definitions.

// stored answers a definition as it was given, under the member.
func (c *call) stored(member, what, name string, version int, err error) error {
	if err != nil {
		return err
	}
	def, err := c.s.Definition(c.ctx, what, name, version)
	if err == nil && c.caller.Outside {
		// Not who defined it (ADR-0151, item 4).
		def = store.OutsideDefinition(what, def)
	}
	return c.answer(member, def, err)
}

func runDefineClass(c *call) error {
	cls, err := c.s.DefineClass(c.ctx, c.given("definition"), c.opts...)
	if err != nil {
		return err
	}
	return c.stored("class", store.DefinitionClass, cls.Name, cls.Version, nil)
}

func runDefineClasses(c *call) error {
	definitions, e := c.definitions("definitions")
	if e != nil {
		return e
	}
	classes, err := c.s.DefineClasses(c.ctx, definitions, c.opts...)
	if err != nil {
		return err
	}
	out := make([]*store.StoredDefinition, len(classes))
	for i, cls := range classes {
		if out[i], err = c.s.Definition(c.ctx, store.DefinitionClass, cls.Name, cls.Version); err != nil {
			return err
		}
	}
	return c.answer("classes", out, nil)
}

func runDefineSchema(c *call) error {
	sch, err := c.s.DefineSchema(c.ctx, c.given("definition"), c.opts...)
	if err != nil {
		return err
	}
	return c.stored("schema", store.DefinitionSchema, sch.Name, sch.Version, nil)
}

func runDefineApp(c *call) error {
	a, err := c.s.DefineApp(c.ctx, c.given("definition"), c.opts...)
	if err != nil {
		return err
	}
	return c.stored("app", store.DefinitionApp, a.Name, a.Version, nil)
}

func runDefineTable(c *call) error {
	t, err := c.s.DefineTable(c.ctx, c.given("definition"), c.opts...)
	if err != nil {
		return err
	}
	return c.stored("table", store.DefinitionTable, t.Name, t.Version, nil)
}

func runDefineAction(c *call) error {
	a, err := c.s.DefineAction(c.ctx, c.given("definition"), c.opts...)
	if err != nil {
		return err
	}
	return c.stored("action", store.DefinitionAction, a.Name, a.Version, nil)
}

// diagnostics answers the findings of a validation, [] when there are
// none: a validation that found something ran, and is no refusal.
func (c *call) diagnostics(found model.Diagnostics) error {
	if found == nil {
		found = model.Diagnostics{}
	}
	return c.answer("diagnostics", found, nil)
}

func runValidateClass(c *call) error { return c.diagnostics(c.s.Validate(c.given("definition"))) }

func runValidateClasses(c *call) error {
	definitions, e := c.definitions("definitions")
	if e != nil {
		return e
	}
	return c.diagnostics(c.s.ValidateClasses(definitions))
}

func runValidateAction(c *call) error {
	return c.diagnostics(c.s.ValidateAction(c.given("definition")))
}

func runGetClass(c *call) error {
	version, e := c.integer("version")
	if e != nil {
		return e
	}
	return c.designed("class", store.DefinitionClass, c.text("name"), int(version))
}

// designed answers a definition with how many design records are about
// it, to a caller who may read them (ADR-0114, item 10).
func (c *call) designed(member, what, name string, version int) error {
	def, err := c.s.Definition(c.ctx, what, name, version)
	if err != nil {
		return c.answer(member, def, err)
	}
	if c.caller.Outside {
		// An outside caller reads a class, a table and an app without
		// their lines (ADR-0127, item 4), no design record, and not who
		// defined them (ADR-0151, item 4).
		return c.answer(member, store.OutsideDefinition(what, def), nil)
	}
	if def.Design, err = c.s.DesignCounts(c.ctx, what, def.Name, store.As(c.caller)); err != nil {
		return err
	}
	return c.answer(member, def, nil)
}

func runGetSchema(c *call) error {
	return c.stored("schema", store.DefinitionSchema, c.text("name"), 0, nil)
}

func runGetApp(c *call) error {
	return c.designed("app", store.DefinitionApp, c.text("name"), 0)
}

func runGetTable(c *call) error {
	return c.designed("table", store.DefinitionTable, c.text("name"), 0)
}

func runGetAction(c *call) error {
	if e := c.notOutside("an action"); e != nil {
		return e
	}
	version, e := c.integer("version")
	if e != nil {
		return e
	}
	return c.stored("action", store.DefinitionAction, c.text("name"), int(version), nil)
}

// runListClasses answers the classes, or those of one app (ADR-0077).
func runListClasses(c *call) error {
	if c.given("free") != nil {
		// The free classes, or the designers' (ADR-0142, item 10).
		classes, err := c.s.ClassesThat(c.text("app"), c.flag("free"))
		if err != nil {
			return err
		}
		return c.answer("classes", list(classes), nil)
	}
	if c.given("app") == nil {
		return c.answer("classes", list(c.s.Classes()), nil)
	}
	classes, err := c.s.ClassesOf(c.text("app"))
	if err != nil {
		return err
	}
	return c.answer("classes", list(classes), nil)
}

// runListTables answers the tables, or those of one app (ADR-0079).
func runListTables(c *call) error {
	if c.given("app") == nil {
		return c.answer("tables", list(c.s.Tables()), nil)
	}
	tables, err := c.s.TablesOf(c.text("app"))
	if err != nil {
		return err
	}
	return c.answer("tables", list(tables), nil)
}

func runListApps(c *call) error    { return c.answer("apps", list(c.s.Apps()), nil) }
func runListSchemas(c *call) error { return c.answer("schemas", list(c.s.SchemaNames()), nil) }

func runListActions(c *call) error {
	if e := c.notOutside("the actions"); e != nil {
		return e
	}
	return c.answer("actions", list(c.s.Actions()), nil)
}

// notOutside refuses a caller that talks to outsiders what it may not
// read: the actions and the inlets, which say where the company's
// systems are and what is sent to them (ADR-0127, item 4).
func (c *call) notOutside(what string) error {
	if !c.caller.Outside {
		return nil
	}
	return &store.Error{Code: store.CodeForbidden, Message: "a caller that talks to outsiders does not read " + what}
}

// runListFunctions answers the engine's list of functions (ADR-0074).
func runListFunctions(c *call) error {
	told := c.s.Functions()
	functions, err := Marshal(told.Functions)
	if err != nil {
		return err
	}
	kinds, err := Marshal(told.Kinds)
	if err != nil {
		return err
	}
	c.open("functions")
	c.out = append(c.out, functions...)
	c.next("kinds")
	c.out = append(c.out, kinds...)
	c.close()
	return nil
}

func runDefinitions(c *call) error {
	if what := c.text("what"); what == store.DefinitionAction || what == store.DefinitionInlet {
		if e := c.notOutside("the versions of " + what + "s"); e != nil {
			return e
		}
	}
	versions, err := c.s.Definitions(c.ctx, c.text("what"), c.text("name"), c.opts...)
	if err == nil && c.caller.Outside {
		// When each version was made stays; who made it is the company's
		// (ADR-0127, item 4).
		for i := range versions {
			versions[i].Defined = store.Defined{At: versions[i].At}
			versions[i].Removed, versions[i].Imported = nil, nil
		}
	}
	return c.answer("versions", list(versions), err)
}

func runPreviewDraft(c *call) error {
	values, e := c.values("values")
	if e != nil {
		return e
	}
	pv, err := c.s.PreviewDraft(c.ctx, c.given("definition"), c.text("id"), values, c.text("transition"), c.opts...)
	return c.answer("preview", pv, err)
}

func runMigrate(c *call) error {
	n, err := c.s.Migrate(c.ctx, c.text("class"), c.opts...)
	return c.answer("migrated", n, err)
}

// Tables, actions and the queue.

func runTableRows(c *call) error {
	rows, err := c.s.TableRows(c.ctx, c.text("table"), c.opts...)
	return c.answer("rows", list(rows), err)
}

// runRowHistory reads the history of a row of a table (ADR-0099, step
// 3).
func runRowHistory(c *call) error {
	key, e := c.values("key")
	if e != nil {
		return e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	offset, e := c.integer("offset")
	if e != nil {
		return e
	}
	h, err := c.s.RowHistory(c.ctx, c.text("table"), key, store.RowHistoryAsk{Limit: int(limit), Offset: int(offset)}, c.opts...)
	return c.answer("history", h, err)
}

func runImportRows(c *call) error {
	rows, e := c.objects("rows")
	if e != nil {
		return e
	}
	if c.flag("replace") {
		c.opts = append(c.opts, store.Replace())
	}
	n, err := c.s.ImportRows(c.ctx, c.text("table"), rows, c.opts...)
	return c.answer("imported", n, err)
}

// runDeleteRows removes rows of a table by their keys (ADR-0082).
func runDeleteRows(c *call) error {
	keys, e := c.objects("keys")
	if e != nil {
		return e
	}
	n, err := c.s.DeleteRows(c.ctx, c.text("table"), keys, c.opts...)
	return c.answer("deleted", n, err)
}

func runPreviewAction(c *call) error {
	args, e := c.values("args")
	if e != nil {
		return e
	}
	pv, err := c.s.PreviewAction(c.ctx, c.text("action"), args, c.opts...)
	return c.answer("preview", pv, err)
}

func runTryAction(c *call) error {
	args, e := c.values("args")
	if e != nil {
		return e
	}
	outcome, err := c.s.TryAction(c.ctx, c.text("action"), args, c.opts...)
	return c.answer("outcome", outcome, err)
}

func runValidateInlet(c *call) error {
	return c.diagnostics(c.s.ValidateInlet(c.given("definition")))
}

// message reads the message of a trial: its headers and the parameters
// of its address, each an object of texts, and its body, given as JSON
// or as one text.
func (c *call) message() (*store.Message, *store.Error) {
	raw := c.given("message")
	if len(raw) == 0 {
		return &store.Message{}, nil
	}
	var given struct {
		Headers map[string]string `json:"headers"`
		Params  map[string]string `json:"params"`
		Body    json.RawMessage   `json:"body"`
		Form    bool              `json:"form"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&given); err != nil {
		return nil, badJSON("/message", "the message is not one a trial reads: "+strings.TrimPrefix(err.Error(), "json: "),
			`a message has headers and params, each an object of texts, body, and form: {"headers": {"X-Shop": "Warsaw"}, "body": {"id": "ntc_8841"}}`)
	}
	m := &store.Message{Headers: given.Headers, Params: given.Params, Form: given.Form}
	// A body that is one text is the body itself, so that a form, or a
	// body that is no JSON, can be tried; anything else is the JSON.
	var text string
	if json.Unmarshal(given.Body, &text) == nil {
		m.Body = []byte(text)
	} else {
		m.Body = given.Body
	}
	return m, nil
}

func runTryInlet(c *call) error {
	m, e := c.message()
	if e != nil {
		return e
	}
	trial, err := c.s.TryInlet(c.ctx, c.text("inlet"), c.given("definition"), m, c.opts...)
	return c.answer("trial", trial, err)
}

func runDefineInlet(c *call) error {
	in, err := c.s.DefineInlet(c.ctx, c.given("definition"), c.opts...)
	if err != nil {
		return err
	}
	return c.stored("inlet", store.DefinitionInlet, in.Name, in.Version, nil)
}

func runTestInlet(c *call) error {
	m, e := c.message()
	if e != nil {
		return e
	}
	got, err := c.s.TestInlet(c.ctx, c.text("inlet"), m, c.text("to"), c.opts...)
	return c.answer("test", got, err)
}

func runInletMessages(c *call) error {
	since, e := c.moment("since")
	if e != nil {
		return e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	got, err := c.s.InletMessages(c.ctx, c.text("inlet"), since, c.text("status"), int(limit), c.opts...)
	if err != nil {
		return err
	}
	text, err := Marshal(got)
	if err != nil {
		return err
	}
	c.out = append(c.out, text...)
	return nil
}

func runSetSecret(c *call) error {
	return c.empty(c.s.SetSecret(c.ctx, c.text("connection"), c.text("secret"), c.text("value"), c.opts...))
}

func runRemoveSecret(c *call) error {
	return c.empty(c.s.RemoveSecret(c.ctx, c.text("connection"), c.text("secret"), c.opts...))
}

func runListConnections(c *call) error {
	got, err := c.s.Connections(c.ctx, c.opts...)
	return c.answer("connections", list(got), err)
}

func runSetConnection(c *call) error {
	change := store.ConnectionChange{Secrets: c.text("secrets")}
	limits, e := c.values("limits")
	if e != nil {
		return e
	}
	for secrets, value := range limits {
		if change.Limits == nil {
			change.Limits = make(map[string]*float64, len(limits))
		}
		switch amount := value.(type) {
		case nil:
			change.Limits[secrets] = nil
		case float64:
			change.Limits[secrets] = &amount
		default:
			return &store.Error{Code: store.CodeBadValue, Path: pointer("limits") + pointer(secrets), Message: "a limit is a number, or null to take it away"}
		}
	}
	got, err := c.s.SetConnection(c.ctx, c.text("connection"), change, c.opts...)
	return c.answer("connection", got, err)
}

func runUsage(c *call) error {
	by, e := c.texts("by")
	if e != nil {
		return e
	}
	got, err := c.s.Usage(c.ctx, store.UsageAsk{Since: c.text("since"), Until: c.text("until"), By: by}, c.opts...)
	return c.answer("usage", list(got), err)
}

func runRemoveInlet(c *call) error {
	return c.empty(c.s.RemoveInlet(c.ctx, c.text("name"), c.opts...))
}

func runGetInlet(c *call) error {
	if e := c.notOutside("an inlet"); e != nil {
		return e
	}
	version, e := c.integer("version")
	if e != nil {
		return e
	}
	return c.stored("inlet", store.DefinitionInlet, c.text("name"), int(version), nil)
}

func runListInlets(c *call) error {
	if e := c.notOutside("the inlets"); e != nil {
		return e
	}
	return c.answer("inlets", list(c.s.Inlets()), nil)
}

// wordsOf reads the class, the table or the schema and the language a
// command about words names.
func (c *call) wordsOf() store.WordsOf {
	return store.WordsOf{Class: c.text("class"), Table: c.text("table"), Schema: c.text("schema"), Language: c.text("language")}
}

func runDefineWords(c *call) error {
	w, err := c.s.DefineWords(c.ctx, c.given("definition"), c.opts...)
	if err != nil {
		return err
	}
	return c.stored("words", store.DefinitionWords, w.Name, w.Version, nil)
}

func runGetWords(c *call) error {
	version, e := c.integer("version")
	if e != nil {
		return e
	}
	of := c.wordsOf()
	kind, target := model.WordsOfClass, of.Class
	switch {
	case of.Table != "":
		kind, target = model.WordsOfTable, of.Table
	case of.Schema != "":
		kind, target = model.WordsOfSchema, of.Schema
	}
	if target == "" {
		return badJSON("/class", "get_words names the class, the table or the schema the words translate", `write {"class": "Invoice", "language": "pl"}`)
	}
	return c.stored("words", store.DefinitionWords, model.WordsName(kind, target, of.Language), int(version), nil)
}

// runGetBundle answers the bundle of a class (ADR-0070), or that the
// page holds it already.
func runGetBundle(c *call) error {
	version, e := c.integer("version")
	if e != nil {
		return e
	}
	b, err := c.s.Bundle(c.ctx, store.BundleOf{Class: c.text("class"), Language: c.text("language"), Version: int(version)})
	if err != nil {
		return err
	}
	if tag := c.text("tag"); tag != "" && tag == b.Tag {
		c.open("unchanged")
		c.out = append(c.out, "true"...)
		c.next("tag")
		c.out = strconv.AppendQuote(c.out, b.Tag)
		c.close()
		return nil
	}
	c.out = append(c.out, b.JSON...)
	return nil
}

func runListWords(c *call) error {
	words := c.s.ListWords(c.wordsOf())
	if c.caller.Outside {
		// Which words there are, and not who defined them nor what a
		// designer is told of them (ADR-0151, item 4).
		for i := range words {
			words[i].Defined, words[i].Notes = nil, nil
		}
	}
	return c.answer("words", list(words), nil)
}

func runRemoveWords(c *call) error { return c.empty(c.s.RemoveWords(c.ctx, c.wordsOf(), c.opts...)) }

// runRemoveTable takes a table away (ADR-0082).
func runRemoveTable(c *call) error { return c.empty(c.s.RemoveTable(c.ctx, c.text("name"), c.opts...)) }

// runRemoveClass and runRemoveApp take away a class or an app with what
// is its own (ADR-0133), and runPreviewRemove says what would go.
func runRemoveClass(c *call) error {
	gone, err := c.s.RemoveClass(c.ctx, c.text("name"), c.opts...)
	return c.answer("removal", gone, err)
}

func runRemoveApp(c *call) error {
	gone, err := c.s.RemoveApp(c.ctx, c.text("name"), c.opts...)
	return c.answer("removal", gone, err)
}

func runPreviewRemove(c *call) error {
	would, err := c.s.PreviewRemove(c.ctx, store.RemovalOf{Class: c.text("class"), App: c.text("app"), Table: c.text("table"), Sandbox: c.text("sandbox")}, c.opts...)
	return c.answer("removal", would, err)
}

// runMakeSandbox and the three after it are the sandboxes a server makes
// of its own database (ADR-0137).
func runMakeSandbox(c *call) error {
	made, err := c.s.MakeSandbox(c.ctx, c.text("name"), c.opts...)
	return c.answer("sandbox", made, err)
}

func runListSandboxes(c *call) error { return c.whole(c.s.Sandboxes(c.ctx, c.opts...)) }

func runOpenSandbox(c *call) error { return c.whole(c.s.OpenSandbox(c.ctx, c.text("name"), c.opts...)) }

func runRemoveSandbox(c *call) error {
	gone, err := c.s.RemoveSandbox(c.ctx, c.text("name"), c.opts...)
	return c.answer("removal", gone, err)
}

func runOutbox(c *call) error {
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	rows, err := c.s.Outbox(c.ctx, store.OutboxFilter{Status: c.text("status"), Class: c.text("class"), DocID: c.text("id"), Limit: int(limit)}, c.opts...)
	return c.answer("actions", list(rows), err)
}

// runReads lists the log of reads (ADR-0067, item 5).
func runReads(c *call) error {
	var f store.ReadsFilter
	var e *store.Error
	if f.Since, e = c.moment("since"); e != nil {
		return e
	}
	if f.Until, e = c.moment("until"); e != nil {
		return e
	}
	after, e := c.integer("after")
	if e != nil {
		return e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	f.By, f.Class, f.ID, f.Table, f.Command = c.text("by"), c.text("class"), c.text("id"), c.text("table"), c.text("command")
	f.After, f.Limit = after, int(limit)
	reads, err := c.s.Reads(c.ctx, f, c.opts...)
	return c.answer("reads", list(reads), err)
}

func runRefusals(c *call) error {
	var f store.RefusalsFilter
	var e *store.Error
	if f.Since, e = c.moment("since"); e != nil {
		return e
	}
	if f.Until, e = c.moment("until"); e != nil {
		return e
	}
	after, e := c.integer("after")
	if e != nil {
		return e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	if f.Codes, e = c.texts("codes"); e != nil {
		return e
	}
	f.By, f.Class, f.ID, f.Table, f.Command = c.text("by"), c.text("class"), c.text("id"), c.text("table"), c.text("command")
	f.After, f.Limit = after, int(limit)
	refusals, err := c.s.Refusals(c.ctx, f, c.opts...)
	return c.answer("refusals", list(refusals), err)
}

func runLog(c *call) error {
	var f store.LogFilter
	var e *store.Error
	if f.Since, e = c.moment("since"); e != nil {
		return e
	}
	if f.Until, e = c.moment("until"); e != nil {
		return e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	if f.Logs, e = c.texts("logs"); e != nil {
		return e
	}
	f.By, f.Class, f.ID, f.Table, f.After, f.Limit = c.text("by"), c.text("class"), c.text("id"), c.text("table"), c.text("after"), int(limit)
	page, err := c.s.Log(c.ctx, f, c.opts...)
	return c.whole(page, err)
}

func runRetryAction(c *call) error {
	return c.empty(c.s.RetryAction(c.ctx, c.text("action_key"), c.opts...))
}

func runDrain(c *call) error {
	n, err := c.s.Drain(c.ctx, c.opts...)
	return c.answer("attempted", n, err)
}

// runCheckLog checks the seal of the log (ADR-0103).
func runCheckLog(c *call) error {
	check, err := c.s.CheckLog(c.ctx, c.opts...)
	if err != nil {
		return err
	}
	faults, _ := Marshal(check.Faults)
	c.open("events")
	c.out = strconv.AppendInt(c.out, int64(check.Events), 10)
	c.next("sealed")
	c.out = strconv.AppendInt(c.out, int64(check.Sealed), 10)
	c.next("sealed_from")
	c.out = strconv.AppendInt(c.out, check.SealedFrom, 10)
	c.next("refusals")
	c.out = strconv.AppendInt(c.out, int64(check.Refusals), 10)
	c.next("refusals_let_go")
	c.out = strconv.AppendInt(c.out, check.RefusalsLetGo, 10)
	c.next("faults")
	c.out = append(c.out, faults...)
	c.close()
	return nil
}

func runCheckBlobs(c *call) error {
	check, err := c.s.CheckBlobs(c.ctx, c.opts...)
	if err != nil {
		return err
	}
	mismatched, _ := Marshal(list(check.Mismatched))
	missing, _ := Marshal(check.Missing)
	c.open("checked")
	c.out = strconv.AppendInt(c.out, int64(check.Checked), 10)
	c.next("mismatched")
	c.out = append(c.out, mismatched...)
	c.next("missing")
	c.out = append(c.out, missing...)
	c.close()
	return nil
}

// Users, groups and keys.

func runCreateUser(c *call) error {
	groups, e := c.texts("groups")
	if e != nil {
		return e
	}
	system, e := c.texts("system_groups")
	if e != nil {
		return e
	}
	u, err := c.s.CreateUser(c.ctx, store.User{ID: c.text("id"), Kind: c.text("kind"), Name: c.text("name"), Email: c.text("email"), Groups: groups, System: system,
		Mobile: c.text("mobile"), Slack: c.text("slack"), Teams: c.text("teams"), GoogleChat: c.text("google_chat"), Outside: c.flag("outside")}, c.opts...)
	return c.answer("user", u, err)
}

func runSetUser(c *call) error {
	var edit store.UserEdit
	if c.given("name") != nil {
		name := c.text("name")
		edit.Name = &name
	}
	if c.given("email") != nil {
		email := c.text("email")
		edit.Email = &email
	}
	if c.given("groups") != nil {
		groups, e := c.texts("groups")
		if e != nil {
			return e
		}
		groups = list(groups)
		edit.Groups = &groups
	}
	if c.given("system_groups") != nil {
		system, e := c.texts("system_groups")
		if e != nil {
			return e
		}
		system = list(system)
		edit.System = &system
	}
	if c.given("disabled") != nil {
		disabled := c.flag("disabled")
		edit.Disabled = &disabled
	}
	if c.given("outside") != nil {
		outside := c.flag("outside")
		edit.Outside = &outside
	}
	for name, into := range map[string]**string{"mobile": &edit.Mobile, "slack": &edit.Slack, "teams": &edit.Teams, "google_chat": &edit.GoogleChat} {
		if c.given(name) != nil {
			text := c.text(name)
			*into = &text
		}
	}
	u, err := c.s.SetUser(c.ctx, c.text("id"), edit, c.opts...)
	return c.answer("user", u, err)
}

func runGetUser(c *call) error {
	u, err := c.s.GetUser(c.ctx, c.text("id"), c.opts...)
	return c.answer("user", u, err)
}

func runListUsers(c *call) error {
	users, err := c.s.Users(c.ctx, store.UserFilter{Group: c.text("group"), Kind: c.text("kind")}, c.opts...)
	return c.answer("users", list(users), err)
}

func runUserChanges(c *call) error {
	changes, err := c.s.UserChanges(c.ctx, c.text("id"), c.opts...)
	return c.answer("changes", list(changes), err)
}

func runCreateKey(c *call) error {
	key, err := c.s.CreateKey(c.ctx, c.text("user"), c.text("label"), c.text("expires"), c.opts...)
	return c.answer("key", key, err)
}

func runListKeys(c *call) error {
	keys, err := c.s.Keys(c.ctx, c.text("user"), c.opts...)
	return c.answer("keys", list(keys), err)
}

// Groups (ADR-0086).

func runCreateGroup(c *call) error {
	g, err := c.s.CreateGroup(c.ctx, store.Group{Name: c.text("name"), Label: c.text("label"), Description: c.text("description")}, c.opts...)
	return c.answer("group", g, err)
}

func runSetGroup(c *call) error {
	var edit store.GroupEdit
	if c.given("label") != nil {
		label := c.text("label")
		edit.Label = &label
	}
	if c.given("description") != nil {
		description := c.text("description")
		edit.Description = &description
	}
	g, err := c.s.SetGroup(c.ctx, c.text("name"), edit, c.opts...)
	return c.answer("group", g, err)
}

func runGetGroup(c *call) error {
	g, err := c.s.GetGroup(c.ctx, c.text("name"), c.opts...)
	return c.answer("group", g, err)
}

func runListGroups(c *call) error {
	groups, err := c.s.Groups(c.ctx, c.opts...)
	return c.answer("groups", list(groups), err)
}

func runRemoveGroup(c *call) error {
	return c.empty(c.s.RemoveGroup(c.ctx, c.text("name"), c.opts...))
}

func runGroupChanges(c *call) error {
	changes, err := c.s.GroupChanges(c.ctx, c.text("name"), c.opts...)
	return c.answer("changes", list(changes), err)
}

func runRevokeKey(c *call) error {
	return c.empty(c.s.RevokeKey(c.ctx, c.text("key"), c.opts...))
}

func runCreateInvitation(c *call) error {
	inv, err := c.s.CreateInvitation(c.ctx, c.text("user"), c.opts...)
	return c.answer("invitation", inv, err)
}

func runListInvitations(c *call) error {
	invitations, err := c.s.Invitations(c.ctx, c.text("user"), c.opts...)
	return c.answer("invitations", list(invitations), err)
}

func runWithdrawInvitation(c *call) error {
	return c.empty(c.s.WithdrawInvitation(c.ctx, c.text("user"), c.opts...))
}

func runListPasskeys(c *call) error {
	passkeys, err := c.s.Passkeys(c.ctx, c.text("user"), c.opts...)
	return c.answer("passkeys", list(passkeys), err)
}

func runRemovePasskey(c *call) error {
	return c.empty(c.s.RemovePasskey(c.ctx, c.text("passkey"), c.opts...))
}

// A subscription is taken as the browser writes it, with its keys under
// keys; what else it holds, such as when it ends, is not kept.
func runAddPhone(c *call) error {
	var sub struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := json.Unmarshal(c.given("subscription"), &sub); err != nil {
		e := &store.Error{Code: store.CodeBadValue, Path: "/subscription", Message: "the subscription does not read: " + err.Error(),
			Hint: `send what the phone's browser gave: {"endpoint": "https://…", "keys": {"p256dh": "…", "auth": "…"}}`}
		return e
	}
	phone, err := c.s.AddPhone(c.ctx, store.PhoneSubscription{Endpoint: sub.Endpoint, P256dh: sub.Keys.P256dh, Auth: sub.Keys.Auth}, c.text("label"), c.opts...)
	return c.answer("phone", phone, err)
}

func runPushKey(c *call) error {
	key, err := c.s.PushKey(c.ctx, c.opts...)
	return c.answer("key", key, err)
}

func runListPhones(c *call) error {
	phones, err := c.s.Phones(c.ctx, c.text("user"), c.opts...)
	return c.answer("phones", list(phones), err)
}

func runRemovePhone(c *call) error {
	return c.empty(c.s.RemovePhone(c.ctx, c.text("phone"), c.opts...))
}

func runSetChannels(c *call) error {
	quiet, e := c.texts("quiet")
	if e != nil {
		return e
	}
	u, err := c.s.SetChannels(c.ctx, quiet, c.opts...)
	return c.answer("user", u, err)
}

func runListSessions(c *call) error {
	sessions, err := c.s.Sessions(c.ctx, c.text("user"), c.opts...)
	return c.answer("sessions", list(sessions), err)
}

func runEndSession(c *call) error {
	return c.empty(c.s.EndSession(c.ctx, c.text("session"), c.opts...))
}

func runAddClient(c *call) error {
	uris, e := c.texts("redirect_uris")
	if e != nil {
		return e
	}
	added, err := c.s.AddClient(c.ctx, store.Client{ID: c.text("id"), Name: c.text("name"), RedirectURIs: uris, Address: c.text("address")}, c.opts...)
	return c.answer("client", added, err)
}

func runListClients(c *call) error {
	clients, err := c.s.Clients(c.ctx, c.opts...)
	return c.answer("clients", list(clients), err)
}

func runRemoveClient(c *call) error {
	return c.empty(c.s.RemoveClient(c.ctx, c.text("client"), c.opts...))
}

func runListGrants(c *call) error {
	grants, err := c.s.Grants(c.ctx, c.text("user"), c.opts...)
	return c.answer("grants", list(grants), err)
}

func runEndGrant(c *call) error {
	return c.empty(c.s.EndGrant(c.ctx, c.text("grant"), c.opts...))
}

// runSignIns lists the log of sign-ins (ADR-0071, item 11).
func runSignIns(c *call) error {
	f := store.SignInFilter{User: c.text("user")}
	since, e := c.moment("since")
	if e != nil {
		return e
	}
	if !since.IsZero() {
		f.Since = since.Unix()
	}
	if f.After, e = c.integer("after"); e != nil {
		return e
	}
	limit, e := c.integer("limit")
	if e != nil {
		return e
	}
	f.Limit = int(limit)
	entries, err := c.s.SignIns(c.ctx, f, c.opts...)
	return c.answer("sign_ins", list(entries), err)
}

func runWhoami(c *call) error {
	u, acts, err := c.s.Whoami(c.ctx, c.opts...)
	if err != nil {
		return err
	}
	text, err := Marshal(u)
	if err != nil {
		return err
	}
	c.open("user")
	c.out = append(c.out, text...)
	if acts != "" {
		c.next("for")
		c.out = strconv.AppendQuote(c.out, acts)
		with, err := c.s.ActsWith(c.ctx, c.opts...)
		if err != nil {
			return err
		}
		if with != nil {
			text, err := Marshal(with)
			if err != nil {
				return err
			}
			c.next("acts_with")
			c.out = append(c.out, text...)
		}
	}
	if of := c.s.SandboxOf(); of != "" {
		// The database says where the caller is (ADR-0110): a sandbox,
		// where a mistake reaches no one.
		text, err := Marshal(struct {
			Of string `json:"of"`
		}{of})
		if err != nil {
			return err
		}
		c.next("sandbox")
		c.out = append(c.out, text...)
	}
	if c.caller.Outside {
		// The caller answers people outside the company (ADR-0127, item
		// 5), and is told so, so that it speaks plainly too.
		c.next("outside")
		c.out = strconv.AppendQuote(c.out, OutsideMeaning)
	}
	c.close()
	return nil
}

// OutsideMeaning is what whoami tells a caller that talks to people
// outside the company (ADR-0127, item 5).
const OutsideMeaning = "answers people outside the company: refusals in the class's words, classes without their lines, only the commands for working with documents, and nobody of the company named"

// thePackage reads the package a command names by its facts (ADR-0108,
// item 8).
func (c *call) thePackage() ([]byte, error) {
	var facts struct {
		Hash string `json:"hash"`
	}
	if err := json.Unmarshal(c.given("package"), &facts); err != nil || facts.Hash == "" {
		return nil, badJSON("/package", "package is the facts of the package, as POST /v1/blobs answered them, with its hash", `{"package": {"hash": "…"}}`)
	}
	return c.s.PackageFile(c.ctx, facts.Hash)
}

// importFrom reads from where a command imports: the bytes of a package,
// or the sandbox or the server it names.
func (c *call) importFrom() ([]byte, *store.ImportFrom, error) {
	var given []string
	for _, name := range [...]string{"package", "from_sandbox", "from_server"} {
		if value := c.given(name); value != nil && string(value) != "false" {
			given = append(given, name)
		}
	}
	const hint = "package is a file of an app, from_sandbox names a sandbox of this server, and from_server is true in a sandbox"
	no := func(path, message, hint string) error {
		return &store.Error{Code: store.CodeBadValue, Path: path, Message: message, Hint: hint}
	}
	switch {
	case len(given) == 0:
		return nil, nil, no("", c.cmd.Name+" needs one of package, from_sandbox and from_server", hint)
	case len(given) > 1:
		return nil, nil, no(pointer(given[1]), c.cmd.Name+" takes "+given[0]+" or "+given[1]+", not both", hint)
	case given[0] == "package":
		if c.given("take") != nil {
			return nil, nil, no("/take", "take is of an import from a sandbox or a server; a package is imported whole", "leave take out")
		}
		raw, err := c.thePackage()
		if c.flag("data") {
			c.opts = append(c.opts, store.WithData())
		}
		return raw, nil, err
	case c.flag("data"):
		return nil, nil, no("/data", "data is of a package; an import from a sandbox or a server brings the pages and the rows that the definitions let through, and no other document", "leave data out")
	}
	from := &store.ImportFrom{Sandbox: c.text("from_sandbox"), Server: c.flag("from_server")}
	take, e := c.texts("take")
	if e != nil {
		return nil, nil, e
	}
	from.Take = take
	return nil, from, nil
}

func runPreviewImport(c *call) error {
	raw, from, err := c.importFrom()
	if err != nil {
		return err
	}
	var plan *store.ImportPreview
	if from != nil {
		plan, err = c.s.PreviewImportFrom(c.ctx, *from, c.opts...)
	} else {
		plan, err = c.s.PreviewImport(c.ctx, raw, c.opts...)
	}
	return c.answer("import", plan, err)
}

func runImportApp(c *call) error {
	raw, from, err := c.importFrom()
	if err != nil {
		return err
	}
	var done *store.ImportPreview
	if from != nil {
		done, err = c.s.ImportFrom(c.ctx, *from, c.opts...)
	} else {
		done, err = c.s.ImportApp(c.ctx, raw, c.opts...)
	}
	if err != nil {
		return err
	}
	return c.answer("import", done, nil)
}
