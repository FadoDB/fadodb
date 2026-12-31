package store

import (
	"context"
	"encoding/json"
	"io"
	"regexp"
	"strconv"
)

// The sandboxes a server makes of its own database (ADR-0137). A sandbox
// is a second database (ADR-0110): here it is made while the first is
// served, from what the first holds at one moment (sandboxfill.go), and
// the host program serves it beside itself. The store says who may make,
// open and remove one, counts them, and keeps who did it and when; the
// host program gives each a place, an address and a program of its own,
// through Options.Sandboxes.

// DefaultSandbox is the name of the sandbox a server has from its first
// day (ADR-0137, item 2). It is emptied, never removed.
const DefaultSandbox = "sandbox"

// SandboxKeeper is the host program's part of the sandboxes: where their
// databases stand, at which address each is served, and the program that
// serves it.
type SandboxKeeper interface {
	// Most is how many sandboxes the operator lets the server have, the
	// default one among them.
	Most() int
	// Of is the name of the database the sandboxes are of, as each says
	// it to whoever works in it.
	Of() string
	// Address is where people open the sandbox of that name.
	Address(name string) string
	// Make gives a sandbox its place, has fill make its database at the
	// path, and serves it from then on. Nothing is left of one whose
	// fill failed.
	Make(ctx context.Context, name string, fill func(path string) error) error
	// Look says what the place of a sandbox tells without waking it.
	Look(name string) SandboxLook
	// Enter answers an address that opens the sandbox for a person of the
	// server, once and for a short time.
	Enter(ctx context.Context, name, person string) (*SandboxEntry, error)
	// Documents counts the documents of the sandbox by class.
	Documents(ctx context.Context, name string) ([]RemovedClass, error)
	// Send has the sandbox carry a command out for a caller of the server
	// and answers what it answered, with its refusal as a *Error. An
	// error with no answer says that the command did not reach it, or
	// that its answer did not come back.
	Send(ctx context.Context, name string, by SandboxCaller, command string, object []byte) ([]byte, error)
	// Held is what the sandbox holds now, for an import from it, File opens
	// a file it holds by its hash, and Took tells it what its server took
	// (ADR-0137, step 3).
	Held(ctx context.Context, name string) (*SandboxHeld, error)
	File(ctx context.Context, name, hash string) (io.ReadCloser, error)
	Took(ctx context.Context, name string, origins []SandboxOrigin) error
	// Remove stops the sandbox and takes its files away.
	Remove(ctx context.Context, name string) error
	// People gives the keeper the people of the server who are in its
	// sandboxes, as they are at the moment it asks, and a number that is
	// another once they may have changed. Open calls it.
	People(changed func() int64, people func() []SandboxMember)
	// Serves gives the keeper the server its sandboxes are of, for what
	// one of them asks of it (Options.Server there). Open calls it.
	Serves(server ItsServer)
}

// SandboxLook is what the place of a sandbox tells of it.
type SandboxLook struct {
	// Asleep says nothing runs it at the moment; the next call wakes it.
	Asleep bool
	// Size is how many bytes its files take, and Missing says they are
	// not there.
	Size    int64
	Missing bool
}

// SandboxEntry is an address that opens a sandbox for one person, once,
// until Ends, in seconds since the epoch.
type SandboxEntry struct {
	URL  string `json:"url"`
	Ends int64  `json:"ends"`
}

// SandboxMember is a person of the server who is in its sandboxes: a
// designer or an administrator (ADR-0137, item 11).
type SandboxMember struct {
	ID     string   `json:"id"`
	Name   string   `json:"name,omitempty"`
	Groups []string `json:"groups,omitempty"`
}

// SandboxCaller is who sends a command that a server hands on to its
// sandbox (ADR-0137, item 13): a person, or the agent a person connected,
// with the person in For.
type SandboxCaller struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	For  string `json:"for,omitempty"`
}

