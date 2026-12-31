package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// What a sandbox holds when it is made (ADR-0137, items 7 to 10):
// everything the server defines, as it stands at one moment, the
// documents that are part of a design, and the rows of the tables that
// say theirs go along. Each thing is taken as it is stored: it was
// checked when it was defined, and whether a program can carry it out is
// asked when it runs.

// The kinds of thing a sandbox remembers the origin of, beside the kinds
// of definition: the group of a name, a document of a design as Class:id,
// and a row of a table as Table:key.
const (
	sandboxGroup    = "group"
	sandboxDocument = "document"
	sandboxRow      = "row"
)

// sandboxContents is everything defined in a database at one moment.
type sandboxContents struct {
	schemas, apps, tables, actions, classes, inlets, words []storedThing
	groups                                                 []Group
	// data holds the documents of the designs, the rows that go along
	// and the files the documents name; the bytes of the files are read
	// after, since a file never changes under its hash.
	data AppPackage
	// rows are the same rows as an import compares them, and origins what
	// the sandbox remembers of all of it.
	rows    []HeldRows
	origins []SandboxOrigin
	// empty are the tables that hold rows and come without them.
	empty []string
}

// storedThing is a definition as the database stores it: with the app it
// belongs to, and who defined that version and when.
type storedThing struct {
	name    string
	version int
	def     []byte
	app, by string
	at      int64
}

// stored is a definition with what is known of its version.
func stored(name string, version int, def []byte, app string, d Defined) storedThing {
	return storedThing{name: name, version: version, def: withoutVersion(def), app: app, by: d.By, at: d.At}
}

// definitions are the definitions by kind, each after those it may name.
func (all *sandboxContents) definitions() []struct {
	what   string
	things []storedThing
} {
	return []struct {
		what   string
		things []storedThing
	}{{DefinitionApp, all.apps}, {DefinitionSchema, all.schemas}, {DefinitionTable, all.tables}, {DefinitionAction, all.actions},
		{DefinitionClass, all.classes}, {DefinitionInlet, all.inlets}, {DefinitionWords, all.words}}
}

// everythingDefined reads what a sandbox is made of. The commits of the
// database wait meanwhile, so that it is the database at one moment.
func (s *Store) everythingDefined(ctx context.Context) (*sandboxContents, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errf(CodeClosed, "", "the store is closed")
	}
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	all, err := s.everythingHeld(ctx, nil)
	if err != nil {
		return nil, err
	}
	h, err := s.sideOf(all)
	if err != nil {
		return nil, err
	}
	all.origins = firstOrigins(h)
	return all, nil
}

