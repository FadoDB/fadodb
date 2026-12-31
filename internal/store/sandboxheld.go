package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"sort"
	"strings"

	"github.com/FadoDB/fadodb/internal/model"
)

// What a server and a sandbox of it hold, side by side (ADR-0137, step
// 3). An import between the two compares three things for every name: what
// one holds, what the other holds, and what both held when it last went
// from one to the other, which the sandbox remembers.

// SandboxHeld is what one of the two holds, as the other reads it:
// everything a sandbox is made with, and in a sandbox where each thing
// came from.
type SandboxHeld struct {
	Things []HeldThing `json:"things"`
	Rows   []HeldRows  `json:"rows,omitempty"`
	// Files are the files its documents name; their bytes come after, for
	// the documents that are taken.
	Files []PackageFile `json:"files,omitempty"`
	// Origins are what a sandbox remembers of each thing; a server has
	// none.
	Origins []SandboxOrigin `json:"origins,omitempty"`
}

// HeldThing is one of them: a definition, a group, or a document of a
// design as Class:id, with its version there and who wrote it, and when.
type HeldThing struct {
	What    string `json:"what"`
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	App     string `json:"app,omitempty"`
	Version int64  `json:"version,omitempty"`
	By      string `json:"by,omitempty"`
	At      int64  `json:"at,omitempty"`
	// Hash names what it says, whoever holds it and in whatever version.
	Hash string `json:"hash"`
	// Def is the definition, or the document as a package has it.
	Def json.RawMessage `json:"def"`
	// Files are the hashes of the files a document names.
	Files []string `json:"files,omitempty"`
}

// HeldRows are the rows of a table that says they go along, and who last
// wrote one, and when.
type HeldRows struct {
	Table string    `json:"table"`
	Key   []string  `json:"key"`
	By    string    `json:"by,omitempty"`
	At    int64     `json:"at,omitempty"`
	Rows  []HeldRow `json:"rows"`
}

// HeldRow is a row of them: Key names it by the values of the key.
type HeldRow struct {
	Key    string `json:"key"`
	Hash   string `json:"hash"`
	Values Values `json:"values"`
}

// SandboxOrigin is what a sandbox remembers of a thing that went between
// it and its server: its version on the server and in the sandbox then,
// and Mark, the hash of what it said on both. A sandbox made before the
// engine kept the mark has none, and goes by the versions.
type SandboxOrigin struct {
	What  string `json:"what"`
	Name  string `json:"name"`
	There int64  `json:"there,omitempty"`
	Here  int64  `json:"here,omitempty"`
	Mark  string `json:"mark,omitempty"`
}

// hashOf names a content by its first 32 hexadecimal digits: two things
// that say the same have one name.
func hashOf(parts ...[]byte) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write(p)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// hashDefinition is the hash of a definition without its version, in
// whatever form it was written.
func hashDefinition(def []byte) string {
	if c, ok := canonical(def); ok {
		return hashOf(c)
	}
	return hashOf(def)
}

// hashValues is the hash of values without the blank ones: a variable or a
// column one side has and the other does not is then no difference while
// nothing is in it.
func hashValues(prefix string, v Values, but ...string) string {
	said := make(map[string]any, len(v))
	for name, x := range v {
		if x = notBlank(x); x != nil && !inFold(but, name) {
			said[name] = x
		}
	}
	text, err := json.Marshal(said)
	if err != nil {
		// Values as the store reads them are always JSON.
		return hashOf([]byte(prefix), []byte(err.Error()))
	}
	if c, ok := canonical(text); ok {
		text = c
	}
	return hashOf([]byte(prefix), text)
}