// SandboxInfo is a sandbox of the database as list_sandboxes answers it.
type SandboxInfo struct {
	Name string `json:"name"`
	// Default says it is the one the server has from its first day.
	Default bool   `json:"default,omitempty"`
	URL     string `json:"url"`
	MadeAt  int64  `json:"made_at"`
	// MadeBy and MadeFor are who made it, and for whom they acted; both
	// are empty for one the server made itself.
	MadeBy  string `json:"made_by,omitempty"`
	MadeFor string `json:"made_for,omitempty"`
	Size    int64  `json:"size"`
	Asleep  bool   `json:"asleep"`
	// Missing says its files are not where the server keeps them.
	Missing bool `json:"missing,omitempty"`
	// EmptyTables are the tables that hold rows on the server and came
	// without them, since nothing in their definition says that the rows
	// go along (item 9).
	EmptyTables []string `json:"empty_tables"`
}

// Sandboxes are the sandboxes of a server and how many it may have.
type Sandboxes struct {
	Most      int            `json:"most"`
	Sandboxes []*SandboxInfo `json:"sandboxes"`
}

// sandboxesDDL makes the tables of the sandboxes: on the server a row for
// each it made, which stays when the sandbox is removed; in a sandbox a
// row for each thing that came from the server, with the version it had
// there and the version it has here, and one for each person of the
// server who is in it. Both are made in every database.
var sandboxesDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_sandboxes (seq INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, made_at INTEGER NOT NULL, made_by TEXT NOT NULL, made_kind TEXT NOT NULL, made_for TEXT NOT NULL, empty_tables TEXT NOT NULL,
		removed_at INTEGER NOT NULL, removed_by TEXT NOT NULL, removed_kind TEXT NOT NULL, removed_for TEXT NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS fado_sandbox_things (what TEXT NOT NULL, name TEXT NOT NULL COLLATE NOCASE, there INTEGER NOT NULL, here INTEGER NOT NULL, mark TEXT NOT NULL, PRIMARY KEY (what, name))`,
	`CREATE TABLE IF NOT EXISTS fado_sandbox_members (user TEXT PRIMARY KEY)`,
}

// sandboxNames is how a sandbox may be called: its name is part of the
// name of a host.
var sandboxNames = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,28}[a-z0-9])?$`)

// SandboxNamed reports whether a sandbox may be called so.
func SandboxNamed(name string) bool { return sandboxNames.MatchString(name) }

func checkSandboxName(name string) *Error {
	if SandboxNamed(name) {
		return nil
	}
	e := hintf(CodeBadValue, "", "a sandbox is named by at most 30 small letters, digits and hyphens, a letter first and no hyphen last, since its name is part of its address: "+strconv.Quote(name),
		`name it for what is tried in it, as "second-approval"`)
	e.Path = "/name"
	return e
}

func unknownSandbox(name string) *Error {
	return &Error{Code: CodeUnknownSandbox, Message: "the server has no sandbox " + strconv.Quote(name), Hint: "list_sandboxes lists them", Path: "/name"}
}

// sandboxer is the check of a call about the sandboxes: the database
// keeps its users, and the caller is a designer or an administrator of
// it, who are both in its sandboxes (ADR-0137, items 11 and 12).
func (s *Store) sandboxer(ctx context.Context, opts []Option, what string) (options, *Error) {
	o, e := s.asked(ctx, opts, "")
	if e != nil {
		return o, e
	}
	if !s.people.on {
		return o, notKept()
	}
	if !o.principal.in(GroupDesigners) && !o.principal.in(GroupAdministrators) {
		e := hintf(CodeForbidden, "", who(o.principal)+" may not "+what,
			"this is for the members of the system groups "+GroupDesigners+" and "+GroupAdministrators+"; an administrator gives one with set_user")
		e.Path = "/system/" + GroupDesigners
		return o, e
	}
	return o, nil
}

// makesSandboxes refuses a call on a database whose program makes none.
func (s *Store) makesSandboxes() *Error {
	switch {
	case s.sandboxes != nil:
		return nil
	case s.sandboxOf != "":
		return hintf(CodeNotSupported, "", "this is a sandbox of "+s.sandboxOf+", and a sandbox makes no sandbox", "make another on the server itself")
	}
	return hintf(CodeNotSupported, "", "this server makes no sandboxes", `its operator says how many it may have, in the settings: "sandboxes": {"most": 3}`)
}