// everythingHeld reads it for a caller that holds mu and cmu, with the
// rows of the tables that say theirs go along, and of the tables also
// names, in upper case.
func (s *Store) everythingHeld(ctx context.Context, also map[string]bool) (*sandboxContents, error) {
	all := &sandboxContents{empty: []string{}}
	who, err := s.definers(ctx)
	if err != nil {
		return nil, err
	}
	for _, name := range s.schemas.Names() {
		// The vocabulary is in every database.
		if def, own := s.schemaJSON[strings.ToUpper(name)]; own {
			sch, _ := s.schemas.Lookup(name)
			t := stored(sch.Name, sch.Version, nil, "", who[definedIn{DefinitionSchema, strings.ToUpper(sch.Name), sch.Version}])
			t.def = def
			all.schemas = append(all.schemas, t)
		}
	}
	for _, name := range s.appOrder {
		if a := s.apps[strings.ToUpper(name)]; a != nil && !strings.EqualFold(a.Name, model.SystemApp) {
			all.apps = append(all.apps, stored(a.Name, a.Version, a.json, a.Name, who[definedIn{DefinitionApp, strings.ToUpper(a.Name), a.Version}]))
		}
	}
	for _, name := range s.actionOrder {
		a := s.actions[strings.ToUpper(name)]
		all.actions = append(all.actions, stored(a.spec.Name, a.spec.Version, a.json, "", a.defined))
	}
	for _, name := range s.inletOrder {
		if in := s.inlets[strings.ToUpper(name)]; !in.removed {
			all.inlets = append(all.inlets, stored(in.spec.Name, in.spec.Version, in.json, "", in.defined))
		}
	}
	for _, key := range s.wordsOrder {
		if w := s.words[key]; !w.removed {
			all.words = append(all.words, stored(w.name(), w.version, w.json, s.appOfTarget(w), w.defined))
		}
	}
	s.people.mu.RLock()
	for _, name := range sortedKeys(s.people.groups) {
		all.groups = append(all.groups, *s.people.groups[name])
	}
	s.people.mu.RUnlock()

	var files filesNamed
	take := func(c *class) error {
		docs, err := s.documentsOf(ctx, c, files.named)
		if err == nil && len(docs) > 0 {
			all.data.Documents = append(all.data.Documents, PackageDocuments{Class: c.cls.Name, Documents: docs})
		}
		return err
	}
	for _, name := range s.order {
		c := s.classes[strings.ToUpper(name)]
		if c == nil {
			continue
		}
		if c.brought {
			// The engine brings the class to the sandbox too. The design
			// records are part of the design of their apps (ADR-0114).
			if c.design {
				if err := take(c); err != nil {
					return nil, err
				}
			}
			continue
		}
		if strings.EqualFold(c.cls.Name, model.DesignRecordClass) {
			return nil, hintf(CodeNotSupported, "", "the database keeps a class "+c.cls.Name+" of its own, from before the engine had one, and a sandbox has the engine's", "")
		}
		all.classes = append(all.classes, stored(c.cls.Name, c.cls.Version, c.json, c.cls.App, c.cls.Defined))
		if c.cls.DesignOf != nil && c.cls.States != nil {
			if err := take(c); err != nil {
				return nil, err
			}
		}
	}
	for _, name := range s.tableOrder {
		t := s.tables[strings.ToUpper(name)]
		if t == nil || t.system {
			continue
		}
		all.tables = append(all.tables, stored(t.def.Name, t.def.Version, t.json, t.def.App, t.def.Defined))
		if !t.def.SandboxRows && !also[strings.ToUpper(name)] {
			var holds bool
			if err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+quote(t.name)+")").Scan(&holds); err != nil {
				return nil, storageErr("read "+t.def.Name, err)
			}
			if holds {
				all.empty = append(all.empty, t.def.Name)
			}
			continue
		}
		held, err := s.heldRowsOf(ctx, t)
		if err != nil {
			return nil, err
		}
		all.rows = append(all.rows, held)
		rows := make([]Values, len(held.Rows))
		for i, r := range held.Rows {
			rows[i] = r.Values
		}
		all.data.Rows = append(all.data.Rows, PackageRows{Table: t.def.Name, Rows: rows})
	}
	all.data.Files, err = s.filesHeld(ctx, files.hashes)
	return all, err
}

// definers are who defined the versions of the apps and the schemas, and
// when: the store keeps that in memory for every other definition.
func (s *Store) definers(ctx context.Context) (map[definedIn]Defined, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT what, name, version, defined_by, defined_at FROM definitions WHERE what IN (?, ?)", DefinitionApp, DefinitionSchema)
	if err != nil {
		return nil, storageErr("read who defined", err)
	}
	defer rows.Close()
	out := map[definedIn]Defined{}
	for rows.Next() {
		var k definedIn
		var by sql.NullString
		var d Defined
		if err := rows.Scan(&k.what, &k.name, &k.version, &by, &d.At); err != nil {
			return nil, storageErr("read who defined", err)
		}
		k.name, d.By = strings.ToUpper(k.name), by.String
		out[k] = d
	}
	return out, storageErr("read who defined", rows.Err())
}

// appOfTarget is the app of the class or the table that words translate.
func (s *Store) appOfTarget(w *wordsDef) string {
	if t, _, e := s.wordsTarget(w.kind, w.target); e == nil {
		switch {
		case t.Class != nil:
			return t.Class.App
		case t.Table != nil:
			return t.Table.App
		}
	}
	return ""
}

// fillSandbox makes the database of a sandbox at the path and brings
// everything into it, defined by whoever makes it. Whatever fails, the
// database is closed, for the keeper to take away.
func (s *Store) fillSandbox(ctx context.Context, path string, all *sandboxContents, by Principal) error {
	to, err := Open(path, Options{Users: true, Alone: "the server that makes the sandbox", Outbox: OutboxOptions{Manual: true}, SandboxOf: s.sandboxes.Of(),
		MaxText: s.limits.MaxText, MaxBlob: s.maxBlob, TimeZone: s.TimeZone(), MaxQuestion: s.maxQuestion, Now: s.now})
	if err != nil {
		return err
	}
	to.asStored = true
	err = to.fillFrom(ctx, s, all, by)
	if cerr := to.Close(); err == nil {
		err = cerr
	}
	return err
}

