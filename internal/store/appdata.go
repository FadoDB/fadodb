package store

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/state"
)

// An app with its data (ADR-0108, step 2): the package carries every
// document of the app's classes as it stands, every row of its tables and
// the bytes of every file a document names; the import brings them in the
// one transaction of the definitions (item 11), each document with one
// event of its own, imported, and no rule fired (item 18).

// packageFiles is where the bytes of a file stand in a package: under
// files/<hash>.
const packageFiles = "files/"

// PackageDocuments are the documents of one class of a package.
type PackageDocuments struct {
	Class     string            `json:"class"`
	Documents []PackageDocument `json:"documents"`
}

// PackageDocument is one document as it stands: its id, its title, its
// state and its values in the shape get answers them, and who created it
// and when, where it came from.
type PackageDocument struct {
	ID        string `json:"id"`
	Title     string `json:"title,omitempty"`
	State     string `json:"state"`
	Values    Values `json:"values"`
	CreatedBy string `json:"created_by,omitempty"`
	CreatedAt int64  `json:"created_at"`
	// version is the version the document was read at, by and at who wrote
	// it and when, and files the files it names.
	version int64
	by      string
	at      int64
	files   []string
	// entered is the transition by which an import moves the document it
	// writes over into State.
	entered *model.Transition
}

// PackageRows are the rows of one table of a package.
type PackageRows struct {
	Table string   `json:"table"`
	Rows  []Values `json:"rows"`
}

// PackageFile is one file a document of the package names; its bytes
// stand under files/<hash>.
type PackageFile struct {
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

// The kinds of thing an import with data names beside the definitions:
// the documents of a class, the rows of a table, and the files, each with
// how many (ImportThing.Count).
const (
	ImportDocuments = "documents"
	ImportRows      = "rows"
	ImportFiles     = "files"
)

// exportWithData writes the package of an app with its documents, rows
// and files. It reads every document past every rule, so it is a content
// administrator's who gives a reason, and the log of reads keeps what it
// read before the package is written (ADR-0108, item 9). It holds the
// database's writes while it reads, so that the package is the database
// at one moment.
func (s *Store) exportWithData(ctx context.Context, w io.Writer, app string, opts []Option) error {
	o, e := s.asked(ctx, opts, "")
	if e != nil {
		return e
	}
	p := o.principal
	if !p.content() {
		e := hintf(CodeForbidden, "", who(p)+" may not export an app with its documents, which reads every document past every rule",
			"this is for the members of the system group "+GroupContentAdministrators+", who give a reason; a designer exports the app without data")
		e.Path = "/system/" + GroupContentAdministrators
		return e
	}
	if o.reason == "" {
		return reasonToRead(p, "every document of the app "+app, "/reason")
	}
	pkg, err := s.packageOf(app, p)
	if err != nil {
		return err
	}
	pkg.Data = true
	if pkg.Design, err = s.recordsOf(ctx, pkg.App); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errf(CodeClosed, "", "the store is closed")
	}
	entries, err := s.readData(ctx, pkg)
	if err != nil {
		return err
	}
	if err := s.logReadHeld(ctx, o, entries...); err != nil {
		return err
	}
	return writePackage(w, pkg, func(hash string) (io.ReadCloser, error) {
		r, _, err := s.blobs.Open(ctx, hash)
		if err != nil {
			return nil, &Error{Code: CodeStorage, Message: "read the file " + hash + ": " + err.Error()}
		}
		return r, nil
	})
}

