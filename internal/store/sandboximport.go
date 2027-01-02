package store

import (
	"context"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// An import between a server and a sandbox of it (ADR-0137, items 16 to
// 19). It takes what the other side changed since the two last held the
// same, a line for each thing: the server from its sandbox, or the
// sandbox from its server, by the same rules. The caller says which lines
// go, and they go in one commit or not at all.

// ImportFrom says from where an import takes, in place of a package:
// Sandbox names a sandbox of the server, and Server is a sandbox's own
// server. Take are the lines that go, each as the preview answered it in
// take; nil takes every line that is ready.
type ImportFrom struct {
	Sandbox string
	Server  bool
	Take    []string
}

// ItsServer is the host program's part of a sandbox: how it asks the
// server it is a sandbox of.
type ItsServer interface {
	// Held is what the server holds now.
	Held(ctx context.Context) (*SandboxHeld, error)
	// File opens a file the server holds, by its hash.
	File(ctx context.Context, hash string) (io.ReadCloser, error)
}

// The kinds of a line of such an import that a package has none of.
const (
	thingSchema   = "schema"
	thingInlet    = "inlet"
	thingWords    = "words"
	thingGroup    = "group"
	thingDocument = "document"
)

// What such an import says of a line beside what an import of a package
// says of a thing.
const (
	// ImportChanged: rows of the table that is there already.
	ImportChanged = "changed"
	// ImportRemoved: gone where the import takes from, and still here. An
	// import removes nothing: the line is said and never taken.
	ImportRemoved = "removed"
)

// ImportedRows counts the rows of a table a line brings: those new here,
// those changed there alone, those changed on both sides, and those that
// are gone there and stay here. There is how many rows the table has where
// the import takes from, and Here how many it has here before the import.
// Keys are the keys of the first few that were changed on both sides. A
// caller who may not read the rows is told neither these keys nor how many
// rows there are.
type ImportedRows struct {
	There   int      `json:"there,omitempty"`
	Here    int      `json:"here,omitempty"`
	New     int      `json:"new,omitempty"`
	Changed int      `json:"changed,omitempty"`
	Both    int      `json:"both,omitempty"`
	Removed int      `json:"removed,omitempty"`
	Keys    []Values `json:"keys,omitempty"`
}

// mostKeys is how many of them a line names.
const mostKeys = 10

// exchange is one import between the two while it is worked out: the lines
// of what the other side changed.
type exchange struct {
	// into says this database is the sandbox. name is the name of the other
	// side, and there how it is called: "the sandbox second-approval" or
	// "the server acme".
	into        bool
	name, there string
	lines       []*exchanged
	// settled are the things both sides hold the same while the sandbox
	// remembers something else.
	settled []SandboxOrigin
}

// exchanged is a line of the import.
type exchanged struct {
	ImportThing
	src, tgt *HeldThing
	// rows are the rows the line writes.
	rows []HeldRow
	// entered is the transition by which a document enters the state it
	// comes in, when it is in another here.
	entered *model.Transition
	// barred is why this caller may not take the line, whatever else is
	// taken.
	barred model.Diagnostics
	// past says that a content administrator writes the rows past the rule
	// of the table.
	past bool
}

// ready says whether the line goes when nobody says otherwise.
func (l *exchanged) ready() bool {
	return l.Status != ImportRemoved && l.Status != ImportRefused && !l.Both
}

// takeStamp is a line as a caller names it: its kind and name, and at the
// end what both sides held when the caller saw it.
var takeStamp = regexp.MustCompile(`#[0-9a-f]{12}$`)

// PreviewImportFrom answers what an import from a sandbox of the server,
// or in a sandbox from its server, would change here, line by line, and
// writes nothing (ADR-0137, items 16 to 19). It is a designer's.
func (s *Store) PreviewImportFrom(ctx context.Context, from ImportFrom, opts ...Option) (*ImportPreview, error) {
	o, there, err := s.importsFrom(ctx, from, opts, "ask what an import would change")
	if err != nil {
		return nil, err
	}
	src, err := there.held(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	x, plan, _, err := s.planFrom(ctx, there, src, from.Take, o)
	if err != nil {
		return nil, err
	}
	x.show(plan)
	return plan, nil
}

// ImportFrom takes the lines that are asked for, all in one transaction
// or none of them, and answers what it did (ADR-0137, items 16 to 19). A
// line that is refused refuses the import, and so does one that is no
// longer as the caller saw it. It is a designer's.
func (s *Store) ImportFrom(ctx context.Context, from ImportFrom, opts ...Option) (*ImportPreview, error) {
	o, there, err := s.importsFrom(ctx, from, opts, "import from a sandbox")
	if err != nil {
		return nil, err
	}
	src, err := there.held(ctx)
	if err != nil {
		return nil, err
	}
	// The files come first, under their hashes, as those of a package do:
	// the blob store takes the writer's lock of its own, and the other side
	// is never waited for while the commits of this one wait.
	if err := s.bringFiles(ctx, there, src, from.Take, o); err != nil {
		return nil, err
	}
	plan, took, err := s.importFrom(ctx, there, src, from.Take, o)
	if err != nil {
		return plan, err
	}
	if there.took != nil && len(took) > 0 {
		// The import is made whether or not the sandbox hears of it. One
		// that does not would show the same things again only once they
		// are changed.
		_ = there.took(context.WithoutCancel(ctx), took)
	}
	return plan, nil
}

// otherSide is the other end of an import.
type otherSide struct {
	name  string
	into  bool
	held  func(context.Context) (*SandboxHeld, error)
	file  func(context.Context, string) (io.ReadCloser, error)
	took  func(context.Context, []SandboxOrigin) error
	calls string
}

// importsFrom is the check of a caller of such an import, and how the
// other side is asked.
func (s *Store) importsFrom(ctx context.Context, from ImportFrom, opts []Option, what string) (options, *otherSide, error) {
	o, e := s.worker(ctx, workDesign, opts)
	if e == nil {
		_, e = s.sandboxer(ctx, opts, what)
	}
	if e == nil {
		e = refuseAt(o, "import")
	}
	if e != nil {
		return o, nil, e
	}
	if from.Server {
		if s.itsServer == nil {
			e := hintf(CodeNotSupported, "", "this is no sandbox of a server, and has none to import from", "from_server is sent in a sandbox a server made; an app comes from a file as package")
			if s.sandboxOf != "" {
				e = hintf(CodeNotSupported, "", "this sandbox of "+s.sandboxOf+" is not served by its server now, and cannot ask it anything", "open it at its address on the server; an app comes from a file as package")
			}
			e.Path = "/from_server"
			return o, nil, e
		}
		return o, &otherSide{name: s.sandboxOf, into: true, calls: "the server " + s.sandboxOf, held: s.itsServer.Held, file: s.itsServer.File}, nil
	}
	if e := s.makesSandboxes(); e != nil {
		e.Path = "/from_sandbox"
		return o, nil, e
	}
	if _, err := s.sandboxHeld(ctx, from.Sandbox); err != nil {
		if e, ok := err.(*Error); ok && e.Code == CodeUnknownSandbox {
			e.Path = "/from_sandbox"
		}
		return o, nil, err
	}
	name := from.Sandbox
	return o, &otherSide{name: name, calls: "the sandbox " + name,
		held: func(ctx context.Context) (*SandboxHeld, error) { return s.sandboxes.Held(ctx, name) },
		file: func(ctx context.Context, hash string) (io.ReadCloser, error) {
			return s.sandboxes.File(ctx, name, hash)
		},
		took: func(ctx context.Context, origins []SandboxOrigin) error { return s.sandboxes.Took(ctx, name, origins) }}, nil
}

// bringFiles brings the bytes of the files the documents of the import
// name and this database does not hold.
func (s *Store) bringFiles(ctx context.Context, there *otherSide, src *SandboxHeld, take []string, o options) error {
	missing := map[string]bool{}
	for _, f := range src.Files {
		_, ok, err := s.blobs.Stat(ctx, f.Hash)
		if err != nil {
			return storageErr("read the file "+f.Hash, err)
		}
		if ok {
			continue
		}
		if f.Size > s.maxBlob {
			return errf(CodeBlobTooLarge, "", "the file %s exceeds the database's blob limit of %d bytes (ADR-0033)", f.Hash, s.maxBlob)
		}
		missing[f.Hash] = true
	}
	if len(missing) == 0 {
		return nil
	}
	// Those of the lines that go, and no others.
	s.mu.Lock()
	_, plan, taken, err := s.planFrom(ctx, there, src, take, o)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if plan.Refused {
		return plan.refusal()
	}
	var docs []*HeldThing
	for _, l := range taken {
		if l.Kind == thingDocument {
			docs = append(docs, l.src)
		}
	}
	for _, hash := range filesOf(docs) {
		if !missing[hash] {
			continue
		}
		r, err := there.file(ctx, hash)
		if err != nil {
			return err
		}
		kept, _, err := s.blobs.Put(ctx, r, s.maxBlob)
		r.Close()
		if err != nil {
			return storageErr("keep the file "+hash, err)
		}
		if kept != hash {
			return errf(CodeStorage, "", "the file %s came from %s as another, %s", hash, there.calls, kept)
		}
	}
	return nil
}

// importFrom plans the import and makes it, and answers what the sandbox
// remembers of it from then on.
func (s *Store) importFrom(ctx context.Context, there *otherSide, src *SandboxHeld, take []string, o options) (*ImportPreview, []SandboxOrigin, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, plan, taken, err := s.planFrom(ctx, there, src, take, o)
	if err != nil {
		return nil, nil, err
	}
	if plan.Refused {
		x.show(plan)
		return plan, nil, plan.refusal()
	}
	// What was not taken is no part of what the import did.
	x.lines = taken
	if len(taken) == 0 && len(x.settled) == 0 {
		x.show(plan)
		return plan, nil, nil
	}
	s.cmu.Lock()
	defer s.cmu.Unlock()
	s.takesStored = x.into
	defer func() { s.takesStored = false }()
	tx := newInOne()
	if err := s.beginWriter(ctx, "BEGIN IMMEDIATE"); err != nil {
		return nil, nil, storageErr("begin the import; nothing was written", err)
	}
	if err := s.writeTaken(ctx, x, taken, o, tx); err != nil {
		return nil, nil, s.takeBack(err)
	}
	took := x.remembers(taken)
	if x.into {
		if err := remember(ctx, s.writer, took); err != nil {
			return nil, nil, s.takeBack(err)
		}
	}
	if err := s.endTransaction(ctx); err != nil {
		return nil, nil, s.takeBack(storageErr("commit", err))
	}
	x.show(plan)
	for _, adopt := range tx.after {
		if err := adopt(ctx); err != nil {
			return plan, took, err
		}
	}
	return plan, took, nil
}

// planFrom works out the lines of the import, which of them go, and what
// is refused. The caller holds mu.
func (s *Store) planFrom(ctx context.Context, there *otherSide, src *SandboxHeld, take []string, o options) (*exchange, *ImportPreview, []*exchanged, error) {
	if s.closed {
		return nil, nil, nil, errf(CodeClosed, "", "the store is closed")
	}
	s.cmu.Lock()
	defer s.cmu.Unlock()
	s.takesStored = there.into
	defer func() { s.takesStored = false }()
	also := map[string]bool{}
	for _, r := range src.Rows {
		also[strings.ToUpper(r.Table)] = true
	}
	tgt, err := s.heldNow(ctx, also)
	if err != nil {
		return nil, nil, nil, err
	}
	x := linesBetween(src, tgt, there)
	s.bar(x, o)
	plan := &ImportPreview{From: there.name, Things: []ImportThing{}, Groups: []ImportGroup{}}
	// Every line that is ready, but for those that cannot go: one that is
	// refused may be what another needs, so the rest is asked again.
	var going []*exchanged
	for _, l := range x.lines {
		if len(l.barred) > 0 {
			l.Status, l.Refusals = ImportRefused, l.barred
		}
		if l.ready() {
			going = append(going, l)
		}
	}
	for len(going) > 0 {
		refused, err := s.judge(ctx, x, going, o)
		if err != nil {
			return nil, nil, nil, err
		}
		if len(refused) == 0 {
			break
		}
		going = slices.DeleteFunc(going, func(l *exchanged) bool {
			why, no := refused[l]
			if no {
				l.Status, l.Refusals = ImportRefused, why
			}
			return no
		})
	}
	if take == nil {
		for _, l := range going {
			l.Taken = true
		}
		return x, plan, going, nil
	}
	// The caller said which: a line of theirs that is refused refuses the
	// import.
	taken, err := x.asked(take)
	if err != nil {
		return nil, nil, nil, err
	}
	refused, err := s.judge(ctx, x, taken, o)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, l := range taken {
		l.Taken = true
		why, no := refused[l]
		switch {
		case len(l.barred) > 0:
			no, why = true, l.barred
		case !no && l.Status == ImportRefused:
			// It was refused without something that goes now.
			l.Status, l.Refusals = l.what(), nil
		}
		if no {
			l.Status, l.Refusals, plan.Refused = ImportRefused, why, true
		}
	}
	return x, plan, taken, nil
}

// linesBetween works out what the one side changed since the two last held the
// same, in the order an import writes it.
func linesBetween(src, tgt *SandboxHeld, there *otherSide) *exchange {
	x := &exchange{into: there.into, name: there.name, there: there.calls}
	origins := src.Origins
	if x.into {
		origins = tgt.Origins
	}
	base := make(map[string]SandboxOrigin, len(origins))
	for _, o := range origins {
		base[thingKey(o.What, o.Name)] = o
	}
	here, others := thingsByName(tgt.Things), thingsByName(src.Things)
	for i := range src.Things {
		h := &src.Things[i]
		key := thingKey(h.What, h.Name)
		t := here[key]
		b, known := base[key]
		if t != nil && t.Hash == h.Hash {
			if now := x.origin(h, t.Version); !known || b != now {
				x.settled = append(x.settled, now)
			}
			continue
		}
		if known && !changedSince(b, h, x.into) {
			// It is as it was: what is here is newer, or was removed here.
			continue
		}
		l := &exchanged{src: h, tgt: t}
		l.Kind, l.Name, l.Title, l.App = h.What, h.Name, h.Title, h.App
		l.Both = known && (t == nil || changedSince(b, t, !x.into)) || !known && t != nil
		l.Brings = &ImportReplaced{Version: int(h.Version), By: h.By, At: h.At}
		l.Version = 1
		if t != nil {
			l.Version = int(t.Version) + 1
			l.Replaces = &ImportReplaced{Version: int(t.Version), By: t.By, At: t.At}
		}
		l.def = h.Def
		l.Status = l.what()
		l.Take = takeOf(l.Kind, l.Name, h.Hash, hashIn(t))
		x.lines = append(x.lines, l)
	}
	for i := range tgt.Things {
		t := &tgt.Things[i]
		key := thingKey(t.What, t.Name)
		if _, known := base[key]; !known || others[key] != nil {
			continue
		}
		l := &exchanged{tgt: t}
		l.Kind, l.Name, l.Title, l.App, l.Status = t.What, t.Name, t.Title, t.App, ImportRemoved
		l.Replaces = &ImportReplaced{Version: int(t.Version), By: t.By, At: t.At}
		x.lines = append(x.lines, l)
	}
	held := map[string]*HeldRows{}
	for i := range tgt.Rows {
		held[strings.ToUpper(tgt.Rows[i].Table)] = &tgt.Rows[i]
	}
	apps := map[string]string{}
	for _, t := range src.Things {
		if t.What == DefinitionTable {
			apps[strings.ToUpper(t.Name)] = t.App
		}
	}
	for i := range src.Rows {
		if l := x.compareRows(&src.Rows[i], held[strings.ToUpper(src.Rows[i].Table)], base); l != nil {
			l.App = apps[strings.ToUpper(l.Name)]
			x.lines = append(x.lines, l)
		}
	}
	return x
}

// compareRows works out the line of the rows of a table, nil when there is
// nothing to say. A row is one thing: changed on both sides is a row that
// was changed on both, and not a table.
func (x *exchange) compareRows(src, tgt *HeldRows, base map[string]SandboxOrigin) *exchanged {
	l := &exchanged{}
	l.Kind, l.Name, l.Rows = ImportRows, src.Table, &ImportedRows{There: len(src.Rows)}
	here := map[string]*HeldRow{}
	if tgt != nil {
		l.Rows.Here = len(tgt.Rows)
		for i := range tgt.Rows {
			here[tgt.Rows[i].Key] = &tgt.Rows[i]
		}
	}
	var stamp []string
	there := make(map[string]bool, len(src.Rows))
	for _, r := range src.Rows {
		there[r.Key] = true
		t := here[r.Key]
		b, known := base[thingKey(sandboxRow, rowName(src.Table, r.Key))]
		if t != nil && t.Hash == r.Hash {
			if !known || b.Mark != r.Hash {
				x.settled = append(x.settled, SandboxOrigin{What: sandboxRow, Name: rowName(src.Table, r.Key), Mark: r.Hash})
			}
			continue
		}
		if known && r.Hash == b.Mark {
			continue
		}
		switch {
		case t == nil && !known:
			l.Rows.New++
		case t != nil && known && t.Hash == b.Mark:
			l.Rows.Changed++
		default:
			l.Rows.Both++
			if len(l.Rows.Keys) < mostKeys {
				named := Values{}
				for _, k := range src.Key {
					named[k], _ = field(r.Values, k)
				}
				l.Rows.Keys = append(l.Rows.Keys, named)
			}
		}
		l.rows = append(l.rows, r)
		was := ""
		if t != nil {
			was = t.Hash
		}
		stamp = append(stamp, r.Key, r.Hash, was)
	}
	for key := range here {
		if _, known := base[thingKey(sandboxRow, rowName(src.Table, key))]; known && !there[key] {
			l.Rows.Removed++
		}
	}
	if len(l.rows) == 0 && l.Rows.Removed == 0 {
		return nil
	}
	l.Both = l.Rows.Both > 0
	l.Brings = &ImportReplaced{By: src.By, At: src.At}
	if tgt != nil {
		l.tgt = &HeldThing{What: ImportRows, Name: tgt.Table}
		l.Replaces = &ImportReplaced{By: tgt.By, At: tgt.At}
	}
	if l.Status = l.what(); l.Status != ImportRemoved {
		l.Take = takeOf(l.Kind, l.Name, stamp...)
	}
	return l
}

// changedSince says whether a side changed a thing since the two held the
// same: by what it says, or by its version where the sandbox is older
// than the engine that keeps the hash.
func changedSince(b SandboxOrigin, h *HeldThing, server bool) bool {
	switch {
	case b.Mark != "":
		return h.Hash != b.Mark
	case h.What == sandboxGroup:
		return false
	case server:
		return h.Version != b.There
	}
	return h.Version != b.Here
}

// what is the line before anything is refused.
func (l *exchanged) what() string {
	switch {
	case l.Kind == ImportRows && len(l.rows) == 0:
		return ImportRemoved
	case l.tgt == nil:
		return ImportNew
	case l.Kind == ImportRows:
		return ImportChanged
	}
	return ImportVersion
}

func hashIn(h *HeldThing) string {
	if h == nil {
		return ""
	}
	return h.Hash
}

// takeOf is how a caller names a line back.
func takeOf(kind, name string, held ...string) string {
	return kind + ":" + name + "#" + hashOf([]byte(strings.Join(held, " ")))[:12]
}

// origin is what the sandbox remembers of a thing both hold the same: h
// from the side the import takes from, and version the one it has here.
func (x *exchange) origin(h *HeldThing, version int64) SandboxOrigin {
	o := SandboxOrigin{What: h.What, Name: h.Name, There: version, Here: h.Version, Mark: h.Hash}
	if x.into {
		o.There, o.Here = h.Version, version
	}
	return o
}

// remembers is what the sandbox knows from now on.
func (x *exchange) remembers(taken []*exchanged) []SandboxOrigin {
	out := x.settled
	for _, l := range taken {
		if l.Kind != ImportRows {
			out = append(out, x.origin(l.src, int64(l.Version)))
			continue
		}
		for _, r := range l.rows {
			out = append(out, SandboxOrigin{What: sandboxRow, Name: rowName(l.Name, r.Key), Mark: r.Hash})
		}
	}
	return out
}

// asked finds the lines a caller names, each once.
func (x *exchange) asked(take []string) ([]*exchanged, error) {
	byName := make(map[string]*exchanged, len(x.lines))
	for _, l := range x.lines {
		byName[lineKey(l.Kind, l.Name)] = l
	}
	picked := map[*exchanged]bool{}
	for i, text := range take {
		at := "/take/" + strconv.Itoa(i)
		name, stamped := text, takeStamp.MatchString(text)
		if stamped {
			name = text[:len(text)-13]
		}
		kind, rest, _ := strings.Cut(name, ":")
		l := byName[lineKey(kind, rest)]
		if stamped && (l == nil || l.Take != text) {
			e := hintf(CodeStaleVersion, "", "the "+strings.TrimSpace(kind+" "+rest)+" is no longer as it was when the list was read: one of the two sides changed it since",
				"read the list again with preview_import, and send the lines as it answers them now")
			e.Path = at
			return nil, e
		}
		if l == nil || l.Status == ImportRemoved {
			e := hintf(CodeBadValue, "", "the import has no line "+strconv.Quote(text)+" to take", "send a line as preview_import answers it in take; an import removes nothing")
			e.Path = at
			return nil, e
		}
		picked[l] = true
	}
	var out []*exchanged
	for _, l := range x.lines {
		if picked[l] {
			out = append(out, l)
		}
	}
	return out, nil
}

// lineKey is under what a line is found by its name.
func lineKey(kind, name string) string {
	if kind == ImportRows {
		return kind + ":" + strings.ToUpper(name)
	}
	return thingKey(kind, name)
}

// show puts the lines into what the caller is answered.
func (x *exchange) show(plan *ImportPreview) {
	for _, l := range x.lines {
		plan.Things = append(plan.Things, l.ImportThing)
	}
}

// maySee says whether the caller may read the document of a line where it
// goes, for its title to be in the list.
func (s *Store) maySee(l *exchanged, o options, now int64) bool {
	name, _, _ := strings.Cut(l.Name, ":")
	c := s.classes[strings.ToUpper(name)]
	if c == nil || c.cls.States == nil {
		// The class is new, and comes with it.
		return true
	}
	def := l.def
	if l.src == nil {
		def = l.tgt.Def
	}
	var d PackageDocument
	if json.Unmarshal(def, &d) != nil {
		return false
	}
	row, _, e := c.importedRow(d, s.limits)
	if e != nil {
		return false
	}
	evalCtx := contextOf(o.principal, now)
	evalCtx.ID, evalCtx.State = row.id, row.state
	may, _ := s.wev.may(c, ruleRead, row, &evalCtx)
	return may
}

// bar marks what the caller may not take whatever else goes (ADR-0137,
// item 17): an import gives nobody a right they do not have. Nor does its
// list tell them what they may not read: no title of a page, and no key
// of a row. The caller holds mu and cmu.
func (s *Store) bar(x *exchange, o options) {
	now := s.now().Unix()
	for _, l := range x.lines {
		if l.Kind == thingDocument && l.Title != "" && !s.maySee(l, o, now) {
			l.Title = ""
		}
		if l.Status == ImportRemoved {
			continue
		}
		switch l.Kind {
		case thingInlet:
			if !o.principal.in(GroupAdministrators) {
				l.barred = model.Diagnostics{{Code: CodeForbidden, Path: "/system/" + GroupAdministrators, Pos: -1,
					Message: who(o.principal) + " may not define an inlet: it lets somebody outside in", Hint: "a member of the system group " + GroupAdministrators + " takes this line"}}
			}
		case ImportRows:
			if t := s.tables[strings.ToUpper(l.Name)]; t != nil {
				past, e := s.tableRefusal(t, true, o, now)
				l.past = past
				if e != nil {
					l.barred = findings(e)
				}
				if past, e := s.tableRefusal(t, false, o, now); past || e != nil {
					l.Rows.Keys, l.Rows.There, l.Rows.Here = nil, 0, 0
				}
			}
		}
	}
}

// judge checks the lines as one import, and answers those it refuses,
// each with why. The caller holds mu and cmu.
func (s *Store) judge(ctx context.Context, x *exchange, taken []*exchanged, o options) (map[*exchanged]model.Diagnostics, error) {
	refused := map[*exchanged]model.Diagnostics{}
	refuse := func(l *exchanged, why ...model.Diagnostic) { refused[l] = append(refused[l], why...) }
	apps, schemas := map[string]bool{}, s.schemas
	for _, l := range taken {
		switch l.Kind {
		case thingApp:
			def, diags := model.ParseApp(l.def)
			if len(diags) > 0 {
				refuse(l, diags...)
				continue
			}
			apps[strings.ToUpper(def.Name)] = true
		case thingSchema:
			def, diags := model.ParseSchema(l.def)
			if old, ok := s.schemas.Lookup(l.Name); ok && len(diags) == 0 {
				diags = s.schemaInUse(old)
			}
			if len(diags) == 0 {
				if schemas == s.schemas {
					schemas = s.schemas.Clone()
				}
				_, diags = schemas.Define(def)
			}
			if len(diags) > 0 {
				refuse(l, diags...)
			}
		}
	}
	known := func(name string) bool {
		_, ok := s.apps[strings.ToUpper(name)]
		return ok || apps[strings.ToUpper(name)]
	}
	// Tables, actions and classes are checked as those of a package.
	things := make([]*ImportThing, 0, len(taken))
	of := map[*ImportThing]*exchanged{}
	coming := map[string]bool{}
	for _, l := range taken {
		if l.Kind == thingTable || l.Kind == thingAction || l.Kind == thingClass {
			t := &ImportThing{Kind: l.Kind, Name: l.Name, Status: l.what(), def: l.def}
			things, of[t] = append(things, t), l
			coming[lineKey(l.Kind, l.Name)] = true
		}
	}
	over := s.layOver(ctx, things, o, known, schemas)
	for _, t := range things {
		if t.Status == ImportRefused {
			refuse(of[t], t.Refusals...)
		}
	}
	// What the transaction will see: the classes are there only once all
	// of them compile, and what stands on one that does not is asked when
	// that one is out of the import.
	tx := newInOne()
	tx.schemas, tx.apps = schemas, apps
	for key, def := range over.tables {
		tx.tables[key] = newTable(def, nil).in(s.be)
	}
	for key, p := range over.classes {
		c := p.old
		if !p.same {
			var err error
			if c, err = s.newClass(p.cls, p.compact); err != nil {
				return nil, err
			}
			c.in(s.be)
		}
		tx.classes[key] = c
	}
	open := func(kind, name string) bool {
		key := strings.ToUpper(name)
		return coming[lineKey(kind, name)] && (kind == thingClass && tx.classes[key] == nil || kind == thingTable && tx.tables[key] == nil)
	}
	docs := map[string]bool{}
	for _, l := range taken {
		if l.Kind == thingDocument {
			docs[thingKey(l.Kind, l.Name)] = true
		}
	}
	for _, l := range taken {
		switch l.Kind {
		case thingInlet:
			var head struct {
				Class string `json:"class"`
			}
			if json.Unmarshal(l.def, &head) == nil && open(thingClass, head.Class) {
				continue
			}
			if _, diags, _ := s.compileInlet(l.def, over.env); len(diags) > 0 {
				refuse(l, diags...)
			}
		case thingWords:
			def, diags := model.ParseWords(l.def)
			if len(diags) == 0 {
				kind, target := def.Kind()
				if open(kind, target) {
					continue
				}
				if t, _, e := s.wordsTargetIn(kind, target, tx); e != nil {
					diags = findings(e)
				} else {
					diags = model.CheckWords(def, t)
				}
			}
			if len(diags) > 0 {
				refuse(l, diags...)
			}
		case thingGroup:
			if e := checkGroupName(l.Name); e != nil {
				refuse(l, findings(e)...)
			}
		case thingDocument:
			class, _, _ := strings.Cut(l.Name, ":")
			if open(thingClass, class) {
				continue
			}
			e, err := s.judgeDocument(ctx, l, tx, docs, o)
			if err != nil {
				return nil, err
			}
			if e != nil {
				refuse(l, findings(e)...)
			}
		case ImportRows:
			if open(thingTable, l.Name) {
				continue
			}
			t := tx.tables[strings.ToUpper(l.Name)]
			if t == nil {
				t = s.tables[strings.ToUpper(l.Name)]
			}
			if t == nil {
				refuse(l, model.Diagnostic{Code: model.CodeUnknownTable, Pos: -1, Message: "the database has no table " + l.Name + ", and the import does not bring it", Hint: "take the table with its rows"})
				continue
			}
			if s.tables[strings.ToUpper(l.Name)] == nil {
				// A table that is new here says itself who writes it.
				if _, e := s.tableRefusal(t, true, o, s.now().Unix()); e != nil {
					refuse(l, findings(e)...)
					continue
				}
			}
			vals := make([]formula.Value, len(t.leaves))
			for _, r := range l.rows {
				if e := t.importedRow(r.Values, vals, s.limits); e != nil {
					refuse(l, findings(e)...)
					break
				}
			}
		}
	}
	return refused, nil
}

// document reads the document a line brings.
func (l *exchanged) document() (*PackageDocument, error) {
	d := &PackageDocument{}
	if err := json.Unmarshal(l.def, d); err != nil {
		return nil, storageErr("read the document "+l.Name+" as it came", err)
	}
	return d, nil
}

// judgeDocument checks a document of a design against its class as the
// import leaves it: that the class takes it, that the caller may write
// it, and that what it points at is there, or comes too.
func (s *Store) judgeDocument(ctx context.Context, l *exchanged, tx *inOne, docs map[string]bool, o options) (*Error, error) {
	name, _, _ := strings.Cut(l.Name, ":")
	key := strings.ToUpper(name)
	c := tx.classes[key]
	if c == nil {
		c = s.classes[key]
	}
	if c == nil || c.cls.States == nil {
		return hintf(CodeUnknownClass, "", "the database has no class "+name+" that keeps documents, and the import does not bring it", "take the class with its documents"), nil
	}
	d, err := l.document()
	if err != nil {
		return nil, err
	}
	row, kids, e := c.importedRow(*d, s.limits)
	if e != nil {
		return e, nil
	}
	if c.design {
		// The design records of an app are a designer's, in every state, as
		// those of a package are (ADR-0114).
		return c.checkAbout(kids), nil
	}
	evalCtx := contextOf(o.principal, s.now().Unix())
	evalCtx.ID, evalCtx.State = row.id, row.state
	from := c.cls.States.Initial
	if l.tgt == nil {
		if held := s.classes[key]; held != nil {
			was, err := s.heldIDs(ctx, held, []string{d.ID})
			if err != nil {
				return nil, err
			}
			if len(was) > 0 {
				return hintf(CodeDuplicate, "", "the document "+d.ID+" of "+name+" was deleted here, and an id is not given twice", "make it again under another id"), nil
			}
		}
		if ok, err := s.wev.may(c, ruleCreate, row, &evalCtx); !ok {
			return forbiddenBy(c, ruleCreate, o.principal, row.id, err), nil
		}
	} else {
		held := s.classes[key]
		before, err := held.scanW(held.w.selectCurrent.QueryRowContext(ctx, d.ID), false)
		if err != nil {
			return nil, storageErr("read the document "+l.Name, err)
		}
		from, evalCtx.State = before.state, before.state
		if ok, err := s.wev.may(held, ruleUpdate, before, &evalCtx); !ok {
			return forbiddenBy(held, ruleUpdate, o.principal, row.id, err), nil
		}
	}
	if row.state != from {
		// It enters another state: the caller may take a transition that
		// leads there, one that leaves the state it is in before another.
		ways := leading(c, from, row.state)
		if len(ways) == 0 {
			return hintf(CodeWrongState, "", "the document "+d.ID+" is in "+from+" here, and no transition of "+name+" leads to "+row.state,
				"where it comes from, move it on to the state it is in here, and import it again"), nil
		}
		var no *Error
		for _, t := range ways {
			ok, err := s.permitted(&s.wev, c, t, row, &evalCtx)
			if ok {
				l.entered, no = t, nil
				break
			}
			if no != nil {
				continue
			}
			if transitionRule(c, t) != nil {
				no = forbiddenTransition(c, o.principal, t, from, c.cls.Def.Access.Transition[t.Name], err)
			} else {
				no = forbiddenBy(c, ruleUpdate, o.principal, row.id, err)
			}
		}
		if no != nil {
			return no, nil
		}
	}
	return s.pointsThere(ctx, c, row, kids, tx, docs)
}

// pointsThere refuses a document that names a definition or another
// document that neither the database has nor the import brings.
func (s *Store) pointsThere(ctx context.Context, c *class, row *docRow, kids map[*child][]childRow, tx *inOne, docs map[string]bool) (*Error, error) {
	dirty := make([]bool, len(c.vars))
	for i := range dirty {
		dirty[i] = true
	}
	if e := s.checkNames(c, nil, row, dirty, kids, func(e *Error) *Error { return e }, tx); e != nil {
		return e, nil
	}
	one := func(variable string, v formula.Value) (*Error, error) {
		if v.IsBlank() || docs[thingKey(thingDocument, v.Str())] {
			return nil, nil
		}
		class, id, _ := strings.Cut(v.Str(), ":")
		if t := s.classes[strings.ToUpper(class)]; t != nil && t.w.selectCurrent != nil {
			held, err := s.heldNowIDs(ctx, t, id)
			if err != nil || held {
				return nil, err
			}
		}
		return errf(CodeUnknownDocument, variable, "no document %s of class %s is here, and the import does not bring it", id, class), nil
	}
	for _, rl := range c.refs {
		if e, err := one(c.leaves[rl.leaf].path, row.vals[rl.leaf]); e != nil || err != nil {
			return e, err
		}
	}
	for ch, rows := range kids {
		for _, r := range rows {
			for _, li := range ch.refs {
				if e, err := one(ch.v.Name, r[li]); e != nil || err != nil {
					return e, err
				}
			}
		}
	}
	return nil, nil
}

// heldNowIDs says whether the class holds the document now.
func (s *Store) heldNowIDs(ctx context.Context, c *class, id string) (bool, error) {
	var there bool
	err := s.writer.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+quote(c.table)+` WHERE "id" = ?)`, id).Scan(&there)
	return there, storageErr("read the documents of "+c.cls.Name, err)
}

// writeTaken writes the lines into the one transaction, each kind after
// those it may name, and beside each version it defines which import made
// it (ADR-0120). The caller holds mu and cmu.
func (s *Store) writeTaken(ctx context.Context, x *exchange, taken []*exchanged, o options, tx *inOne) error {
	each := func(kind string, write func(l *exchanged) error) error {
		for _, l := range taken {
			if l.Kind == kind {
				if err := write(l); err != nil {
					return err
				}
			}
		}
		return nil
	}
	by := o.principal
	if err := each(thingApp, func(l *exchanged) error { _, err := s.defineAppIn(ctx, l.def, by, tx); return err }); err != nil {
		return err
	}
	if err := each(thingSchema, func(l *exchanged) error { _, err := s.defineSchemaIn(ctx, l.def, by, tx); return err }); err != nil {
		return err
	}
	if err := each(thingTable, func(l *exchanged) error {
		_, err := s.defineTableIn(ctx, l.def, o, nil, false, tx)
		return err
	}); err != nil {
		return err
	}
	if err := each(thingAction, func(l *exchanged) error { _, err := s.defineActionIn(ctx, l.def, by, tx); return err }); err != nil {
		return err
	}
	var classes [][]byte
	_ = each(thingClass, func(l *exchanged) error { classes = append(classes, l.def); return nil })
	if len(classes) > 0 {
		if _, err := s.defineClassesIn(ctx, classes, true, by, tx); err != nil {
			return err
		}
	}
	if err := each(thingGroup, func(l *exchanged) error {
		var g PackageGroup
		if err := json.Unmarshal(l.def, &g); err != nil {
			return storageErr("read the group "+l.Name+" as it came", err)
		}
		return s.makeGroupIn(ctx, g, by, tx)
	}); err != nil {
		return err
	}
	if err := each(thingInlet, func(l *exchanged) error { _, err := s.defineInletIn(ctx, l.def, by, tx); return err }); err != nil {
		return err
	}
	if err := each(thingWords, func(l *exchanged) error { _, err := s.defineWordsIn(ctx, l.def, by, tx); return err }); err != nil {
		return err
	}
	made := map[string]definedIn{}
	for _, d := range tx.defined {
		made[thingKey(d.what, d.name)] = d
	}
	now := s.now()
	wakes, follows := false, 0
	for _, l := range taken {
		if d, ok := made[thingKey(l.Kind, l.Name)]; ok {
			l.Version = d.version
			from := importedSandbox
			if x.into {
				from = importedServer
			}
			if _, err := s.writer.ExecContext(ctx, importedSQL, d.what, d.name, d.version, from+x.name, time.Unix(l.src.At, 0).UTC().Format(time.RFC3339), nullText(l.src.By)); err != nil {
				return storageErr("record the import that made the "+d.what, err)
			}
		}
		if l.Kind != ImportRows {
			continue
		}
		t := tx.tables[strings.ToUpper(l.Name)]
		if t == nil {
			t = s.tables[strings.ToUpper(l.Name)]
		}
		rows := make([]Values, len(l.rows))
		for i, r := range l.rows {
			rows[i] = r.Values
		}
		if err := s.importRowsIn(ctx, t, rows, o, now, tx); err != nil {
			return err
		}
		if l.past {
			r := &readLog{command: "import_app", table: t.def.Name, rules: []string{"/access/write"}, rows: int64(len(rows)), hasRows: true, past: true}
			if err := s.readInChange(ctx, o, r); err != nil {
				return err
			}
		}
		n, err := s.queueFollowsOf(ctx, t, s.followersIn(t.def.Name, tx), by, o.reason, 0, now)
		if err != nil {
			return err
		}
		follows += n
	}
	if err := s.writeDocuments(ctx, x, taken, o, tx, now, &wakes); err != nil {
		return err
	}
	if wakes || follows > 0 {
		tx.after = append(tx.after, func(context.Context) error {
			s.wakeQueued(follows > 0, false)
			return nil
		})
	}
	return nil
}

// followersIn are the classes with a variable that follows the table, as
// the transaction leaves them.
func (s *Store) followersIn(table string, tx *inOne) []*class {
	out := slices.DeleteFunc(s.followersOf(table), func(c *class) bool { return tx.classes[strings.ToUpper(c.cls.Name)] != nil })
	for _, c := range tx.classes {
		if len(c.follows[strings.ToUpper("table:"+table)]) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// writeDocuments writes the documents of the designs, class by class.
func (s *Store) writeDocuments(ctx context.Context, x *exchange, taken []*exchanged, o options, tx *inOne, now time.Time, wakes *bool) error {
	byClass := map[string][]*exchanged{}
	for _, l := range taken {
		if l.Kind == thingDocument {
			class, _, _ := strings.Cut(l.Name, ":")
			byClass[strings.ToUpper(class)] = append(byClass[strings.ToUpper(class)], l)
		}
	}
	for _, key := range sortedKeys(byClass) {
		c, made := tx.classes[key], true
		if c == nil {
			c, made = s.classes[key], false
		}
		err := s.toTakeDocuments(ctx, c, made)
		if err == nil {
			for _, l := range byClass[key] {
				var d *PackageDocument
				if d, err = l.document(); err != nil {
					break
				}
				d.by, d.at, d.entered = l.src.By, l.src.At, l.entered
				var version int64
				if version, err = s.importDocument(ctx, c, d, l.tgt != nil, o, x.there, now, wakes); err != nil {
					break
				}
				l.Version = int(version)
			}
		}
		if made {
			c.close()
		}
		if err != nil {
			return err
		}
	}
	return nil
}