func (s *Store) fillFrom(ctx context.Context, from *Store, all *sandboxContents, by Principal) error {
	// Who made the sandbox defines in it what it is made with, with the
	// work the making needs, whatever they hold on the server.
	p := Principal{ID: by.ID, Kind: by.Kind, System: []string{GroupAdministrators, GroupDesigners}}
	as := As(p)
	in := func(what string, things []storedThing, define func(def []byte) error) error {
		for _, t := range things {
			if err := define(t.def); err != nil {
				return notTaken(what, t.name, err)
			}
		}
		return nil
	}
	for _, g := range all.groups {
		if _, err := s.CreateGroup(ctx, Group{Name: g.Name, Label: g.Label, Description: g.Description}, as); err != nil {
			return notTaken("group", g.Name, err)
		}
	}
	if err := in(DefinitionSchema, all.schemas, func(def []byte) error { _, err := s.DefineSchema(ctx, def, as); return err }); err != nil {
		return err
	}
	if err := in(DefinitionApp, all.apps, func(def []byte) error { _, err := s.DefineApp(ctx, def, as); return err }); err != nil {
		return err
	}
	if err := in(DefinitionTable, all.tables, func(def []byte) error { _, err := s.DefineTable(ctx, def, as); return err }); err != nil {
		return err
	}
	if err := in(DefinitionAction, all.actions, func(def []byte) error { _, err := s.DefineAction(ctx, def, as); return err }); err != nil {
		return err
	}
	if len(all.classes) > 0 {
		// All at once: they name each other, whatever apps they are in.
		defs := make([][]byte, len(all.classes))
		for i, c := range all.classes {
			defs[i] = c.def
		}
		if _, err := s.DefineClasses(ctx, defs, as); err != nil {
			return notTaken("classes", "", err)
		}
	}
	if err := in(DefinitionInlet, all.inlets, func(def []byte) error { _, err := s.DefineInlet(ctx, def, as); return err }); err != nil {
		return err
	}
	if err := in(DefinitionWords, all.words, func(def []byte) error { _, err := s.DefineWords(ctx, def, as); return err }); err != nil {
		return err
	}
	for _, f := range all.data.Files {
		if err := bringFile(ctx, from, s, f.Hash); err != nil {
			return err
		}
	}
	return s.fillData(ctx, all, p)
}

// notTaken says which thing of the server its sandbox did not take: a
// fault of the engine, since the server holds it.
func notTaken(what, name string, err error) error {
	return &Error{Code: CodeStorage, Message: "make the sandbox: the " + strings.TrimSpace(what+" "+name) + " of the server was not taken as it is stored: " + err.Error()}
}

func bringFile(ctx context.Context, from, to *Store, hash string) error {
	r, _, err := from.blobs.Open(ctx, hash)
	if err != nil {
		return &Error{Code: CodeStorage, Message: "read the file " + hash + ": " + err.Error()}
	}
	defer r.Close()
	if _, _, err := to.blobs.Put(ctx, r, to.maxBlob); err != nil {
		return &Error{Code: CodeStorage, Message: "keep the file " + hash + ": " + err.Error()}
	}
	return nil
}

// fillData brings the documents and the rows in one transaction, as an
// import with data does (importData), and beside them where everything
// in the sandbox came from.
func (s *Store) fillData(ctx context.Context, all *sandboxContents, by Principal) error {
	plan := &ImportPreview{}
	for _, d := range all.data.Documents {
		plan.Things = append(plan.Things, ImportThing{Kind: ImportDocuments, Name: d.Class})
	}
	for _, r := range all.data.Rows {
		plan.Things = append(plan.Things, ImportThing{Kind: ImportRows, Name: r.Table})
	}
	s.mu.Lock()
	defer s.endCommit()
	s.cmu.Lock()
	defer s.cmu.Unlock()
	if err := s.beginWriter(ctx, "BEGIN IMMEDIATE"); err != nil {
		return storageErr("begin", err)
	}
	tx := newInOne()
	err := s.importData(ctx, &all.data, plan, options{principal: by}, tx, s.sandboxOf)
	if err == nil {
		err = remember(ctx, s.writer, all.origins)
	}
	if err == nil {
		err = storageErr("commit", s.endTransaction(ctx))
	}
	if err != nil {
		_ = s.rollbackWriter()
		return err
	}
	for _, adopt := range tx.after {
		if err := adopt(ctx); err != nil {
			return err
		}
	}
	return nil
}

// SandboxSide is what the program that serves a sandbox of a server does
// with it for the server (ADR-0137): it keeps the people of the server in
// it, lets one of them in without signing in again, and counts what it
// holds.
type SandboxSide struct{ s *Store }

