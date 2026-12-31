package store

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// An app goes from one database to another in a package (ADR-0108): a
// zip archive whose package.json holds the app's definitions, as get_*
// answers them, in an order in which each can be defined. This build
// writes and reads packages without data, step 1 of ADR-0108: the app,
// its tables and classes, the action definitions their rules name, and
// the groups their formulas name. Documents, rows and files, a clasp,
// schemas, inlets and words come with later steps.

// PackageFormat is the format of a package this engine writes and reads.
const PackageFormat = 1

// PackageEntry is the name of the description inside a package.
const PackageEntry = "package.json"

// maxPackageJSON is the most a package's description may be.
const maxPackageJSON = 16 << 20

// AppPackage is the description of a package (ADR-0108, items 2 and 3).
type AppPackage struct {
	Format int    `json:"format"`
	App    string `json:"app"`
	// Made says when, by whom and from which engine the package was made.
	Made PackageMade `json:"made"`
	// Data says whether the package holds documents, rows and files
	// (ADR-0108, item 4): Documents, Rows and Files then say which, and
	// the bytes of each file stand in the archive under files/<hash>.
	Data        bool               `json:"data"`
	Definitions PackageDefinitions `json:"definitions"`
	// Groups are the groups the formulas of the package name, by name and
	// description, without members (the owner's ruling of 2026-11-18).
	Groups []PackageGroup `json:"groups"`
	// Needs are the classes and tables of other apps the package names and
	// does not hold (ADR-0108, item 6): the database that takes it has
	// them, or the import is refused.
	Needs []PackageNeed `json:"needs,omitempty"`
	// Documents are the documents of each class of the app, as they
	// stand; Rows the rows of each of its tables; Files the files the
	// documents name. A package without data has none.
	Documents []PackageDocuments `json:"documents,omitempty"`
	Rows      []PackageRows      `json:"rows,omitempty"`
	Files     []PackageFile      `json:"files,omitempty"`
	// Design are the app's design records, every one in every state, as
	// they stand (ADR-0114, item 13): the app's own, not its data, so a
	// package without data carries them too.
	Design []PackageDocument `json:"design,omitempty"`
}

// PackageMade says where a package came from.
type PackageMade struct {
	At string `json:"at"`
	By string `json:"by,omitempty"`
}

// PackageDefinitions are the definitions a package holds, each as it is
// stored, without its version.
type PackageDefinitions struct {
	App     json.RawMessage   `json:"app"`
	Tables  []json.RawMessage `json:"tables,omitempty"`
	Actions []json.RawMessage `json:"actions,omitempty"`
	Classes []json.RawMessage `json:"classes,omitempty"`
}

// PackageGroup is a group a package names.
type PackageGroup struct {
	Name        string `json:"name"`
	Label       string `json:"label,omitempty"`
	Description string `json:"description,omitempty"`
}

// PackageNeed is a class or a table of another app a package names.
type PackageNeed struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// ImportPreview is what an import would do, or did (ADR-0108, item 10).
type ImportPreview struct {
	App string `json:"app,omitempty"`
	// From is the sandbox, or in a sandbox the server, that an import takes
	// from when it takes no package (ADR-0137); its things are the lines of
	// what would change.
	From   string        `json:"from,omitempty"`
	Things []ImportThing `json:"things"`
	Groups []ImportGroup `json:"groups"`
	// Refused says that the import is refused: a thing says why.
	Refused bool `json:"refused"`
}

// What an import does with one thing of a package.
const (
	ImportNew       = "new"
	ImportUnchanged = "unchanged"
	ImportVersion   = "version"
	ImportCopy      = "copy"
	ImportThere     = "there"
	ImportRefused   = "refused"
)

// ImportThing is one thing of a package and what the import does with
// it: makes it new, leaves it unchanged, gives it a new version, makes a
// numbered copy of it under As, finds it there (a thing of another app
// the package needs), or refuses it, with the findings. A thing an
// earlier import of the app made a numbered copy of is that copy again:
// As names it, and the import leaves it unchanged or gives it a new
// version.
type ImportThing struct {
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	As      string `json:"as,omitempty"`
	Status  string `json:"status"`
	Version int    `json:"version,omitempty"`
	// Count is, for the documents of a class, the rows of a table or the
	// files of a package with data, how many there are.
	Count int `json:"count,omitempty"`
	// Replaces is the version a new version replaces: its number, who
	// defined it and when.
	Replaces *ImportReplaced    `json:"replaces,omitempty"`
	Refusals []model.Diagnostic `json:"refusals,omitempty"`
	// What follows is of an import between a server and its sandbox alone
	// (ADR-0137, items 16 to 19). Title is the title of a document, whose
	// name is Class:id, and App the app a thing belongs to.
	Title string `json:"title,omitempty"`
	App   string `json:"app,omitempty"`
	// Brings is the version the line brings, where it comes from: its
	// number there, who made it and when.
	Brings *ImportReplaced `json:"brings,omitempty"`
	// Both says that both sides changed the thing since they last held the
	// same: such a line goes only when the caller takes it by name.
	Both bool `json:"both,omitempty"`
	// Rows counts the rows of a table the line brings.
	Rows *ImportedRows `json:"rows,omitempty"`
	// Taken says that the line goes, or went, and Take is how a caller
	// names it.
	Taken bool   `json:"taken,omitempty"`
	Take  string `json:"take,omitempty"`
	def   []byte
}

// ImportReplaced is the version a new version replaces.
type ImportReplaced struct {
	Version int    `json:"version,omitempty"`
	By      string `json:"by,omitempty"`
	At      int64  `json:"at,omitempty"`
}

// ImportGroup is a group a package names, and whether the import makes
// it or finds it.
type ImportGroup struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// The kinds of things a package holds.
const (
	thingApp    = "app"
	thingTable  = "table"
	thingAction = "action"
	thingClass  = "class"
)

// ExportApp writes the package of an app to w (ADR-0108, item 7):
// without data a designer's; WithData, a content administrator's who
// gives a reason, with the documents, the rows and the files (item 4). A
// thing of the app that names a schema of the database's own is refused:
// schemas come with a later step.
func (s *Store) ExportApp(ctx context.Context, w io.Writer, app string, opts ...Option) error {
	if o := apply(opts); o.data {
		return s.exportWithData(ctx, w, app, opts)
	}
	o, e := s.worker(ctx, workDesign, opts)
	if e != nil {
		return e
	}
	pkg, err := s.packageOf(app, o.principal)
	if err != nil {
		return err
	}
	if pkg.Design, err = s.recordsOf(ctx, pkg.App); err != nil {
		return err
	}
	return writePackage(w, pkg, nil)
}