// Sandboxes lists the sandboxes of the server, the oldest first, and how
// many it may have: none on a server that makes none. It is for a
// designer or an administrator.
func (s *Store) Sandboxes(ctx context.Context, opts ...Option) (*Sandboxes, error) {
	if _, e := s.sandboxer(ctx, opts, "list the sandboxes"); e != nil {
		return nil, e
	}
	out := &Sandboxes{Sandboxes: []*SandboxInfo{}}
	if s.sandboxes == nil {
		return out, nil
	}
	out.Most = s.sandboxes.Most()
	held, err := s.sandboxesHeld(ctx)
	if err != nil {
		return nil, err
	}
	for _, i := range held {
		s.looked(i)
	}
	out.Sandboxes = append(out.Sandboxes, held...)
	return out, nil
}

// looked says of a sandbox what its place tells.
func (s *Store) looked(i *SandboxInfo) {
	look := s.sandboxes.Look(i.Name)
	i.URL, i.Size, i.Asleep, i.Missing = s.sandboxes.Address(i.Name), look.Size, look.Asleep, look.Missing
}

// sandboxesHeld reads the rows of the sandboxes that were not removed.
func (s *Store) sandboxesHeld(ctx context.Context) ([]*SandboxInfo, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name, made_at, made_by, made_for, empty_tables FROM fado_sandboxes WHERE removed_at = 0 ORDER BY seq")
	if err != nil {
		return nil, storageErr("read the sandboxes", err)
	}
	defer rows.Close()
	var out []*SandboxInfo
	for rows.Next() {
		i := &SandboxInfo{}
		var empty string
		if err := rows.Scan(&i.Name, &i.MadeAt, &i.MadeBy, &i.MadeFor, &empty); err != nil {
			return nil, storageErr("read the sandboxes", err)
		}
		if err := json.Unmarshal([]byte(empty), &i.EmptyTables); err != nil {
			return nil, storageErr("read the sandboxes", err)
		}
		i.Default = i.Name == DefaultSandbox
		out = append(out, i)
	}
	return out, storageErr("read the sandboxes", rows.Err())
}

// sandboxHeld finds one of them.
func (s *Store) sandboxHeld(ctx context.Context, name string) (*SandboxInfo, error) {
	held, err := s.sandboxesHeld(ctx)
	if err != nil {
		return nil, err
	}
	for _, i := range held {
		if i.Name == name {
			return i, nil
		}
	}
	return nil, unknownSandbox(name)
}

// MakeSandbox makes a sandbox of the database under the name, with
// everything that is defined at this moment (ADR-0137, items 7 to 10),
// and has it served. It is for a designer or an administrator, and
// refused with not_allowed at the limit the operator set. The commits of
// the database wait while it is read.
func (s *Store) MakeSandbox(ctx context.Context, name string, opts ...Option) (*SandboxInfo, error) {
	o, e := s.sandboxer(ctx, opts, "make a sandbox")
	if e == nil {
		e = refuseAt(o, "making of a sandbox")
	}
	if e == nil {
		e = s.makesSandboxes()
	}
	if e == nil {
		e = checkSandboxName(name)
	}
	if e != nil {
		return nil, e
	}
	// One at a time: two at the limit would both find room.
	s.sandboxing.Lock()
	defer s.sandboxing.Unlock()
	held, err := s.sandboxesHeld(ctx)
	if err != nil {
		return nil, err
	}
	for _, i := range held {
		if i.Name != name {
			continue
		}
		if !s.sandboxes.Look(name).Missing {
			return nil, &Error{Code: CodeDuplicate, Message: "the server has a sandbox " + strconv.Quote(name), Hint: "give the new one another name, or remove that one first with remove_sandbox", Path: "/name"}
		}
		// Its files are gone: the row says that it was made, and there is
		// nothing to keep. It is made again.
		if err := s.sandboxRemoved(ctx, name, o.principal); err != nil {
			return nil, err
		}
		held = butFor(held, name)
		break
	}
	if most := s.sandboxes.Most(); len(held) >= most {
		return nil, hintf(CodeNotAllowed, "", strconv.Itoa(len(held))+" of "+strconv.Itoa(most)+" sandboxes: remove one first",
			"an administrator removes one with remove_sandbox; the operator of the server says how many it may have")
	}
	made := &SandboxInfo{Name: name, Default: name == DefaultSandbox, MadeBy: o.principal.ID, MadeFor: o.principal.For}
	if err := s.sandboxes.Make(ctx, name, func(path string) error {
		all, err := s.everythingDefined(ctx)
		if err != nil {
			return err
		}
		made.EmptyTables = all.empty
		return s.fillSandbox(ctx, path, all, o.principal)
	}); err != nil {
		return nil, err
	}
	err = s.writeUsers(ctx, func(w execer, now int64) error {
		made.MadeAt = now
		_, err := w.ExecContext(ctx, "INSERT INTO fado_sandboxes (name, made_at, made_by, made_kind, made_for, empty_tables, removed_at, removed_by, removed_kind, removed_for) VALUES (?, ?, ?, ?, ?, ?, 0, '', '', '')",
			name, now, o.principal.ID, o.principal.Kind, o.principal.For, listJSON(made.EmptyTables))
		return storageErr("store the sandbox", err)
	}, func() {})
	if err != nil {
		// One the server does not know of is not left behind.
		_ = s.sandboxes.Remove(context.WithoutCancel(ctx), name)
		return nil, err
	}
	s.looked(made)
	return made, nil
}