// notBlank is a value without what is blank in it, nil when nothing is
// left.
func notBlank(x any) any {
	switch v := x.(type) {
	case Values:
		return notBlank(map[string]any(v))
	case map[string]any:
		out := map[string]any{}
		for k, in := range v {
			if in = notBlank(in); in != nil {
				out[k] = in
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		if len(v) == 0 {
			return nil
		}
		out := make([]any, len(v))
		for i := range v {
			out[i] = notBlank(v[i])
		}
		return out
	}
	return x
}

func inFold(list []string, name string) bool {
	for _, n := range list {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// hashDocument is the hash of a document of a design: its state and its
// values. The engine sends a design record to review by itself when what
// it is about changes, on whichever side that happens first: that is no
// change of the record.
func (c *class) hashDocument(d *PackageDocument) string {
	if !c.design {
		return hashValues(d.State, d.Values)
	}
	state := d.State
	if state == model.DesignToReview {
		state = model.DesignConfirmed
	}
	return hashValues(state, d.Values, "changes")
}

// appOf is the app whose design the document is part of.
func (c *class) appOf(d *PackageDocument) string {
	name := "app"
	if c.cls.DesignOf != nil {
		name = c.cls.DesignOf.Name
	} else if !c.design {
		return ""
	}
	app, _ := d.Values[name].(string)
	return strings.TrimPrefix(app, model.LinkApp+":")
}

// rowKey names a row by the values of its key.
func rowKey(key []string, row Values) string {
	vals := make([]any, len(key))
	for i, k := range key {
		vals[i], _ = field(row, k)
	}
	text, _ := json.Marshal(vals)
	return hashOf(text)
}

// heldRowsOf are the rows of a table as an import compares them, with who
// wrote the newest one. The caller holds mu.
func (s *Store) heldRowsOf(ctx context.Context, t *table) (HeldRows, error) {
	out := HeldRows{Table: t.def.Name, Key: t.def.Key, Rows: []HeldRow{}}
	rows, err := t.everyRow(ctx)
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		out.Rows = append(out.Rows, HeldRow{Key: rowKey(t.def.Key, r), Hash: hashValues("", r), Values: r})
	}
	var event string
	var by sql.NullString
	err = s.db.QueryRowContext(ctx, "SELECT event_id, actor_id FROM fado_table_changes WHERE seq = (SELECT max("+quote(sinceColumn)+") FROM "+quote(t.name)+")").Scan(&event, &by)
	if err != nil && err != sql.ErrNoRows {
		return out, storageErr("read who wrote the rows of "+t.def.Name, err)
	}
	if at := idMoment(event); !at.IsZero() {
		out.By, out.At = by.String, at.Unix()
	}
	return out, nil
}

// sideOf says what the contents are to an import. The caller holds cmu.
func (s *Store) sideOf(all *sandboxContents) (*SandboxHeld, error) {
	h := &SandboxHeld{Things: []HeldThing{}, Rows: all.rows, Files: all.data.Files}
	for _, kind := range all.definitions() {
		for _, t := range kind.things {
			h.Things = append(h.Things, HeldThing{What: kind.what, Name: t.name, App: t.app, Version: int64(t.version), By: t.by, At: t.at, Hash: hashDefinition(t.def), Def: t.def})
		}
	}
	for _, g := range all.groups {
		def, err := json.Marshal(PackageGroup{Name: g.Name, Label: g.Label, Description: g.Description})
		if err != nil {
			return nil, storageErr("read the group "+g.Name, err)
		}
		// A group is there or it is not: how it is called where, and who is
		// in it, is each database's own.
		h.Things = append(h.Things, HeldThing{What: sandboxGroup, Name: g.Name, By: g.CreatedBy, At: g.CreatedAt, Hash: sandboxGroup, Def: def})
	}
	for _, pd := range all.data.Documents {
		c := s.classes[strings.ToUpper(pd.Class)]
		for i := range pd.Documents {
			d := &pd.Documents[i]
			def, err := json.Marshal(d)
			if err != nil {
				return nil, storageErr("read the document "+d.ID+" of "+pd.Class, err)
			}
			h.Things = append(h.Things, HeldThing{What: sandboxDocument, Name: pd.Class + ":" + d.ID, Title: d.Title, App: c.appOf(d), Version: d.version, By: d.by, At: d.at,
				Hash: c.hashDocument(d), Def: def, Files: d.files})
		}
	}
	return h, nil
}

// heldNow is what the database holds at this moment, for an import
// between a server and its sandbox: also names, in upper case, the tables
// whose rows are read whether or not they say so. The caller holds mu and
// cmu.
func (s *Store) heldNow(ctx context.Context, also map[string]bool) (*SandboxHeld, error) {
	all, err := s.everythingHeld(ctx, also)
	if err != nil {
		return nil, err
	}
	h, err := s.sideOf(all)
	if err != nil || s.sandboxOf == "" {
		return h, err
	}
	h.Origins, err = s.origins(ctx)
	return h, err
}

// Held is what the database holds at this moment, as the other side of an
// import reads it (ADR-0137, items 16 and 19). It is the host program's to
// ask, for the server or the sandbox at the other end; who asked was let
// through there.
func (s *Store) Held(ctx context.Context) (*SandboxHeld, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errf(CodeClosed, "", "the store is closed")
	}
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	return s.heldNow(ctx, nil)
}

// HeldFile opens a file the database holds, for the other side.
func (s *Store) HeldFile(ctx context.Context, hash string) (io.ReadCloser, error) {
	r, _, err := s.blobs.Open(ctx, hash)
	if err != nil {
		return nil, &Error{Code: CodeStorage, Message: "read the file " + hash + ": " + err.Error()}
	}
	return r, nil
}

// asServer is a database as its sandboxes ask it.
type asServer struct{ s *Store }

func (a asServer) Held(ctx context.Context) (*SandboxHeld, error) { return a.s.Held(ctx) }
func (a asServer) File(ctx context.Context, hash string) (io.ReadCloser, error) {
	return a.s.HeldFile(ctx, hash)
}

// origins reads what the sandbox remembers.
func (s *Store) origins(ctx context.Context) ([]SandboxOrigin, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT what, name, there, here, mark FROM fado_sandbox_things")
	if err != nil {
		return nil, storageErr("read where the things of the sandbox came from", err)
	}
	defer rows.Close()
	out := []SandboxOrigin{}
	for rows.Next() {
		var o SandboxOrigin
		if err := rows.Scan(&o.What, &o.Name, &o.There, &o.Here, &o.Mark); err != nil {
			return nil, storageErr("read where the things of the sandbox came from", err)
		}
		out = append(out, o)
	}
	return out, storageErr("read where the things of the sandbox came from", rows.Err())
}

// remember writes what the sandbox knows from now on of things that went
// between it and its server.
func remember(ctx context.Context, w execer, origins []SandboxOrigin) error {
	for _, o := range origins {
		if _, err := w.ExecContext(ctx, "INSERT INTO fado_sandbox_things (what, name, there, here, mark) VALUES (?, ?, ?, ?, ?)"+
			" ON CONFLICT (what, name) DO UPDATE SET there = excluded.there, here = excluded.here, mark = excluded.mark", o.What, o.Name, o.There, o.Here, o.Mark); err != nil {
			return storageErr("keep where the "+o.What+" "+o.Name+" came from", err)
		}
	}
	return nil
}

// Held is what the sandbox holds, for an import of its server, and File
// opens a file it holds.
func (b *SandboxSide) Held(ctx context.Context) (*SandboxHeld, error) { return b.s.Held(ctx) }
func (b *SandboxSide) File(ctx context.Context, hash string) (io.ReadCloser, error) {
	return b.s.HeldFile(ctx, hash)
}

// Took tells the sandbox what its server took from it: both hold the same
// from then on, until one of them is changed.
func (b *SandboxSide) Took(ctx context.Context, origins []SandboxOrigin) error {
	s := b.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errf(CodeClosed, "", "the store is closed")
	}
	if err := s.beginWriter(ctx, "BEGIN IMMEDIATE"); err != nil {
		return storageErr("begin", err)
	}
	if err := remember(ctx, s.writer, origins); err != nil {
		_ = s.rollbackWriter()
		return err
	}
	return storageErr("commit", s.endTransaction(ctx))
}

// firstOrigins are what a sandbox remembers of what it is made with.
func firstOrigins(h *SandboxHeld) []SandboxOrigin {
	out := make([]SandboxOrigin, 0, len(h.Things))
	for _, t := range h.Things {
		out = append(out, SandboxOrigin{What: t.What, Name: t.Name, There: t.Version, Here: 1, Mark: t.Hash})
	}
	for _, r := range h.Rows {
		for _, row := range r.Rows {
			out = append(out, SandboxOrigin{What: sandboxRow, Name: rowName(r.Table, row.Key), Mark: row.Hash})
		}
	}
	return out
}

// rowName is under what a sandbox remembers a row.
func rowName(table, key string) string { return table + ":" + key }

// thingsByName finds the things by kind and name, for the two sides to be
// compared: a name is one name in any case, but an id is kept as it is
// written.
func thingsByName(things []HeldThing) map[string]*HeldThing {
	out := make(map[string]*HeldThing, len(things))
	for i := range things {
		out[thingKey(things[i].What, things[i].Name)] = &things[i]
	}
	return out
}

// thingKey is under what a thing is found on the other side.
func thingKey(what, name string) string {
	switch what {
	case sandboxGroup:
		return what + ":" + name
	case sandboxDocument, sandboxRow:
		class, id, _ := strings.Cut(name, ":")
		return what + ":" + strings.ToUpper(class) + ":" + id
	}
	return what + ":" + strings.ToUpper(name)
}

// filesOf are the files the things name, each once, in the order of their
// hashes.
func filesOf(things []*HeldThing) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range things {
		for _, h := range t.Files {
			if !seen[h] {
				seen[h] = true
				out = append(out, h)
			}
		}
	}
	sort.Strings(out)
	return out
}