// SandboxSide answers it for a database that is a sandbox and keeps
// users, false for any other.
func (s *Store) SandboxSide() (*SandboxSide, bool) {
	if s.sandboxOf == "" || !s.people.on {
		return nil, false
	}
	return &SandboxSide{s}, true
}

// Documents counts the documents of each class that holds one.
func (b *SandboxSide) Documents(ctx context.Context) ([]RemovedClass, error) {
	s := b.s
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	out := []RemovedClass{}
	for _, name := range s.order {
		c := s.classes[strings.ToUpper(name)]
		if c == nil || c.cls.States == nil {
			continue
		}
		n := RemovedClass{Name: c.cls.Name}
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+quote(c.table)).Scan(&n.Documents); err != nil {
			return nil, storageErr("count the documents of "+c.cls.Name, err)
		}
		if n.Documents > 0 {
			out = append(out, n)
		}
	}
	return out, nil
}

// Members makes the people in the sandbox those of the list: each is an
// administrator and a designer of it, with the groups they had on the
// server the day they first came. One who came so and is no longer on
// the list is disabled, which ends what they have open there. A person
// made in the sandbox itself is left alone.
func (b *SandboxSide) Members(ctx context.Context, members []SandboxMember) error {
	s := b.s
	came := map[string]bool{}
	rows, err := s.db.QueryContext(ctx, "SELECT user FROM fado_sandbox_members")
	if err != nil {
		return storageErr("read who came from the server", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return storageErr("read who came from the server", err)
		}
		came[id] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return storageErr("read who came from the server", err)
	}
	s.people.mu.RLock()
	var changed []*User
	fresh := map[string]bool{}
	on := map[string]bool{}
	for _, m := range members {
		on[m.ID] = true
		old := s.people.users[m.ID]
		if old == nil {
			fresh[m.ID] = true
			changed = append(changed, &User{ID: m.ID, Kind: ActorPerson, Name: m.Name, Groups: once(m.Groups), System: []string{GroupAdministrators, GroupDesigners}})
			continue
		}
		u := *old
		u.Name, u.Disabled, u.System = m.Name, false, once(append([]string{GroupAdministrators, GroupDesigners}, old.System...))
		if !came[m.ID] || old.Disabled || old.Name != u.Name || len(old.System) != len(u.System) {
			changed = append(changed, &u)
		}
	}
	for id := range came {
		if old := s.people.users[id]; !on[id] && old != nil && !old.Disabled {
			u := *old
			u.Disabled = true
			changed = append(changed, &u)
		}
	}
	s.people.mu.RUnlock()
	if len(changed) == 0 {
		return nil
	}
	var made []*Group
	return s.writeUsers(ctx, func(w execer, now int64) error {
		made = nil
		for _, u := range changed {
			what := UserChanged
			var err error
			if fresh[u.ID] {
				what = UserCreated
				_, err = w.ExecContext(ctx, "INSERT INTO fado_users (id, kind, name, groups, system_groups, disabled, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 0, ?, ?)",
					u.ID, u.Kind, u.Name, listJSON(u.Groups), listJSON(u.System), now, now)
			} else {
				_, err = w.ExecContext(ctx, "UPDATE fado_users SET name = ?, system_groups = ?, disabled = ?, updated_at = ? WHERE id = ?", u.Name, listJSON(u.System), u.Disabled, now, u.ID)
			}
			if err != nil {
				return storageErr("store the user", err)
			}
			if _, err := w.ExecContext(ctx, "INSERT INTO fado_sandbox_members (user) VALUES (?) ON CONFLICT (user) DO NOTHING", u.ID); err != nil {
				return storageErr("store who came from the server", err)
			}
			groups, err := s.newGroups(ctx, w, u.Groups, Principal{}, now)
			if err != nil {
				return err
			}
			made = append(made, groups...)
			if err := recordUserChange(ctx, w, u.ID, what, Principal{}, now, u); err != nil {
				return err
			}
		}
		return nil
	}, func() {
		for _, u := range changed {
			s.people.users[u.ID] = u
		}
		s.publishGroups(made)
	})
}