// packageOf describes the app's package as the database holds it now.
func (s *Store) packageOf(name string, by Principal) (*AppPackage, error) {
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	a, ok := s.apps[strings.ToUpper(name)]
	if !ok {
		return nil, hintf(CodeUnknownApp, "app", "unknown app "+strconv.Quote(name), "list_apps answers the apps this database has")
	}
	pkg := &AppPackage{Format: PackageFormat, App: a.Name, Made: PackageMade{At: s.now().UTC().Format(time.RFC3339), By: by.ID}}
	pkg.Definitions.App = withoutVersion(a.json)
	held := map[string]bool{}
	var texts [][]byte
	for _, tn := range s.tableOrder {
		t := s.tables[strings.ToUpper(tn)]
		if t == nil || t.system || !strings.EqualFold(t.def.App, a.Name) {
			continue
		}
		def := withoutVersion(t.json)
		pkg.Definitions.Tables = append(pkg.Definitions.Tables, def)
		held[strings.ToUpper(t.def.Name)] = true
		texts = append(texts, def)
	}
	var classes []*class
	for _, cn := range s.order {
		c := s.classes[strings.ToUpper(cn)]
		// A class the engine brings is in every database already
		// (ADR-0114, item 1): no package carries it.
		if c == nil || !strings.EqualFold(c.cls.App, a.Name) || c.brought {
			continue
		}
		classes = append(classes, c)
		held[strings.ToUpper(c.cls.Name)] = true
	}
	actions := map[string]bool{}
	needs := map[string]PackageNeed{}
	need := func(kind, n string) {
		if n == "" || held[strings.ToUpper(n)] {
			return
		}
		if _, isClass := s.classes[strings.ToUpper(n)]; isClass {
			kind = thingClass
		} else if _, isTable := s.tables[strings.ToUpper(n)]; isTable {
			kind = thingTable
		}
		needs[strings.ToUpper(n)] = PackageNeed{Kind: kind, Name: n}
	}
	for _, c := range classes {
		def := withoutVersion(c.json)
		pkg.Definitions.Classes = append(pkg.Definitions.Classes, def)
		texts = append(texts, def)
		for src := range c.sources {
			if c, ok := s.classes[src]; ok {
				need(thingClass, c.cls.Name)
			} else if t, ok := s.tables[src]; ok && !t.system {
				need(thingTable, t.def.Name)
			}
		}
		for _, r := range c.cls.Rules {
			for _, act := range r.Actions {
				if act.Call {
					if def, ok := s.actions[strings.ToUpper(act.Name)]; ok && !actions[strings.ToUpper(act.Name)] && !model.EngineAction(act.Name) && act.Name != model.ActionHTTPCall && !tells(act.Name) {
						actions[strings.ToUpper(act.Name)] = true
						pkg.Definitions.Actions = append(pkg.Definitions.Actions, withoutVersion(def.json))
					}
					continue
				}
				if act.Target != "" {
					if _, isTable := s.tables[strings.ToUpper(act.Target)]; isTable {
						need(thingTable, act.Target)
					} else {
						need(thingClass, act.Target)
					}
				}
			}
		}
	}
	for _, n := range sortedKeys(needs) {
		pkg.Needs = append(pkg.Needs, needs[n])
	}
	// A schema of the database's own is not in a package yet.
	predefined := map[string]bool{}
	for _, n := range model.VocabularyNames() {
		predefined[n] = true
	}
	for _, n := range s.schemas.Names() {
		if predefined[n] {
			continue
		}
		marked := []byte(`"schema":"` + n + `"`)
		for _, text := range texts {
			if bytes.Contains(text, marked) {
				return nil, hintf(CodeNotSupported, "app", "the app "+a.Name+" names the schema "+n+", and a package does not carry a schema yet",
					"schemas come with a later step of ADR-0108; until then define the schema in the other database first")
			}
		}
	}
	// The groups its formulas name, by name and description, and those
	// the app lets make a free class (ADR-0142), written as a list or in
	// a condition.
	named := map[string]bool{}
	for _, text := range append(texts, a.json) {
		for _, m := range ingroupLiteral.FindAllSubmatch(text, -1) {
			named[string(m[1])] = true
		}
	}
	if cl := a.Def.Classes; cl != nil && cl.Who != nil {
		for _, g := range cl.Who.Groups {
			named[g] = true
		}
	}
	system := map[string]bool{GroupAdministrators: true, GroupDesigners: true, GroupContentAdministrators: true, GroupAnalysts: true, GroupEveryone: true}
	for _, g := range sortedKeys(named) {
		if system[g] {
			continue
		}
		pg := PackageGroup{Name: g}
		if s.people.on {
			s.people.mu.RLock()
			if held := s.people.groups[g]; held != nil {
				pg.Label, pg.Description = held.Label, held.Description
			}
			s.people.mu.RUnlock()
		}
		pkg.Groups = append(pkg.Groups, pg)
	}
	if pkg.Groups == nil {
		pkg.Groups = []PackageGroup{}
	}
	return pkg, nil
}

// ingroupLiteral finds a group a formula names by a text literal, as the
// JSON of a definition writes it: INGROUP(\"finance\").
var ingroupLiteral = regexp.MustCompile(`(?i)INGROUP\(\s*\\"([^"\\]+)\\"\s*\)`)

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// writePackage writes a package: one zip archive, its description in it.
func writePackage(w io.Writer, pkg *AppPackage, file func(hash string) (io.ReadCloser, error)) error {
	// A definition is written as it is stored: a formula's & and > stay
	// as they are, where the encoder's habit for web pages would write
	// \u0026 and \u003e.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(pkg); err != nil {
		return &Error{Code: CodeStorage, Message: "write the package: " + err.Error()}
	}
	text := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	z := zip.NewWriter(w)
	f, err := z.Create(PackageEntry)
	if err != nil {
		return &Error{Code: CodeStorage, Message: "write the package: " + err.Error()}
	}
	if _, err := f.Write(append(text, '\n')); err != nil {
		return &Error{Code: CodeStorage, Message: "write the package: " + err.Error()}
	}
	// The bytes of each file, once for each hash, stored as they are: a
	// file is most often compressed already.
	for _, pf := range pkg.Files {
		from, err := file(pf.Hash)
		if err != nil {
			return err
		}
		to, err := z.CreateHeader(&zip.FileHeader{Name: packageFiles + pf.Hash, Method: zip.Store})
		if err == nil {
			_, err = io.Copy(to, from)
		}
		from.Close()
		if err != nil {
			return &Error{Code: CodeStorage, Message: "write the file " + pf.Hash + " into the package: " + err.Error()}
		}
	}
	if err := z.Close(); err != nil {
		return &Error{Code: CodeStorage, Message: "write the package: " + err.Error()}
	}
	return nil
}