// readData reads the documents of the package's classes, the rows of its
// tables and the files the documents name into the package, and answers
// what the log of reads keeps of it. The caller holds mu.
func (s *Store) readData(ctx context.Context, pkg *AppPackage) ([]*readLog, error) {
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	var entries []*readLog
	var files filesNamed
	for _, def := range pkg.Definitions.Classes {
		c := s.classes[strings.ToUpper(nameOf(def))]
		if c == nil {
			continue
		}
		docs, err := s.documentsOf(ctx, c, files.named)
		if err != nil {
			return nil, err
		}
		if len(docs) == 0 {
			continue
		}
		pkg.Documents = append(pkg.Documents, PackageDocuments{Class: c.cls.Name, Documents: docs})
		ids := make([]string, len(docs))
		for i, d := range docs {
			ids[i] = d.ID
		}
		entries = append(entries, &readLog{command: "export_app", class: c.cls.Name, docs: ids, rules: []string{"/access/read"}, rows: int64(len(docs)), hasRows: true, past: true})
	}
	for _, def := range pkg.Definitions.Tables {
		t := s.tables[strings.ToUpper(nameOf(def))]
		if t == nil {
			continue
		}
		out, err := t.everyRow(ctx)
		if err != nil {
			return nil, err
		}
		if len(out) == 0 {
			continue
		}
		pkg.Rows = append(pkg.Rows, PackageRows{Table: t.def.Name, Rows: out})
		entries = append(entries, &readLog{command: "export_app", table: t.def.Name, rules: []string{"/access/read"}, rows: int64(len(out)), hasRows: true, past: true})
	}
	var err error
	if pkg.Files, err = s.filesHeld(ctx, files.hashes); err != nil {
		return nil, err
	}
	return entries, nil
}

// everyRow reads every row of a table, in the order of its key.
func (t *table) everyRow(ctx context.Context) ([]Values, error) {
	rows, _, err := t.scanRows(ctx, t.readAll, 0)
	if err != nil {
		return nil, err
	}
	out := make([]Values, len(rows))
	for i, row := range rows {
		out[i], _ = getFields(row, t.leafIndex, "", t.def.Fields)
	}
	return out, nil
}

// filesNamed collects the files the documents that are read name, each
// once.
type filesNamed struct {
	seen   map[string]bool
	hashes []string
}

func (f *filesNamed) named(vals []formula.Value, pairs []filePair) {
	for _, fp := range pairs {
		if fp.hash < 0 || vals[fp.hash].IsBlank() {
			continue
		}
		h := vals[fp.hash].Str()
		if !f.seen[h] {
			if f.seen == nil {
				f.seen = map[string]bool{}
			}
			f.seen[h] = true
			f.hashes = append(f.hashes, h)
		}
	}
}

// filesHeld answers the size of each of the files, all of which the blob
// store holds.
func (s *Store) filesHeld(ctx context.Context, hashes []string) ([]PackageFile, error) {
	var out []PackageFile
	for _, h := range hashes {
		size, ok, err := s.blobs.Stat(ctx, h)
		if err != nil {
			return nil, &Error{Code: CodeStorage, Message: "read the file " + h + ": " + err.Error()}
		}
		if !ok {
			return nil, hintf(CodeUnknownBlob, "", "a document names the file "+h+", which the blob store does not hold", "check_blobs names the documents that name a file the store lacks")
		}
		out = append(out, PackageFile{Hash: h, Size: size})
	}
	return out, nil
}