// Caller answers whom a command of the server's runs as in the sandbox
// (ADR-0137, item 13): the person it names, who is one of its people; or
// the agent that person connected on the server, acting for them with the
// groups and system groups they have here. The server knows the agent by
// its pass and vouches for it: nobody allows it a second time. It becomes
// a user of the sandbox the first time, so that the log can name it. One
// who was disabled here answers ErrUnknownKey, as at every door. A
// command that names somebody to be played as is theirs all the same
// until Play has looked at whom they play (item 23).
func (b *SandboxSide) Caller(ctx context.Context, by SandboxCaller) (Principal, error) {
	s := b.s
	person := by.ID
	if by.For != "" {
		person = by.For
	}
	s.people.mu.RLock()
	u, agent := s.people.users[person], s.people.users[by.ID]
	s.people.mu.RUnlock()
	if u == nil || u.Disabled || u.Kind != ActorPerson {
		return Principal{}, ErrUnknownKey
	}
	p := Principal{ID: u.ID, Kind: u.Kind, Groups: u.Groups, System: u.System, Outside: u.Outside, handed: true}
	if by.For == "" {
		return p, nil
	}
	if agent == nil {
		made := &User{ID: by.ID, Kind: ActorAgent, Name: by.Name, Groups: []string{}, System: []string{}}
		err := s.writeUsers(ctx, func(w execer, now int64) error {
			// Two of its commands may come at once: the first makes it.
			got, err := w.ExecContext(ctx, "INSERT INTO fado_users (id, kind, name, groups, system_groups, disabled, created_at, updated_at) VALUES (?, ?, ?, '[]', '[]', 0, ?, ?) ON CONFLICT (id) DO NOTHING",
				made.ID, made.Kind, made.Name, now, now)
			if err != nil {
				return storageErr("store the agent", err)
			}
			if n, _ := got.RowsAffected(); n == 0 {
				return nil
			}
			return recordUserChange(ctx, w, made.ID, UserCreated, Principal{}, now, made)
		}, func() {
			if s.people.users[made.ID] == nil {
				s.people.users[made.ID] = made
			}
		})
		if err != nil {
			return Principal{}, err
		}
		s.people.mu.RLock()
		agent = s.people.users[by.ID]
		s.people.mu.RUnlock()
	}
	if agent == nil || agent.Disabled || agent.Kind != ActorAgent {
		return Principal{}, ErrUnknownKey
	}
	s.subs.vouch(by.ID, by.For)
	p.ID, p.Kind, p.For = by.ID, ActorAgent, by.For
	return p, nil
}

// ticketPrefix begins the secret that opens a sandbox once, and
// ticketLasts is for how long it does.
const (
	ticketPrefix = "fadot_"
	ticketLasts  = time.Minute
)

// wayIn is what a ticket opens: the sandbox, for one person, once.
type wayIn struct {
	user string
	ends int64
}

// Ticket answers a secret that opens the sandbox for one of its people,
// once and within a minute, and until when.
func (b *SandboxSide) Ticket(user string) (string, int64, error) {
	s := b.s
	s.people.mu.RLock()
	u := s.people.users[user]
	s.people.mu.RUnlock()
	if u == nil || u.Disabled || u.Kind != ActorPerson {
		return "", 0, unknownUser(user)
	}
	id, secret, err := secretText()
	if err != nil {
		return "", 0, &Error{Code: CodeStorage, Message: "make the way in: " + err.Error()}
	}
	now := s.now()
	t := wayIn{user: user, ends: now.Add(ticketLasts).Unix()}
	g := s.signingIn()
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, held := range g.tickets {
		if held.ends <= now.Unix() {
			delete(g.tickets, k)
		}
	}
	text := ticketPrefix + id + "_" + secret
	g.tickets[sha256.Sum256([]byte(text))] = t
	return text, t.ends, nil
}

// WayServer is the way in of a person of the server into its sandbox,
// who signed in there (ADR-0137, item 11).
const WayServer = "server"

// EnterWithTicket gives the session of the person a ticket was made for,
// and uses it up. A ticket that ended, or was used, is refused in the
// words of a sign-in.
func (s *Store) EnterWithTicket(ctx context.Context, text, address string, lengths SessionLengths) (*Session, error) {
	g := s.signingIn()
	g.mu.Lock()
	hash := sha256.Sum256([]byte(text))
	t, ok := g.tickets[hash]
	delete(g.tickets, hash)
	g.mu.Unlock()
	if !ok || t.ends <= s.now().Unix() {
		return nil, refused()
	}
	return s.beginSession(ctx, t.user, "", WayServer, address, lengths, func(execer, int64) error {
		s.people.mu.RLock()
		defer s.people.mu.RUnlock()
		if u := s.people.users[t.user]; u == nil || u.Disabled {
			return refused()
		}
		return nil
	})
}