func butFor(held []*SandboxInfo, name string) []*SandboxInfo {
	var out []*SandboxInfo
	for _, i := range held {
		if i.Name != name {
			out = append(out, i)
		}
	}
	return out
}

// OpenSandbox answers an address that opens a sandbox for the caller,
// once and within a minute, without signing in again (ADR-0137, item 11).
// It is for a person who is a designer or an administrator: whoever acts
// for one is refused, since the browser that opens the address is that
// person there.
func (s *Store) OpenSandbox(ctx context.Context, name string, opts ...Option) (*SandboxEntry, error) {
	o, e := s.sandboxer(ctx, opts, "open a sandbox")
	if e == nil {
		e = s.makesSandboxes()
	}
	if e == nil && (o.principal.ID == "" || o.principal.Kind != ActorPerson || o.principal.For != "") {
		e = hintf(CodeForbidden, "", who(o.principal)+" may not open a sandbox in a browser", "a person opens it, signed in on the server's own page: whoever opens the address is that person there")
	}
	if e != nil {
		return nil, e
	}
	if _, err := s.sandboxHeld(ctx, name); err != nil {
		return nil, err
	}
	return s.sandboxes.Enter(ctx, name, o.principal.ID)
}

// InSandbox has a sandbox carry a command out for the caller, and answers
// what it answered (ADR-0137, items 13 and 14). The caller is a person
// who is a designer or an administrator, or the agent such a person
// connected: whoever is in the sandbox. What they may do there is the
// sandbox's to say, and so is the log.
//
// as is the person the object says the command is played as, "" for the
// caller's own (item 23). They are one made in the sandbox, which looks
// after that; that they are none of this database is looked at here.
//
// An error with an answer is the sandbox's refusal; one without is this
// database's, which handed nothing on, or says that no answer came.
func (s *Store) InSandbox(ctx context.Context, name, as, command string, object []byte, opts ...Option) ([]byte, error) {
	o, e := s.sandboxer(ctx, opts, "work in a sandbox")
	if e == nil {
		e = s.makesSandboxes()
	}
	if e != nil {
		return nil, e
	}
	p := o.principal
	by := SandboxCaller{ID: p.ID, For: p.For}
	s.people.mu.RLock()
	if u := s.people.users[p.ID]; u != nil {
		by.Name = u.Name
	}
	ours := s.people.users[as] != nil
	s.people.mu.RUnlock()
	if p.ID == "" || p.For == "" && p.Kind != ActorPerson || p.For != "" && !s.connectedAgent(p.ID, p.For) {
		return nil, hintf(CodeForbidden, "", who(p)+" is not in the sandboxes of the server",
			"in them are the people who are designers or administrators, and the agent each of them connected; an agent or a service with a key of its own is not")
	}
	if _, err := s.sandboxHeld(ctx, name); err != nil {
		if e, ok := err.(*Error); ok && e.Code == CodeUnknownSandbox {
			e.Path = "/sandbox"
		}
		return nil, err
	}
	if ours {
		e := hintf(CodeForbidden, "", neverPlayed(as), "make a person in the sandbox to play, with create_user and an id nobody has here, such as "+strconv.Quote("test-"+as))
		e.Path = "/as"
		return nil, e
	}
	return s.sandboxes.Send(ctx, name, by, command, object)
}