// ReadPackage reads the description of a package, and refuses what is no
// package this engine takes.
func ReadPackage(raw []byte) (*AppPackage, error) {
	pkg, _, err := openPackage(raw)
	return pkg, err
}

// openPackage reads a package: its description, and the archive whose
// entries hold the bytes of its files, each of which the description
// names.
func openPackage(raw []byte) (*AppPackage, *zip.Reader, error) {
	notOne := func(why string) error {
		return hintf(CodeBadValue, "package", "this is no package of an app: "+why, "a package is the file export_app made, a zip archive with "+PackageEntry+" in it")
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, nil, notOne(err.Error())
	}
	var entry *zip.File
	files := map[string]bool{}
	for _, f := range z.File {
		if f.Name == PackageEntry {
			entry = f
		} else if hash, ok := strings.CutPrefix(f.Name, packageFiles); ok {
			files[hash] = true
		}
	}
	if entry == nil {
		return nil, nil, notOne("it holds no " + PackageEntry)
	}
	r, err := entry.Open()
	if err != nil {
		return nil, nil, notOne(err.Error())
	}
	defer r.Close()
	text, err := io.ReadAll(io.LimitReader(r, maxPackageJSON+1))
	if err != nil {
		return nil, nil, notOne(err.Error())
	}
	if len(text) > maxPackageJSON {
		return nil, nil, notOne(PackageEntry + " is larger than the engine reads")
	}
	var head struct {
		Format int `json:"format"`
	}
	if err := json.Unmarshal(text, &head); err != nil {
		return nil, nil, notOne(err.Error())
	}
	if head.Format != PackageFormat {
		return nil, nil, hintf(CodeBadValue, "package", "the package is of format "+strconv.Itoa(head.Format)+", and this engine reads format "+strconv.Itoa(PackageFormat), "make the package again with this engine, or import it with the engine that made it")
	}
	pkg := &AppPackage{}
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(pkg); err != nil {
		return nil, nil, notOne(err.Error())
	}
	if len(pkg.Definitions.App) == 0 || pkg.App == "" {
		return nil, nil, notOne("it names no app")
	}
	if !pkg.Data && (len(pkg.Documents) > 0 || len(pkg.Rows) > 0 || len(pkg.Files) > 0) {
		return nil, nil, notOne("it holds documents, rows or files and says it holds no data")
	}
	for _, f := range pkg.Files {
		if !files[f.Hash] {
			return nil, nil, notOne("it names the file " + f.Hash + " and holds no bytes of it")
		}
	}
	return pkg, z, nil
}