// documentsOf reads every document of a class as it stands, under the
// version of the class that computed it, in the order of their ids, and
// tells named of the files each names.
func (s *Store) documentsOf(ctx context.Context, c *class, named func([]formula.Value, []filePair)) ([]PackageDocument, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT "id" FROM `+quote(c.table)+` ORDER BY "id"`)
	if err != nil {
		return nil, storageErr("read the documents of "+c.cls.Name, err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, storageErr("read the documents of "+c.cls.Name, err)
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, storageErr("read the documents of "+c.cls.Name, err)
	}
	return s.documentsAre(ctx, c, ids, named)
}

// documentsAre reads the documents of the ids as they stand, under the
// version of the class that computed each. The caller holds cmu, so an
// older version is looked up here: asking classAt for it would wait for
// the caller.
func (s *Store) documentsAre(ctx context.Context, c *class, ids []string, named func([]formula.Value, []filePair)) ([]PackageDocument, error) {
	docs := make([]PackageDocument, 0, len(ids))
	for _, id := range ids {
		row, err := c.scanRow(c.r.getCurrent.QueryRowContext(ctx, id), false)
		if err != nil {
			return nil, storageErr("read the document "+id+" of "+c.cls.Name, err)
		}
		vc := c
		if row.classVersion != c.cls.Version && row.classVersion != 0 {
			if vc, row, err = s.readUnder(ctx, c, s.versions[strings.ToUpper(c.cls.Name)][row.classVersion], row, false); err != nil {
				return nil, err
			}
		}
		kids, err := vc.loadChildren(ctx, row.id, row.version, nil, false)
		if err != nil {
			return nil, err
		}
		var own filesNamed
		both := func(vals []formula.Value, pairs []filePair) {
			named(vals, pairs)
			own.named(vals, pairs)
		}
		both(row.vals, vc.files)
		for ch, rs := range kids {
			for _, r := range rs {
				both(r, ch.files)
			}
		}
		d := vc.document(row, kids)
		docs = append(docs, PackageDocument{ID: row.id, Title: row.title, State: row.state, Values: d.Values, CreatedBy: row.life.CreatedBy, CreatedAt: row.life.CreatedAt,
			version: row.version, by: row.life.UpdatedBy, at: row.life.UpdatedAt, files: own.hashes})
	}
	return docs, nil
}

// allowsData refuses an import with data to a caller who is not an
// administrator and a designer too: people's data comes in by an
// administrator's choice (ADR-0108, item 9), and a package that holds
// none.
func allowsData(p Principal, pkg *AppPackage) *Error {
	if !p.in(GroupAdministrators) {
		e := hintf(CodeForbidden, "", who(p)+" may not import an app with its documents",
			"an import with data brings people's data in: it is for a member of the system group "+GroupAdministrators+" who is a designer too")
		e.Path = "/system/" + GroupAdministrators
		return e
	}
	if !pkg.Data {
		return hintf(CodeBadValue, "package", "the package of "+pkg.App+" holds no documents: it was exported without data", "export the app with data, or import it without")
	}
	return nil
}

// planData says what an import with data would do with the documents,
// the rows and the files of the package, and refuses a document whose id
// the class holds or held already (ADR-0108, item 10). The caller holds
// mu and cmu.
func (s *Store) planData(ctx context.Context, pkg *AppPackage, plan *ImportPreview) error {
	things := map[string]ImportThing{}
	for _, t := range plan.Things {
		if t.Kind == thingClass || t.Kind == thingTable {
			things[t.Kind+" "+strings.ToUpper(t.Name)] = t
		}
	}
	for _, pd := range pkg.Documents {
		th := ImportThing{Kind: ImportDocuments, Name: pd.Class, Status: ImportNew, Count: len(pd.Documents)}
		t, ok := things[thingClass+" "+strings.ToUpper(pd.Class)]
		if !ok {
			th.Status = ImportRefused
			th.Refusals = model.Diagnostics{{Code: model.CodeUnknownClass, Path: "/documents/" + pd.Class, Pos: -1, Message: "the package holds documents of " + pd.Class + ", which it does not define"}}
			plan.Things = append(plan.Things, th)
			continue
		}
		th.As = t.As
		ids := make([]string, len(pd.Documents))
		seen := map[string]bool{}
		var twice []string
		for i, d := range pd.Documents {
			ids[i] = d.ID
			if seen[d.ID] {
				twice = append(twice, d.ID)
			}
			seen[d.ID] = true
		}
		// The documents go into the class, or into its numbered copy: one
		// an earlier import made may hold them already.
		into := pd.Class
		if t.As != "" {
			into = t.As
		}
		var held []string
		if c := s.classes[strings.ToUpper(into)]; c != nil {
			var err error
			if held, err = s.heldIDs(ctx, c, ids); err != nil {
				return err
			}
		}
		switch {
		case len(twice) > 0:
			th.Status = ImportRefused
			th.Refusals = model.Diagnostics{{Code: model.CodeDuplicate, Path: "/documents/" + pd.Class, Pos: -1, Message: "the package holds the document " + twice[0] + " of " + pd.Class + " twice"}}
		case len(held) > 0:
			th.Status = ImportRefused
			th.Refusals = model.Diagnostics{{Code: model.CodeDuplicate, Path: "/documents/" + pd.Class, Pos: -1,
				Message: strconv.Itoa(len(held)) + " of the package's documents of " + pd.Class + " are in this database already, or were: " + some(held),
				Hint:    "a document comes in once and keeps its id: import into a database that never held them, or import the app without data"}}
		}
		plan.Things = append(plan.Things, th)
	}
	for _, pr := range pkg.Rows {
		th := ImportThing{Kind: ImportRows, Name: pr.Table, Status: ImportNew, Count: len(pr.Rows)}
		if t, ok := things[thingTable+" "+strings.ToUpper(pr.Table)]; ok {
			th.As = t.As
		} else {
			th.Status = ImportRefused
			th.Refusals = model.Diagnostics{{Code: model.CodeUnknownTable, Path: "/rows/" + pr.Table, Pos: -1, Message: "the package holds rows of " + pr.Table + ", which it does not define"}}
		}
		plan.Things = append(plan.Things, th)
	}
	if len(pkg.Files) > 0 {
		plan.Things = append(plan.Things, ImportThing{Kind: ImportFiles, Name: pkg.App, Status: ImportNew, Count: len(pkg.Files)})
	}
	return nil
}

// some names the first few of a list, and how many more there are.
func some(ids []string) string {
	if len(ids) <= 3 {
		return strings.Join(ids, ", ")
	}
	return strings.Join(ids[:3], ", ") + " and " + strconv.Itoa(len(ids)-3) + " more"
}

// heldIDs answers which of the ids the class holds, or held: a document
// deleted keeps its versions, and its id is not given again.
func (s *Store) heldIDs(ctx context.Context, c *class, ids []string) ([]string, error) {
	var held []string
	for from := 0; from < len(ids); from += 500 {
		part := ids[from:min(from+500, len(ids))]
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		rows, err := s.writer.QueryContext(ctx, `SELECT DISTINCT "id" FROM `+quote(c.history)+` WHERE "id" IN (`+marks(len(part))+`)`, args...)
		if err != nil {
			return nil, storageErr("read the documents of "+c.cls.Name, err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, storageErr("read the documents of "+c.cls.Name, err)
			}
			held = append(held, id)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, storageErr("read the documents of "+c.cls.Name, err)
		}
	}
	sort.Strings(held)
	return held, nil
}

// putFiles keeps the bytes of every file of the package under its hash,
// before the import's transaction begins (ADR-0108, item 11): the bytes
// of a file the store holds already are the same bytes, and bytes an
// import that then fails put stay, as any bytes no document names, which
// check_blobs sees.
func (s *Store) putFiles(ctx context.Context, z *zip.Reader, pkg *AppPackage) error {
	entries := map[string]*zip.File{}
	for _, f := range z.File {
		entries[f.Name] = f
	}
	for _, pf := range pkg.Files {
		f := entries[packageFiles+pf.Hash]
		r, err := f.Open()
		if err != nil {
			return hintf(CodeBadValue, "package", "the file "+pf.Hash+" of the package does not read: "+err.Error(), "")
		}
		hash, _, err := s.blobs.Put(ctx, r, s.maxBlob)
		r.Close()
		if err != nil {
			if err == ErrBlobTooLarge {
				return errf(CodeBlobTooLarge, "", "the file %s of the package exceeds the database's blob limit of %d bytes (ADR-0033)", pf.Hash, s.maxBlob)
			}
			return &Error{Code: CodeStorage, Message: "keep the file " + pf.Hash + ": " + err.Error()}
		}
		if hash != pf.Hash {
			return hintf(CodeBadValue, "package", "the bytes the package holds under "+pf.Hash+" are the file "+hash+", another file", "export the app again: the package was changed after it was made")
		}
	}
	return nil
}

// importData writes the rows and the documents of the package into the
// import's one transaction (ADR-0108, items 11 and 18). A row is written
// as import_rows writes it: one whose key is there is replaced. A
// document comes as it stands, under the class as the import leaves it:
// its id, its values and its state are the package's; it is created by
// the importer now, enters its state now, and its one event, imported,
// keeps in its reason where it came from, as source says it, and who
// created it and when. It fires no rule and queues no action; a timer of
// its state counts from now. The caller holds mu and cmu.
func (s *Store) importData(ctx context.Context, pkg *AppPackage, plan *ImportPreview, o options, tx *inOne, source string) error {
	target := map[string]string{}
	for _, t := range plan.Things {
		if t.Kind == ImportDocuments || t.Kind == ImportRows {
			name := t.Name
			if t.As != "" {
				name = t.As
			}
			target[t.Kind+" "+strings.ToUpper(t.Name)] = name
		}
	}
	now := s.now()
	for _, pr := range pkg.Rows {
		key := strings.ToUpper(target[ImportRows+" "+strings.ToUpper(pr.Table)])
		t := tx.tables[key]
		if t == nil {
			t = s.tables[key]
		}
		if t == nil {
			return errf(CodeUnknownTable, "", "the table %s is not there to take the package's rows", pr.Table)
		}
		if err := s.importRowsIn(ctx, t, pr.Rows, o, now, tx); err != nil {
			return err
		}
	}
	wakes := false
	for _, pd := range pkg.Documents {
		key := strings.ToUpper(target[ImportDocuments+" "+strings.ToUpper(pd.Class)])
		c, made := tx.classes[key], true
		if c == nil {
			c, made = s.classes[key], false
		}
		if c == nil {
			return errf(CodeUnknownClass, "", "the class %s is not there to take the package's documents", pd.Class)
		}
		if err := s.toTakeDocuments(ctx, c, made); err != nil {
			return err
		}
		err := s.importDocuments(ctx, c, pd, o, source, now, &wakes)
		if made {
			c.close()
		}
		if err != nil {
			return err
		}
	}
	if wakes {
		tx.after = append(tx.after, func(context.Context) error {
			s.wakeQueued(false, false)
			return nil
		})
	}
	return nil
}

// toTakeDocuments makes a class ready for the documents an import writes.
// One the transaction made has no statements until it is committed: its
// writer's are prepared for its documents, and the caller closes them
// after, for the class to prepare its own. The views of any other are made
// again, for them to take an import for an entry into a state as a
// creation is.
func (s *Store) toTakeDocuments(ctx context.Context, c *class, made bool) error {
	if made {
		return c.prepare(ctx, s.writer, nil)
	}
	for _, ddl := range append(c.dropViewDDL(), c.viewDDL()...) {
		if err := s.makes(ctx, s.writer, ddl); err != nil {
			return storageErr("make the views of "+c.cls.Name+" again", err)
		}
	}
	return nil
}

// importRowsIn writes rows into the import's one transaction, as
// import_rows writes them: one whose key is there is replaced.
func (s *Store) importRowsIn(ctx context.Context, t *table, rows []Values, o options, now time.Time, tx *inOne) error {
	if err := s.tableChange(ctx, t, ChangeImport, o.principal, now); err != nil {
		return err
	}
	upsert := t.upsertSQL()
	vals := make([]formula.Value, len(t.leaves))
	args := make([]any, 0, len(t.def.Columns))
	for i, row := range rows {
		if e := t.importedRow(row, vals, s.limits); e != nil {
			e.Variable = fmt.Sprintf("rows/%s[%d].%s", t.def.Name, i, e.Variable)
			return e
		}
		args = args[:0]
		for j, l := range t.leaves {
			args = encode(args, l, vals[j])
		}
		if _, err := s.writer.ExecContext(ctx, upsert, args...); err != nil {
			return storageErr(fmt.Sprintf("write row %d of %s", i, t.def.Name), err)
		}
	}
	key := strings.ToUpper(t.def.Name)
	tx.after = append(tx.after, func(context.Context) error {
		if t := s.tables[key]; t != nil {
			t.rowsWritten(false)
		}
		return nil
	})
	return nil
}

// importedRow reads a row that comes into the table into vals, one for
// each leaf, and refuses one the table does not take.
func (t *table) importedRow(row Values, vals []formula.Value, limits formula.Limits) *Error {
	for j := range vals {
		vals[j] = formula.Blank()
	}
	if err := setFields(vals, t.leafIndex, "", t.def.Fields, row, limits); err != nil {
		return err
	}
	for _, k := range t.def.Key {
		if vals[t.leafIndex[strings.ToUpper(k)]].IsBlank() {
			return errf(CodeRequired, k, "a key column is not blank")
		}
	}
	return nil
}

// importDocuments writes the documents of one class.
func (s *Store) importDocuments(ctx context.Context, c *class, pd PackageDocuments, o options, source string, now time.Time, wakes *bool) error {
	for i := range pd.Documents {
		d := &pd.Documents[i]
		if _, err := s.importDocument(ctx, c, d, false, o, source, now, wakes); err != nil {
			var e *Error
			if errors.As(err, &e) && e.Code != CodeStorage {
				e.Variable = "documents/" + c.cls.Name + "/" + d.ID + "/" + e.Variable
			}
			return err
		}
	}
	return nil
}

// importDocument writes one document as it stands where it comes from. A
// new one has one event, imported. Over the one the class holds it writes
// the next version, which keeps who created it here and when: a set, or,
// when it enters another state, a transition, the one that leads there,
// so that nothing counts it as made again. The reason of the event says
// from where it came, and who wrote it there and when. It answers the
// version written.
func (s *Store) importDocument(ctx context.Context, c *class, d *PackageDocument, over bool, o options, source string, now time.Time, wakes *bool) (int64, error) {
	row, kids, e := c.importedRow(*d, s.limits)
	if e != nil {
		return 0, e
	}
	dirty := s.dirtyFor(c)
	for i := range dirty {
		dirty[i] = true
	}
	if e := s.checkFiles(ctx, c, row, dirty, kids); e != nil {
		return 0, e
	}
	secs, actor := now.Unix(), o.principal.ID
	row.life = formula.Life{Version: 1, CreatedAt: secs, UpdatedAt: secs, EnteredAt: secs, CreatedBy: actor, UpdatedBy: actor, EnteredBy: actor}
	ev := eventInfo{kind: EventImported, to: row.state, origin: OriginCommand}
	var before *docRow
	if over {
		var err error
		if before, err = c.scanW(c.w.selectCurrent.QueryRowContext(ctx, d.ID), false); err != nil {
			return 0, storageErr("read the document "+d.ID+" of "+c.cls.Name, err)
		}
		row.version, row.life = before.version+1, before.life
		row.life.Version, row.life.UpdatedAt, row.life.UpdatedBy = row.version, secs, actor
		ev = eventInfo{kind: EventSet}
		if row.state != before.state {
			ev = eventInfo{kind: EventTransition, from: before.state, to: row.state, origin: OriginCommand}
			if by := d.entered; by != nil {
				ev.name = by.Name
			} else if ways := leading(c, before.state, row.state); len(ways) > 0 {
				ev.name = ways[0].Name
			}
			row.life.EnteredAt, row.life.EnteredBy, row.life.EnteredFrom = secs, actor, before.state
		}
		// Every list is written as it is where the document comes from.
		for _, ch := range c.children {
			if _, given := kids[ch]; !given {
				kids[ch] = nil
			}
		}
	}
	s.actAs(o.principal)
	did, by, at := "created", d.CreatedBy, d.CreatedAt
	if over && d.at != 0 {
		did, by, at = "changed", d.by, d.at
	}
	from := "imported from " + source
	if by != "" {
		from += "; " + did + " by " + by
	}
	s.acting.reason = from + " at " + time.Unix(at, 0).UTC().Format(time.RFC3339)
	eventID := s.ids.next(now)
	if err := s.write(ctx, c, before, row, kids, secs, eventID, actor, ev, "", "", businessDay(o, now)); err != nil {
		return 0, err
	}
	if c.timers {
		evalCtx := contextOf(o.principal, secs)
		evalCtx.ID = row.id
		fresh := before == nil || before.state != row.state
		n, err := s.queueWakes(ctx, c, &command{op: opCreate, c: c, o: o}, c, before, row, fresh, &evalCtx, eventID, 0, secs)
		if err != nil {
			return 0, err
		}
		*wakes = *wakes || n > 0
	}
	return row.version, nil
}

// leading are the transitions of a class that lead to a state, first those
// that leave the other one.
func leading(c *class, from, to string) []*model.Transition {
	var direct, others []*model.Transition
	for _, t := range c.cls.Transitions {
		switch {
		case t.To != to:
		case state.From(t, from):
			direct = append(direct, t)
		default:
			others = append(others, t)
		}
	}
	return append(direct, others...)
}

// importedRow makes the row of a document of a package as it stands: its
// id, title and state, and every stored value, a computed one too, in
// the class's layout. A live value is kept nowhere and is left out.
func (c *class) importedRow(d PackageDocument, limits formula.Limits) (*docRow, map[*child][]childRow, *Error) {
	if d.ID == "" || controlIn(d.ID) >= 0 {
		return nil, nil, errf(CodeBadValue, "id", "a document's id is a text without a line break, a tab or another control character")
	}
	if !c.cls.States.Has(d.State) {
		return nil, nil, errf(CodeBadValue, "state", "the class %s has no state %q", c.cls.Name, d.State)
	}
	row := &docRow{id: d.ID, title: d.Title, state: d.State, version: 1, classVersion: c.cls.Version}
	row.vals = make([]formula.Value, len(c.leaves))
	for i := range row.vals {
		row.vals[i] = formula.Blank()
	}
	kids := map[*child][]childRow{}
	names := make([]string, 0, len(d.Values))
	for name := range d.Values {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		x := d.Values[name]
		cv, ok := c.byName[strings.ToUpper(name)]
		if !ok {
			return nil, nil, errf(CodeUnknownVariable, name, "the class %s has no variable %s", c.cls.Name, name)
		}
		v := cv.v
		if v.Live() {
			continue
		}
		switch v.Type.Kind {
		case formula.KindRows, formula.KindArray:
			rows, err := cv.child.convert(x, limits)
			if err != nil {
				return nil, nil, err
			}
			kids[cv.child] = rows
		case formula.KindObject:
			if err := setFields(row.vals, c.leafIndex, v.Name, v.Type.Fields(), x, limits); err != nil {
				return nil, nil, err
			}
		default:
			val, err := toValue(x, v.Type, v.Accepts, v.Name, limits)
			if err != nil {
				return nil, nil, err
			}
			if !v.Computed {
				if err := checkStored(v, val); err != nil {
					return nil, nil, err
				}
			}
			row.vals[cv.leaf] = val
		}
	}
	return row, kids, nil
}

// packageHash names a package by the hash of its bytes, as the blob store
// keeps it.
func packageHash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