// RemoveSandbox stops a sandbox and takes its files away: its documents,
// and what was changed there and not brought back. It is for an
// administrator (ADR-0137, item 12). The default one is refused. It
// answers how many documents of each class went, when the sandbox could
// still say.
func (s *Store) RemoveSandbox(ctx context.Context, name string, opts ...Option) (*Removal, error) {
	o, e := s.keeper(ctx, opts, "remove a sandbox")
	if e == nil {
		e = refuseAt(o, "removal of a sandbox")
	}
	if e == nil {
		e = s.makesSandboxes()
	}
	if e != nil {
		return nil, e
	}
	s.sandboxing.Lock()
	defer s.sandboxing.Unlock()
	if _, err := s.sandboxHeld(ctx, name); err != nil {
		return nil, err
	}
	if e := defaultStays(name); e != nil {
		return nil, e
	}
	out := &Removal{}
	// One that does not start is removed all the same.
	out.Classes, _ = s.sandboxes.Documents(ctx, name)
	if err := s.sandboxes.Remove(ctx, name); err != nil {
		return nil, storageErr("remove the sandbox "+name, err)
	}
	return out, s.sandboxRemoved(ctx, name, o.principal)
}

// previewSandbox answers what the removal of a sandbox would take away.
func (s *Store) previewSandbox(ctx context.Context, name string, opts []Option) (*Removal, error) {
	_, e := s.sandboxer(ctx, opts, "ask what the removal of a sandbox takes away")
	if e == nil {
		e = s.makesSandboxes()
	}
	if e != nil {
		return nil, e
	}
	if _, err := s.sandboxHeld(ctx, name); err != nil {
		return nil, err
	}
	out := &Removal{Blocked: defaultStays(name)}
	if s.sandboxes.Look(name).Missing {
		return out, nil
	}
	var err error
	if out.Classes, err = s.sandboxes.Documents(ctx, name); err != nil {
		return nil, err
	}
	return out, nil
}

// defaultStays refuses the removal of the default sandbox.
func defaultStays(name string) *Error {
	if name != DefaultSandbox {
		return nil
	}
	e := hintf(CodeNotAllowed, "", "the sandbox "+DefaultSandbox+" is the one every server has, and is never removed",
		"to start from what the server has now, make another with make_sandbox, and remove that one when its work is done")
	e.Path = "/name"
	return e
}

// sandboxRemoved writes who removed a sandbox, and when.
func (s *Store) sandboxRemoved(ctx context.Context, name string, by Principal) error {
	return s.writeUsers(context.WithoutCancel(ctx), func(w execer, now int64) error {
		_, err := w.ExecContext(ctx, "UPDATE fado_sandboxes SET removed_at = ?, removed_by = ?, removed_kind = ?, removed_for = ? WHERE name = ? AND removed_at = 0",
			now, by.ID, by.Kind, by.For, name)
		return storageErr("store the removal of the sandbox", err)
	}, func() {})
}

// peopleChanged counts the changes to the users, and to what is kept
// with them: while it answers the same number, sandboxPeople answers the
// same people.
func (s *Store) peopleChanged() int64 { return s.people.changes.Load() }

// sandboxPeople are the people of the server who are in its sandboxes,
// in the order of their ids.
func (s *Store) sandboxPeople() []SandboxMember {
	s.people.mu.RLock()
	defer s.people.mu.RUnlock()
	out := []SandboxMember{}
	for _, id := range sortedKeys(s.people.users) {
		u := s.people.users[id]
		if u.Kind != ActorPerson || u.Disabled {
			continue
		}
		p := Principal{System: u.System}
		if p.in(GroupDesigners) || p.in(GroupAdministrators) {
			out = append(out, SandboxMember{ID: u.ID, Name: u.Name, Groups: u.Groups})
		}
	}
	return out
}