// PreviewImport answers what an import of the package would do, and
// writes nothing (ADR-0108, item 10). It is a designer's.
func (s *Store) PreviewImport(ctx context.Context, raw []byte, opts ...Option) (*ImportPreview, error) {
	o, e := s.worker(ctx, workDesign, opts)
	if e != nil {
		return nil, e
	}
	pkg, err := ReadPackage(raw)
	if err != nil {
		return nil, err
	}
	if o.data {
		if e := allowsData(o.principal, pkg); e != nil {
			return nil, e
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errf(CodeClosed, "", "the store is closed")
	}
	s.cmu.Lock()
	defer s.cmu.Unlock()
	return s.planImport(ctx, pkg, o)
}

// ImportApp imports a package without data (ADR-0108): it plans the
// import as PreviewImport does and, when nothing is refused, makes each
// thing as planned in one transaction (item 11), holding the database's
// definitions from the plan to the commit, so that nothing comes
// between. A plan that refuses anything writes nothing, and a failure of
// the storage at any write takes every write back. It answers what it
// did. It is a designer's.
func (s *Store) ImportApp(ctx context.Context, raw []byte, opts ...Option) (*ImportPreview, error) {
	o, e := s.worker(ctx, workDesign, opts)
	if e != nil {
		return nil, e
	}
	pkg, z, err := openPackage(raw)
	if err != nil {
		return nil, err
	}
	if o.data {
		if e := allowsData(o.principal, pkg); e != nil {
			return nil, e
		}
		// The bytes of the files come first, under their hashes, before
		// anything is planned or written (item 11): the blob store takes
		// the writer's lock of its own.
		if err := s.putFiles(ctx, z, pkg); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errf(CodeClosed, "", "the store is closed")
	}
	s.cmu.Lock()
	defer s.cmu.Unlock()
	plan, err := s.planImport(ctx, pkg, o)
	if err != nil {
		return nil, err
	}
	if plan.Refused {
		return plan, plan.refusal()
	}
	// Everything in one transaction (ADR-0108, item 11): the app, its
	// tables, its actions, its classes and its groups are committed
	// together, or none of them is, and the store takes them as its own
	// only once they are.
	tx := newInOne()
	if err := s.beginWriter(ctx, "BEGIN IMMEDIATE"); err != nil {
		return plan, storageErr("begin the import; nothing was written", err)
	}
	undo := func(err error) (*ImportPreview, error) { return plan, s.takeBack(err) }
	for _, t := range plan.Things {
		if t.Kind != thingApp || (t.Status != ImportNew && t.Status != ImportVersion) {
			continue
		}
		if _, err := s.defineAppIn(ctx, t.def, o.principal, tx); err != nil {
			return undo(err)
		}
	}
	for _, t := range plan.Things {
		if t.Kind != thingTable || !writes(t.Status) {
			continue
		}
		if _, err := s.defineTableIn(ctx, t.def, o, nil, false, tx); err != nil {
			return undo(err)
		}
	}
	for _, t := range plan.Things {
		if t.Kind != thingAction || !writes(t.Status) {
			continue
		}
		if _, err := s.defineActionIn(ctx, t.def, o.principal, tx); err != nil {
			return undo(err)
		}
	}
	var classes [][]byte
	for _, t := range plan.Things {
		if t.Kind == thingClass && writes(t.Status) {
			classes = append(classes, t.def)
		}
	}
	if len(classes) > 0 {
		if _, err := s.defineClassesIn(ctx, classes, true, o.principal, tx); err != nil {
			return undo(err)
		}
	}
	for _, g := range plan.Groups {
		if g.Status != ImportNew {
			continue
		}
		for _, pg := range pkg.Groups {
			if pg.Name == g.Name {
				if err := s.makeGroupIn(ctx, pg, o.principal, tx); err != nil {
					return undo(err)
				}
			}
		}
	}
	// Every version it defined says the package it came in (ADR-0120).
	if err := recordImported(ctx, s.writer, tx, pkg, packageHash(raw)); err != nil {
		return undo(err)
	}
	if o.data {
		if err := s.importData(ctx, pkg, plan, o, tx, "the package "+packageHash(raw)); err != nil {
			return undo(err)
		}
	}
	// The app's design records come after its definitions, in the same
	// commit (ADR-0114, items 14 and 15).
	if err := s.importDesign(ctx, pkg, plan, o, packageHash(raw)); err != nil {
		return undo(err)
	}
	if err := s.endTransaction(ctx); err != nil {
		return undo(storageErr("commit", err))
	}
	// Committed: each thing is the store's, in the order it was written.
	for _, adopt := range tx.after {
		if err := adopt(ctx); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// refusal is the refusal of an import whose plan refuses something: the
// first of what it refuses. Of an import from a sandbox or a server that
// is a line the caller took: one that is refused and stays refuses
// nothing.
func (p *ImportPreview) refusal() *Error {
	for _, t := range p.Things {
		if t.Status == ImportRefused && len(t.Refusals) > 0 && (p.From == "" || t.Taken) {
			d := t.Refusals[0]
			return &Error{Code: CodeNotAllowed, Variable: t.Name, Path: d.Path,
				Message: "the import is refused, and nothing was written: the " + t.Kind + " " + t.Name + ": " + d.Message,
				Hint:    "preview_import lists every refusal"}
		}
	}
	return &Error{Code: CodeNotAllowed, Message: "the import is refused, and nothing was written", Hint: "preview_import lists every refusal"}
}

// takeBack takes the one transaction of an import back, and says what
// failed as one refusal, with its code: a check that read the storage
// answers its findings.
func (s *Store) takeBack(err error) error {
	_ = s.rollbackWriter()
	s.wakeAt = 0
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Code: CodeStorage, Message: err.Error()}
		var diags model.Diagnostics
		if errors.As(err, &diags) && len(diags) > 0 {
			e.Code, e.Path = diags[0].Code, diags[0].Path
		}
	}
	e.Message += "; the import was taken back, and nothing was written"
	return e
}

// inOne is the one transaction an import of an app writes everything in
// (ADR-0108, item 11). Each definition writes into it, and what it makes
// of the store's memory waits in after until the transaction is
// committed, so that a failure anywhere before leaves the database, and
// the store, as they were. A definition written later in it reads what
// was written before as the database's: its apps, tables and actions.
type inOne struct {
	after      []func(context.Context) error
	apps       map[string]bool
	tables     map[string]*table
	tableOrder []string
	actions    map[string]*model.ActionSpec
	// classes are the classes the transaction defined, or gave a new
	// version, as the store will hold them: an import with data writes
	// their documents.
	classes map[string]*class
	// schemas are the schemas as the transaction leaves them, nil while it
	// has defined none.
	schemas *model.SchemaSet
	// defined are the versions the transaction wrote into the log of
	// definitions: an import says of each the package it came in
	// (ADR-0120).
	defined []definedIn
}

func newInOne() *inOne {
	return &inOne{apps: map[string]bool{}, tables: map[string]*table{}, actions: map[string]*model.ActionSpec{}, classes: map[string]*class{}}
}

// definedIn names a line of the log of definitions a transaction wrote.
type definedIn struct {
	what, name string
	version    int
}

// wrote keeps a version the transaction defined; a definition outside
// one keeps nothing.
func (tx *inOne) wrote(what, name string, version int) {
	if tx != nil {
		tx.defined = append(tx.defined, definedIn{what, name, version})
	}
}

// envIn is the store's env with what tx wrote laid over it; the store's
// own when tx is nil. The tables are those the store will hold once tx is
// committed, so that a class compiled against them is the class it keeps.
func (s *Store) envIn(tx *inOne) model.Env {
	env := s.env()
	if tx == nil {
		return env
	}
	set := formula.NewSourceSet()
	for _, name := range s.tableOrder {
		key := strings.ToUpper(name)
		if t, ok := tx.tables[key]; ok {
			set.Add(t.src)
		} else if t, ok := s.tables[key]; ok {
			set.Add(t.src)
		}
	}
	for _, key := range tx.tableOrder {
		if _, had := s.tables[key]; !had {
			set.Add(tx.tables[key].src)
		}
	}
	env.Sources = set
	known, apps := env.Actions, env.Apps
	env.Actions = func(name string) (*model.ActionSpec, bool) {
		if spec, ok := tx.actions[strings.ToUpper(name)]; ok {
			return spec, true
		}
		return known(name)
	}
	env.Apps = func(name string) bool { return tx.apps[strings.ToUpper(name)] || apps(name) }
	if tx.schemas != nil {
		env.Schemas = tx.schemas
	}
	stored := env.Classes
	env.Classes = func(name string) (*model.Class, bool) {
		if c, ok := tx.classes[strings.ToUpper(name)]; ok {
			return c.cls, true
		}
		return stored(name)
	}
	return env
}

// writes says whether the import writes a thing of that status.
func writes(status string) bool {
	return status == ImportNew || status == ImportVersion || status == ImportCopy
}

// makeGroupIn makes a group a package names, with nobody in it, in the
// import's one transaction; the store holds it once that is committed.
// The caller holds mu.
func (s *Store) makeGroupIn(ctx context.Context, g PackageGroup, by Principal, tx *inOne) error {
	if e := checkGroupName(g.Name); e != nil {
		return e
	}
	made := &Group{Name: g.Name, Label: g.Label, Description: g.Description}
	w := s.writer
	now := s.now().Unix()
	made.CreatedAt, made.CreatedBy = now, by.ID
	if _, err := w.ExecContext(ctx, "INSERT INTO fado_groups (name, label, description, created_at, created_by, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
		made.Name, made.Label, made.Description, now, made.CreatedBy, now); err != nil {
		return storageErr("store the group", err)
	}
	if err := recordGroupChange(ctx, w, made.Name, UserCreated, by, now, made); err != nil {
		return err
	}
	tx.after = append(tx.after, func(context.Context) error {
		s.people.mu.Lock()
		s.people.groups[made.Name] = made
		s.people.mu.Unlock()
		return nil
	})
	return nil
}

// planImport decides, thing by thing, what an import of the package does,
// and checks each thing it would write against the database with the
// package's things laid over it. The caller holds mu and cmu.
func (s *Store) planImport(ctx context.Context, pkg *AppPackage, o options) (*ImportPreview, error) {
	plan := &ImportPreview{App: pkg.App, Things: []ImportThing{}, Groups: []ImportGroup{}}
	appKey := strings.ToUpper(pkg.App)
	ownApp := func(app string) bool { return strings.EqualFold(app, pkg.App) }
	// The names the package holds, so that a numbered copy takes a name
	// neither the database nor the package has.
	taken := map[string]bool{}
	for k := range s.classes {
		taken[k] = true
	}
	for k := range s.tables {
		taken[k] = true
	}
	for k := range s.actions {
		taken[k] = true
	}
	type held struct {
		kind string
		name string
		def  []byte
	}
	var things []held
	// The names the package holds itself: a numbered copy an earlier
	// import made is never one of them.
	inPackage := map[string]bool{}
	add := func(kind string, defs []json.RawMessage) error {
		for _, d := range defs {
			name := nameOf(d)
			if name == "" {
				return hintf(CodeBadValue, "package", "a "+kind+" of the package has no name", "")
			}
			taken[strings.ToUpper(name)] = true
			inPackage[strings.ToUpper(name)] = true
			things = append(things, held{kind: kind, name: name, def: withoutVersion(d)})
		}
		return nil
	}
	if err := add(thingTable, pkg.Definitions.Tables); err != nil {
		return nil, err
	}
	if err := add(thingAction, pkg.Definitions.Actions); err != nil {
		return nil, err
	}
	if err := add(thingClass, pkg.Definitions.Classes); err != nil {
		return nil, err
	}
	// The app itself.
	appDef := withoutVersion(pkg.Definitions.App)
	appThing := ImportThing{Kind: thingApp, Name: pkg.App, def: appDef}
	if def, diags := model.ParseApp(appDef); len(diags) > 0 {
		appThing.Status, appThing.Refusals = ImportRefused, diags
	} else if !strings.EqualFold(def.Name, pkg.App) {
		appThing.Status = ImportRefused
		appThing.Refusals = model.Diagnostics{{Code: model.CodeBadValue, Path: "/name", Pos: -1, Message: "the package names the app " + pkg.App + ", and its definition " + def.Name}}
	} else if old, ok := s.apps[appKey]; !ok {
		appThing.Status, appThing.Version = ImportNew, 1
	} else if sameMeaning(old.json, appDef) {
		appThing.Status, appThing.Version = ImportUnchanged, old.Version
	} else {
		appThing.Status, appThing.Version = ImportVersion, old.Version+1
		appThing.Replaces = s.replaced(DefinitionApp, old.Name, old.Version)
	}
	plan.Things = append(plan.Things, appThing)

	// What becomes of each name: the same thing of the app, a thing of
	// another app (a numbered copy, or the copy an earlier import of the
	// app made), or nothing yet (new). What the database holds for the
	// app, the thing itself or its copy (holds), is compared with the
	// package's only once the package's definitions say the names of the
	// copies: before, a class that reads a copy never read the same.
	renames := map[string]string{}
	statuses := make([]ImportThing, len(things))
	holds := make([]string, len(things))
	for i, h := range things {
		t := ImportThing{Kind: h.kind, Name: h.name}
		key := strings.ToUpper(h.name)
		switch h.kind {
		case thingTable:
			old, isTable := s.tables[key]
			_, isClass := s.classes[key]
			switch {
			case isTable && !old.system && ownApp(old.def.App):
				holds[i] = old.def.Name
			case isTable || isClass:
				t.Status = ImportCopy
			default:
				t.Status, t.Version = ImportNew, 1
			}
		case thingClass:
			old, isClass := s.classes[key]
			_, isTable := s.tables[key]
			switch {
			case isClass && ownApp(old.cls.App):
				holds[i] = old.cls.Name
			case isClass || isTable:
				t.Status = ImportCopy
			default:
				t.Status, t.Version = ImportNew, 1
			}
		case thingAction:
			old, ok := s.actions[key]
			switch {
			case !ok:
				t.Status, t.Version = ImportNew, 1
			case sameMeaning(old.json, h.def):
				t.Status, t.Version = ImportUnchanged, old.spec.Version
			case s.onlyTheAppCalls(old.spec.Name, pkg.App):
				holds[i] = old.spec.Name
			default:
				t.Status = ImportCopy
			}
		}
		if t.Status == ImportCopy {
			// Imported again: the copy the app has is the package's
			// thing (item 12), and a new copy is made only where it has
			// none.
			if As := s.copyOf(h.kind, h.name, pkg.App, inPackage); As != "" {
				t.As, holds[i] = As, As
			} else {
				t.As = freeName(h.name, taken)
				taken[strings.ToUpper(t.As)] = true
				t.Version = 1
			}
			renames[strings.ToUpper(h.name)] = t.As
		}
		statuses[i] = t
	}
	// Every definition says the names of the copies.
	for i := range things {
		def, err := renameIn(things[i].def, renames)
		if err != nil {
			return nil, hintf(CodeBadValue, "package", "a "+things[i].kind+" of the package does not read: "+err.Error(), "")
		}
		statuses[i].def = def
		if holds[i] != "" {
			s.settle(&statuses[i], holds[i])
		}
	}
	// A thing of another app the package names and does not hold.
	for _, n := range pkg.Needs {
		t := ImportThing{Kind: n.Kind, Name: n.Name, Status: ImportThere}
		_, isClass := s.classes[strings.ToUpper(n.Name)]
		_, isTable := s.tables[strings.ToUpper(n.Name)]
		if (n.Kind == thingTable && !isTable) || (n.Kind != thingTable && !isClass) {
			code := model.CodeUnknownClass
			if n.Kind == thingTable {
				code = model.CodeUnknownTable
			}
			t.Status = ImportRefused
			t.Refusals = model.Diagnostics{{Code: code, Pos: -1, Message: "the package names the " + n.Kind + " " + n.Name + " of another app and does not hold it, and this database has none",
				Hint: "define it here first, or export the app with it"}}
		}
		plan.Things = append(plan.Things, t)
	}

	// The checks, against the database with the package's things laid
	// over it.
	apps := func(name string) bool {
		_, ok := s.apps[strings.ToUpper(name)]
		return ok || ownApp(name)
	}
	laid := make([]*ImportThing, len(statuses))
	for i := range statuses {
		laid[i] = &statuses[i]
	}
	s.layOver(ctx, laid, o, apps, s.schemas)
	plan.Things = append(plan.Things[:1], append(statuses, plan.Things[1:]...)...)

	// The groups, by name.
	for _, g := range pkg.Groups {
		status := ImportNew
		if !s.people.on {
			status = ImportThere
		} else {
			s.people.mu.RLock()
			if s.people.groups[g.Name] != nil {
				status = ImportThere
			}
			s.people.mu.RUnlock()
			if status == ImportNew {
				if e := checkGroupName(g.Name); e != nil {
					status = ImportRefused
				}
			}
		}
		plan.Groups = append(plan.Groups, ImportGroup{Name: g.Name, Status: status})
	}
	if o.data {
		if err := s.planData(ctx, pkg, plan); err != nil {
			return nil, err
		}
	}
	// The app's design records, after everything else (ADR-0114, item 14).
	if err := s.planDesign(ctx, pkg, plan); err != nil {
		return nil, err
	}
	for _, t := range plan.Things {
		if t.Status == ImportRefused {
			plan.Refused = true
		}
	}
	for _, g := range plan.Groups {
		if g.Status == ImportRefused {
			plan.Refused = true
		}
	}
	return plan, nil
}

// laidOver is the database with the things of an import laid over it, as
// the checks of the import see it before anything is written.
type laidOver struct {
	env model.Env
	// tables and classes are those the import writes, by their names in
	// upper case. The classes are there once every one of them compiles.
	tables  map[string]*model.Table
	classes map[string]*pending
}

// layOver checks the tables, the actions and the classes an import would
// write, each against the database with the others laid over it, and
// marks one that is refused so, with why. apps says which apps there will
// be, and schemas which schemas. The caller holds mu and cmu.
func (s *Store) layOver(ctx context.Context, things []*ImportThing, o options, apps func(string) bool, schemas *model.SchemaSet) *laidOver {
	over := &laidOver{tables: map[string]*model.Table{}, classes: map[string]*pending{}}
	sources := formula.NewSourceSet()
	laid := map[string]*formula.Source{}
	for _, t := range things {
		if t.Kind != thingTable || !writes(t.Status) {
			continue
		}
		def, err := s.defineTableLocked(ctx, t.def, o, apps, true)
		if err != nil {
			t.Status, t.Refusals = ImportRefused, findings(err)
			continue
		}
		over.tables[strings.ToUpper(def.Name)] = def
		laid[strings.ToUpper(def.Name)] = def.Source()
	}
	for _, name := range s.tableOrder {
		key := strings.ToUpper(name)
		if src, ok := laid[key]; ok {
			sources.Add(src)
			delete(laid, key)
		} else if t, ok := s.tables[key]; ok {
			sources.Add(t.src)
		}
	}
	for _, key := range sortedKeys(laid) {
		sources.Add(laid[key])
	}
	specs := map[string]*model.ActionSpec{}
	for _, t := range things {
		if t.Kind != thingAction || !writes(t.Status) {
			continue
		}
		spec, diags, _ := s.compileAction(t.def)
		if len(diags) > 0 {
			t.Status, t.Refusals = ImportRefused, diags
			continue
		}
		specs[strings.ToUpper(spec.Name)] = spec
	}
	env := s.env()
	env.Sources, env.Apps, env.Schemas = sources, apps, schemas
	known := env.Actions
	env.Actions = func(name string) (*model.ActionSpec, bool) {
		if spec, ok := specs[strings.ToUpper(name)]; ok {
			return spec, true
		}
		return known(name)
	}
	over.env = env
	var datas [][]byte
	var at []*ImportThing
	for _, t := range things {
		if t.Kind == thingClass && writes(t.Status) {
			datas = append(datas, t.def)
			at = append(at, t)
		}
	}
	if len(datas) == 0 {
		return over
	}
	ps, diags := s.compileClassesIn(ctx, datas, true, env)
	for _, d := range diags {
		n, rest := splitIndex(d.Path)
		if n < 0 || n >= len(at) {
			continue
		}
		d.Path = rest
		at[n].Status = ImportRefused
		at[n].Refusals = append(at[n].Refusals, d)
	}
	if len(diags) == 0 {
		for _, p := range ps {
			over.classes[strings.ToUpper(p.cls.Name)] = p
		}
		stored := env.Classes
		over.env.Classes = func(name string) (*model.Class, bool) {
			if p, ok := over.classes[strings.ToUpper(name)]; ok {
				return p.cls, true
			}
			return stored(name)
		}
	}
	return over
}

// onlyTheAppCalls says whether every class of the database whose rules
// call the action belongs to the app, so that a new version of the action
// is the app's to give.
func (s *Store) onlyTheAppCalls(action, app string) bool {
	for _, c := range s.classes {
		for _, r := range c.cls.Rules {
			for _, act := range r.Actions {
				if act.Call && strings.EqualFold(act.Name, action) && !strings.EqualFold(c.cls.App, app) {
					return false
				}
			}
		}
	}
	return true
}

// copyOf is the numbered copy of a thing of the package that an earlier
// import of the app made, when the name is another app's here: the
// lowest-numbered name_2, name_3 … of the same kind that is the app's, a
// table or a class of the app, or an action the app's classes call and
// no other's do. None is "". A name the package holds itself is no copy.
func (s *Store) copyOf(kind, name, app string, inPackage map[string]bool) string {
	prefix := strings.ToUpper(name) + "_"
	best, found := 0, ""
	consider := func(key, as string, ours bool) {
		n, ok := copyNumber(key, prefix)
		if !ok || !ours || inPackage[key] || (best != 0 && n >= best) {
			return
		}
		best, found = n, as
	}
	switch kind {
	case thingTable:
		for key, t := range s.tables {
			consider(key, t.def.Name, !t.system && strings.EqualFold(t.def.App, app))
		}
	case thingClass:
		for key, c := range s.classes {
			consider(key, c.cls.Name, strings.EqualFold(c.cls.App, app))
		}
	case thingAction:
		for key, a := range s.actions {
			consider(key, a.spec.Name, s.theAppCalls(a.spec.Name, app) && s.onlyTheAppCalls(a.spec.Name, app))
		}
	}
	return found
}

// copyNumber reads the number of a numbered copy's name, NAME_3 of the
// prefix NAME_: 2 or more, written without a leading zero.
func copyNumber(key, prefix string) (int, bool) {
	digits, ok := strings.CutPrefix(key, prefix)
	if !ok || digits == "" || digits[0] == '0' {
		return 0, false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(digits)
	return n, err == nil && n >= 2
}

// theAppCalls says whether a class of the app calls the action.
func (s *Store) theAppCalls(action, app string) bool {
	for _, c := range s.classes {
		if !strings.EqualFold(c.cls.App, app) {
			continue
		}
		for _, r := range c.cls.Rules {
			for _, act := range r.Actions {
				if act.Call && strings.EqualFold(act.Name, action) {
					return true
				}
			}
		}
	}
	return false
}

// settle says what an import does with a thing the database holds for
// the app, the thing of the package's name or the numbered copy an
// earlier import made of it, now that the package's definition says the
// names of the copies: leaves it unchanged, or gives it a new version.
func (s *Store) settle(t *ImportThing, as string) {
	key := strings.ToUpper(as)
	var held []byte
	var name, what string
	var version int
	switch t.Kind {
	case thingTable:
		old := s.tables[key]
		held, name, version, what = old.json, old.def.Name, old.def.Version, DefinitionTable
	case thingClass:
		old := s.classes[key]
		held, name, version, what = old.json, old.cls.Name, old.cls.Version, DefinitionClass
	case thingAction:
		old := s.actions[key]
		held, name, version, what = old.json, old.spec.Name, old.spec.Version, DefinitionAction
	}
	if sameMeaning(held, t.def) {
		t.Status, t.Version = ImportUnchanged, version
		return
	}
	t.Status, t.Version, t.Replaces = ImportVersion, version+1, s.replaced(what, name, version)
}

// replaced says which version a new version replaces, and who defined it
// and when, as the definitions keep it.
func (s *Store) replaced(what, name string, version int) *ImportReplaced {
	r := &ImportReplaced{Version: version}
	var by sql.NullString
	var at sql.NullInt64
	_ = s.writer.QueryRowContext(context.Background(), "SELECT defined_by, defined_at FROM definitions WHERE what = ? AND name = ? AND version = ?", what, name, version).Scan(&by, &at)
	r.By, r.At = by.String, at.Int64
	return r
}

// findings are the findings of a refused definition.
func findings(err error) model.Diagnostics {
	var diags model.Diagnostics
	if errors.As(err, &diags) {
		return diags
	}
	var e *Error
	if errors.As(err, &e) {
		return model.Diagnostics{{Code: e.Code, Path: e.Path, Pos: -1, Message: e.Message, Hint: e.Hint}}
	}
	return model.Diagnostics{{Code: CodeStorage, Pos: -1, Message: err.Error()}}
}

// splitIndex reads the index a definition of a call of several has at the
// head of a finding's path, "/2/variables/x", and the rest of the path.
func splitIndex(path string) (int, string) {
	rest := strings.TrimPrefix(path, "/")
	head, tail, _ := strings.Cut(rest, "/")
	n, err := strconv.Atoi(head)
	if err != nil {
		return -1, path
	}
	if tail == "" {
		return n, ""
	}
	return n, "/" + tail
}

// freeName is the first name of a numbered copy no thing has: Expense_2,
// Expense_3; an action keeps its namespace, books.post_2.
func freeName(name string, taken map[string]bool) string {
	for n := 2; ; n++ {
		candidate := name + "_" + strconv.Itoa(n)
		if !taken[strings.ToUpper(candidate)] {
			return candidate
		}
	}
}

// nameOf reads the name of a definition.
func nameOf(def []byte) string {
	var head struct {
		Name string `json:"name"`
	}
	_ = json.Unmarshal(def, &head)
	return head.Name
}

// compactOr is the compact form of a definition, or the definition as it
// is when it does not read.
func compactOr(def []byte) []byte {
	c, err := compactJSON(def)
	if err != nil {
		return def
	}
	return c
}

// sameMeaning says whether two definitions say the same, whatever their
// form: the order of their members, the spaces between them, how a text
// is escaped, \u0026 or &, and the version they carry. A thing whose
// definition in a package says what the database's says is unchanged,
// and an import gives it no new version (ADR-0108, item 12).
func sameMeaning(a, b []byte) bool {
	ca, oka := canonical(withoutVersion(a))
	cb, okb := canonical(withoutVersion(b))
	if !oka || !okb {
		return bytes.Equal(withoutVersion(a), withoutVersion(b))
	}
	return bytes.Equal(ca, cb)
}

// canonical writes a definition in one form: its objects' members in the
// order of their names, no spaces, a text escaped only where JSON must,
// and each number as it was written.
func canonical(def []byte) ([]byte, bool) {
	dec := json.NewDecoder(bytes.NewReader(def))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

// withoutVersion is a definition without its top-level version, compact:
// a package carries a thing and not the number it had where it came from.
func withoutVersion(def []byte) []byte {
	out, err := rewriteJSON(def, nil, func(path []string) bool { return len(path) == 1 && path[0] == "version" })
	if err != nil {
		return compactOr(def)
	}
	return compactOr(out)
}

// The members whose text is no formula and names no class, table or
// action: words for people, names of states and variables, types.
var plainMembers = map[string]bool{
	"label": true, "plural": true, "description": true, "icon": true, "color": true, "help": true,
	"format": true, "unit": true, "placeholder": true, "app": true, "type": true, "schema": true,
	"on": true, "state": true, "from": true, "to": true, "initial": true, "final": true, "list": true,
	"values": true, "variables": true, "as": true, "each": true, "binding": true, "key": true, "indexes": true,
}

// The members that name a class, a table or an action.
var namingMembers = map[string]bool{"class": true, "table": true, "action": true}

// renameIn renames, in a definition, every name a numbered copy changes
// (ADR-0108, item 14): its own name, the members that name a class, a
// table or an action, and the names of a class or a table in its
// formulas. Words for people are not renamed. renames maps an upper-cased
// name to its copy's.
func renameIn(def []byte, renames map[string]string) ([]byte, error) {
	if len(renames) == 0 {
		return def, nil
	}
	return rewriteJSON(def, func(path []string, text string) string {
		key := ""
		if len(path) > 0 {
			key = path[len(path)-1]
		}
		if len(path) == 1 && key == "name" || namingMembers[key] {
			if to, ok := renames[strings.ToUpper(text)]; ok {
				return to
			}
			return text
		}
		if plainMembers[key] {
			return text
		}
		for _, k := range path {
			if k == "labels" || k == "descriptions" || k == "words" {
				return text
			}
		}
		return renameFormula(text, renames)
	}, nil)
}

// renameFormula renames, in a formula, the class or the table a numbered
// copy changes where a formula names one: the first argument of LOOKUP
// and of QUERY. A variable of the same name, in any case, is not
// renamed; a text that is no formula is left as it is.
func renameFormula(src string, renames map[string]string) string {
	toks, err := formula.Lex(src)
	if err != nil {
		return src
	}
	out := src
	for i := len(toks) - 1; i >= 2; i-- {
		t := toks[i]
		if t.Kind != formula.TokIdent || toks[i-1].Kind != formula.TokLParen || toks[i-2].Kind != formula.TokIdent {
			continue
		}
		if fn := strings.ToUpper(toks[i-2].Text); fn != "LOOKUP" && fn != "QUERY" {
			continue
		}
		to, ok := renames[strings.ToUpper(t.Text)]
		if !ok || t.Pos < 0 || t.Pos+len(t.Text) > len(out) || !strings.EqualFold(out[t.Pos:t.Pos+len(t.Text)], t.Text) {
			continue
		}
		out = out[:t.Pos] + to + out[t.Pos+len(t.Text):]
	}
	return out
}

// rewriteJSON writes a JSON document again in the order it was written,
// with each text value given to text (with the path of member names that
// leads to it; an element of a list adds no name), and each member that
// drop names left out. A text that text gives back as it was is written
// as it was written.
func rewriteJSON(raw []byte, text func(path []string, s string) string, drop func(path []string) bool) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var out bytes.Buffer
	type frame struct {
		object, first, wantKey bool
		key                    string
	}
	var stack []frame
	var path []string
	prev := int64(0)
	rawToken := func() []byte {
		off := dec.InputOffset()
		tok := bytes.TrimLeft(raw[prev:off], " \t\r\n,:")
		prev = off
		return tok
	}
	sep := func() {
		if len(stack) == 0 {
			return
		}
		top := &stack[len(stack)-1]
		if !top.object {
			if !top.first {
				out.WriteByte(',')
			}
			top.first = false
		}
	}
	afterValue := func() {
		if len(stack) == 0 {
			return
		}
		top := &stack[len(stack)-1]
		if top.object {
			top.wantKey = true
			path = path[:len(path)-1]
		}
	}
	enc := func(s string) []byte {
		var b bytes.Buffer
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		_ = e.Encode(s)
		return bytes.TrimRight(b.Bytes(), "\n")
	}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		rt := rawToken()
		switch v := tok.(type) {
		case json.Delim:
			switch v {
			case '{', '[':
				sep()
				out.WriteByte(byte(v))
				stack = append(stack, frame{object: v == '{', first: true, wantKey: v == '{'})
			case '}', ']':
				out.WriteByte(byte(v))
				stack = stack[:len(stack)-1]
				afterValue()
			}
			continue
		case string:
			if n := len(stack); n > 0 && stack[n-1].object && stack[n-1].wantKey {
				top := &stack[n-1]
				if drop != nil && drop(append(path, v)) {
					var skip json.RawMessage
					if err := dec.Decode(&skip); err != nil {
						return nil, err
					}
					prev = dec.InputOffset()
					continue
				}
				if !top.first {
					out.WriteByte(',')
				}
				top.first, top.wantKey, top.key = false, false, v
				out.Write(rt)
				out.WriteByte(':')
				path = append(path, v)
				continue
			}
			sep()
			if text != nil {
				if s := text(path, v); s != v {
					out.Write(enc(s))
					afterValue()
					continue
				}
			}
			out.Write(rt)
			afterValue()
		default:
			sep()
			out.Write(rt)
			afterValue()
		}
	}
	return out.Bytes(), nil
}

// PackageFile reads the bytes of a package the caller put with PutBlob,
// by their hash (ADR-0108, item 8): the commands that preview and import
// a package name it by its facts, as a document names a file.
func (s *Store) PackageFile(ctx context.Context, hash string) ([]byte, error) {
	if !blobHash(hash) {
		return nil, hintf(CodeBadValue, "package", "the hash of a package is 64 letters and digits, and here it is "+strconv.Quote(hash), "put the package with POST /v1/blobs, and give the facts it answered")
	}
	rc, size, err := s.blobs.Open(ctx, hash)
	if err != nil {
		if errors.Is(err, ErrNoBlob) {
			return nil, hintf(CodeUnknownBlob, "package", "the blob store does not hold "+hash, "put the package with POST /v1/blobs first")
		}
		return nil, &Error{Code: CodeStorage, Message: "open the package: " + err.Error()}
	}
	defer rc.Close()
	if size > s.maxBlob {
		return nil, errf(CodeBlobTooLarge, "package", "the package is %d bytes, more than the database keeps of a file", size)
	}
	raw, err := io.ReadAll(io.LimitReader(rc, s.maxBlob+1))
	if err != nil {
		return nil, &Error{Code: CodeStorage, Message: "read the package: " + err.Error()}
	}
	return raw, nil
}
