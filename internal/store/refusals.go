package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// The log of refusals (ADR-0136). A command the database refused leaves
// an entry: who tried what, for whom, on which document, with which
// values, and which rule refused it. The doors tell the store of it,
// with KeepRefusal, once the command is refused and before its caller is
// answered: a command that is carried out does nothing here and pays
// nothing. The entry is no event: it wakes nobody who follows the
// document. Entries are only added, each sealed after the one before.

// refusalsDDL makes the table of the log. A member that says nothing is
// NULL, which the seal leaves out, so that a column added later changes
// no seal before it.
var refusalsDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_refusals (seq INTEGER PRIMARY KEY, at INTEGER NOT NULL, by_id TEXT NOT NULL, by_kind TEXT, by_for TEXT, command TEXT, change INTEGER, name TEXT, class TEXT, doc_id TEXT, version INTEGER, state TEXT, tbl TEXT, user_id TEXT, grp TEXT, code TEXT NOT NULL, variable TEXT, path TEXT, class_version INTEGER, hidden INTEGER, tried TEXT, key_id TEXT, grant_id TEXT, times INTEGER, of_seq INTEGER, seal BLOB NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS fado_refusals_document ON fado_refusals (class, doc_id, seq)`,
	`CREATE INDEX IF NOT EXISTS fado_refusals_by ON fado_refusals (by_id, seq)`,
	`CREATE INDEX IF NOT EXISTS fado_refusals_table ON fado_refusals (tbl, seq)`,
}

// refusalCols are the columns of an entry as it is written, the seal
// apart.
var refusalCols = []string{"seq", "at", "by_id", "by_kind", "by_for", "command", "change", "name", "class", "doc_id", "version", "state", "tbl", "user_id", "grp",
	"code", "variable", "path", "class_version", "hidden", "tried", "key_id", "grant_id", "times", "of_seq"}

var insertRefusal = "INSERT INTO fado_refusals (" + strings.Join(refusalCols, ", ") + ", seal) VALUES (" + strings.Repeat("?, ", len(refusalCols)) + "?)"

// refusalSeal begins the bytes of every entry that are sealed.
const refusalSeal = "fado refusal 1\x00"

const (
	// maxTried is the most bytes of what was tried an entry keeps
	// (ADR-0136, item 7).
	maxTried = 4096
	// maxLeftOut is the most bytes of the names of what did not fit.
	maxLeftOut = 1024
	// refusalMinute is how long the same refusal is counted and not
	// written again, and maxRefusalsAMinute how many entries one caller
	// makes in that time before the rest are counted by their code
	// (item 11). The documents of a batch take none of them: each has as
	// many of its own.
	refusalMinute      = 60
	maxRefusalsAMinute = 60
	// refusalsAtOnce is how many entries one transaction writes, so that
	// the entries of a large batch do not hold up the other writers.
	refusalsAtOnce = 1000
)

// maxCounted is the most refusals the store remembers at a time to count
// them when they come again. Past it the document of a batch still has
// its entry, and one more each time it is refused again. A test sets it.
var maxCounted = 50000

// The size of one answer of Refusals.
const (
	DefaultRefusals = 1000
	MaxRefusals     = 10000
)

// refusedAt is what a refusal knows of the place it was made at, beside
// what its caller is told: the document as it stood, the version of the
// class, the place of the rule when the caller is not told it, and what
// was brought for a guard that the caller may not read. The entry of the
// log is made of it.
type refusedAt struct {
	placed       bool
	version      int64
	state        string
	classVersion int
	path         string
	hidden       bool
	brought      *Values
	// one is the place of the document refused in a batch of creates,
	// from 1.
	one int
	// missing is why the entry of the refusal could not be written.
	missing error
}

// place is what the refusal knows of its place, made when it is asked
// for first.
func (e *Error) place() *refusedAt {
	if e.at == nil {
		e.at = &refusedAt{}
	}
	return e.at
}

// takePlace takes what a refusal knows of its place off it.
func takePlace(err error) *refusedAt {
	var e *Error
	if !errors.As(err, &e) {
		return nil
	}
	at := e.at
	e.at = nil
	return at
}

// ruled notes the place of the rule that refused, for a refusal whose
// caller is not told it.
func (e *Error) ruled(path string) *Error {
	e.place().path = path
	return e
}

// EntryMissing is why the entry of a refusal could not be written, nil
// when it was, or when the refusal leaves none: a door says it to
// whoever runs the server (ADR-0136, item 10).
func EntryMissing(err error) error {
	var e *Error
	if errors.As(err, &e) && e.at != nil {
		return e.at.missing
	}
	return nil
}

// refusedOn notes on the refusal of a commit the version of the class
// whose rule refused it, and the document as it stood, nil when there is
// none.
func refusedOn(err error, c *class, stood *docRow) {
	e, ok := err.(*Error)
	if !ok {
		return
	}
	at := e.place()
	at.classVersion = c.cls.Version
	if stood != nil {
		at.placed, at.version, at.state = true, stood.version, stood.state
		// A document that is there, and that the caller is told is not.
		at.hidden = e.Code == CodeUnknownDocument && e.Variable == ""
	}
}

// Tried is what a refused command would have done, as a door tells the
// store of it: the command, whether it would have changed something, and
// what it was about. Values and Rows are what a Go program gave; the two
// texts beside them are the same as they came in a command's object.
type Tried struct {
	Command string
	Change  bool
	// Name is the transition of a move, and otherwise the thing the
	// command names that has no member of its own: an app, an action, an
	// inlet, a connection and its secret, a key by its id; and the sandbox
	// of a command that was not handed on to it.
	Name        string
	Class, ID   string
	Table       string
	User, Group string
	Values      Values
	ValuesText  []byte
	Rows        []Values
	RowsText    []byte
	// RowsUnder is the member of each row of RowsText its values are
	// under, "" when the row is the values.
	RowsUnder string
	Variables []string
	// Groups and System are the groups asked for, nil when none were.
	Groups, System *[]string
}

// Refusal is one entry of the log of refusals (ADR-0136, item 6): when,
// who, of what kind and for whom; the command and what it was about; the
// document as it stood; the code, the variable and the place of the rule
// that refused, with the version of the class that had it.
type Refusal struct {
	Seq  int64  `json:"seq"`
	At   int64  `json:"at"`
	By   string `json:"by"`
	Kind string `json:"kind,omitempty"`
	For  string `json:"for,omitempty"`
	// Command is the command, and Name the transition, or the app, the
	// action, the inlet, the connection or the key it named.
	Command string `json:"command,omitempty"`
	Name    string `json:"name,omitempty"`
	Class   string `json:"class,omitempty"`
	ID      string `json:"id,omitempty"`
	// Version and State are the document as it stood.
	Version int64  `json:"version,omitempty"`
	State   string `json:"state,omitempty"`
	Table   string `json:"table,omitempty"`
	User    string `json:"user,omitempty"`
	Group   string `json:"group,omitempty"`
	Code    string `json:"code"`
	// Variable is the variable the refusal is about, and Path the place
	// of the rule in the definition, whose version is ClassVersion.
	Variable     string `json:"variable,omitempty"`
	Path         string `json:"path,omitempty"`
	ClassVersion int    `json:"class_version,omitempty"`
	// Hidden says the caller may not see the document, and was told that
	// there is none.
	Hidden bool `json:"hidden,omitempty"`
	// Values are the values that were tried, and Brought those that were
	// brought for the guard, as it saw them. Rows are the rows or the
	// documents that were tried, the first of RowCount. A value the
	// reader may not read is not among them: Variables names it.
	Values    Values   `json:"values,omitempty"`
	Brought   Values   `json:"brought,omitempty"`
	Rows      []Values `json:"rows,omitempty"`
	RowCount  int      `json:"row_count,omitempty"`
	Variables []string `json:"variables,omitempty"`
	// LeftOut names the values that were too long to keep.
	LeftOut []string `json:"left_out,omitempty"`
	// Groups and SystemGroups are the groups that were asked for a user.
	Groups       *[]string `json:"groups,omitempty"`
	SystemGroups *[]string `json:"system_groups,omitempty"`
	// Key and Grant are what the caller proved itself with, when it no
	// longer holds.
	Key   string `json:"key,omitempty"`
	Grant string `json:"grant,omitempty"`
	// Times, on an entry that counts, is how many times the refusal of
	// the entry Of came again within its minute; with no Of, how many
	// refusals of the code the caller had past those written one by one,
	// on the document ID when they came in batches.
	Times int64 `json:"times,omitempty"`
	Of    int64 `json:"of,omitempty"`
}

// RefusalsFilter narrows the log of refusals. Class with ID is one
// document, Table one table; whoever may read it may ask. Every other
// question is a database administrator's.
type RefusalsFilter struct {
	By, Class, ID, Table, Command string
	Codes                         []string
	Since, Until                  time.Time
	After                         int64
	Limit                         int
}

// tried is what an entry keeps of the values, as it is written.
type tried struct {
	Values    map[string]json.RawMessage   `json:"values,omitempty"`
	Brought   map[string]json.RawMessage   `json:"brought,omitempty"`
	Rows      []map[string]json.RawMessage `json:"rows,omitempty"`
	RowCount  int                          `json:"row_count,omitempty"`
	Variables []string                     `json:"variables,omitempty"`
	LeftOut   []string                     `json:"left_out,omitempty"`
	Groups    *[]string                    `json:"groups,omitempty"`
	System    *[]string                    `json:"system_groups,omitempty"`
}

func (t *tried) empty() bool {
	return len(t.Values) == 0 && len(t.Brought) == 0 && t.RowCount == 0 && len(t.Variables) == 0 && len(t.LeftOut) == 0 && t.Groups == nil && t.System == nil
}

// keeping fills what an entry keeps: up to maxTried bytes of what was
// tried, and up to maxLeftOut of the names of what did not fit.
type keeping struct {
	tried
	left, names int
}

func (k *keeping) leaveOut(name string) {
	for _, have := range k.LeftOut {
		if have == name {
			return
		}
	}
	if size := len(name) + 3; size <= k.names {
		k.names -= size
		k.LeftOut = append(k.LeftOut, name)
	}
}

// takeAll keeps a list of names whole when it fits, so that no list is
// taken for a longer one, and otherwise names the list as left out.
func (k *keeping) takeAll(what string, names []string) bool {
	size := 0
	for _, name := range names {
		size += len(name) + 3
	}
	if size > k.left {
		k.leaveOut(what)
		return false
	}
	k.left -= size
	return true
}

// take keeps the values that fit, in the order of their names, and names
// the others.
func (k *keeping) take(given map[string]json.RawMessage) map[string]json.RawMessage {
	if len(given) == 0 {
		return nil
	}
	names := make([]string, 0, len(given))
	for name := range given {
		names = append(names, name)
	}
	sort.Strings(names)
	var out map[string]json.RawMessage
	for _, name := range names {
		size := len(name) + len(given[name]) + 4
		if given[name] == nil || size > k.left {
			k.leaveOut(shortened(name))
			continue
		}
		k.left -= size
		if out == nil {
			out = make(map[string]json.RawMessage, len(names))
		}
		out[name] = given[name]
	}
	return out
}

// asTexts are the values of a Go program as they are written; one that
// cannot be written is nil, and is left out by name.
func asTexts(values Values) map[string]json.RawMessage {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]json.RawMessage, len(values))
	for name, v := range values {
		text, err := json.Marshal(v)
		if err != nil {
			text = nil
		}
		out[name] = text
	}
	return out
}

// shortened is a name a caller gave, no longer than a name is.
func shortened(s string) string {
	return upTo(s, 200)
}

func upTo(s string, most int) string {
	if len(s) <= most {
		return s
	}
	return strings.ToValidUTF8(s[:most], "") + "…"
}

// secretTexts finds a key, a pass, a session's token or a link's in a
// text: a prefix, the id and the secret. The id stays and the secret
// goes, whatever member it was typed into (ADR-0136, item 7).
var secretTexts = regexp.MustCompile(`(fado[a-z]*_[0-9A-Z]{10}_)[0-9A-Z]{16,}`)

func withoutSecrets(s string) string {
	if !strings.Contains(s, "fado") {
		return s
	}
	return secretTexts.ReplaceAllString(s, "${1}…")
}

// kept is what the entry keeps of what was tried, "" when that is
// nothing. Of a batch of creates one of whose documents was refused it
// keeps that one, the place of which is one, from 1.
func (t *Tried) kept(brought, hidden Values, one int) string {
	k := keeping{left: maxTried, names: maxLeftOut}
	if t.Groups != nil && k.takeAll("groups", *t.Groups) {
		k.Groups = t.Groups
	}
	if t.System != nil && k.takeAll("system_groups", *t.System) {
		k.System = t.System
	}
	switch {
	case t.Values != nil:
		k.Values = k.take(asTexts(t.Values))
	case len(t.ValuesText) > 0:
		var given map[string]json.RawMessage
		if json.Unmarshal(t.ValuesText, &given) == nil {
			k.Values = k.take(given)
		}
	}
	if len(brought)+len(hidden) > 0 {
		all := asTexts(brought)
		if all == nil {
			all = map[string]json.RawMessage{}
		}
		for name, text := range asTexts(hidden) {
			all[name] = text
		}
		k.Brought = k.take(all)
	}
	row := func(given map[string]json.RawMessage) {
		k.RowCount++
		if k.left <= 0 || one > 0 && k.RowCount != one {
			return
		}
		if fits := k.take(given); fits != nil {
			k.Rows = append(k.Rows, fits)
		} else if len(given) > 0 {
			// Nothing of the row fits, and no later one is tried, so that
			// the rows kept are the first ones.
			k.left = 0
		}
	}
	for i, values := range t.Rows {
		if k.left <= 0 || one > 0 && i != one-1 {
			k.RowCount++
			continue
		}
		row(asTexts(values))
	}
	if len(t.RowsText) > 0 {
		dec := json.NewDecoder(strings.NewReader(string(t.RowsText)))
		if _, err := dec.Token(); err == nil {
			for dec.More() {
				var text json.RawMessage
				if dec.Decode(&text) != nil {
					break
				}
				var given map[string]json.RawMessage
				if k.left > 0 {
					_ = json.Unmarshal(text, &given)
					if t.RowsUnder != "" {
						under := given[t.RowsUnder]
						given = nil
						_ = json.Unmarshal(under, &given)
					}
				}
				row(given)
			}
		}
	}
	if len(t.Variables) > 0 && k.takeAll("variables", t.Variables) {
		k.Variables = t.Variables
	}
	if k.empty() {
		return ""
	}
	text, err := json.Marshal(&k.tried)
	if err != nil {
		return ""
	}
	return withoutSecrets(string(text))
}

// refusalRow is an entry on its way to the log.
type refusalRow struct {
	at                   int64
	by, kind, acts       string
	command, name        string
	change               bool
	class, id            string
	version              int64
	state                string
	table, user, group   string
	code, variable, path string
	classVersion         int
	hidden               bool
	tried                string
	key, grant           string
	times, of            int64
	seq                  int64
	// placed says that the document is there and was read, and ofBatch
	// that it is one of those a batch named.
	placed, ofBatch bool
	repeats         *againLater
}

func (r *refusalRow) args(seq int64) []any {
	flag := func(b bool) any {
		if b {
			return int64(1)
		}
		return nil
	}
	return []any{seq, r.at, r.by, nullText(r.kind), nullText(r.acts), nullText(r.command), flag(r.change), nullText(r.name), nullText(r.class), nullText(r.id),
		nullInt(r.version), nullText(r.state), nullText(r.table), nullText(r.user), nullText(r.group), r.code, nullText(r.variable), nullText(r.path),
		nullInt(int64(r.classVersion)), flag(r.hidden), nullText(r.tried), nullText(r.key), nullText(r.grant), nullInt(r.times), nullInt(r.of)}
}

// sealRefusal is the seal of an entry, after the seal of the one before.
func sealRefusal(prev []byte, r logRow) [sealSize]byte {
	h := sha256.New()
	h.Write(prev)
	h.Write([]byte(refusalSeal))
	h.Write(rowBytes(nil, "fado_refusals", r, leaveOfRefusal))
	var out [sealSize]byte
	h.Sum(out[:0])
	return out
}

// refusalCode is the code of an error a command was refused with, and
// the refusal itself when it is one of the store's; "" for an error that
// leaves no entry (ADR-0136, item 2): a command that could not be read,
// and a failure of the server.
func refusalCode(err error) (string, *Error) {
	var e *Error
	if errors.As(err, &e) {
		switch e.Code {
		case CodeStorage, CodeClosed, CodeBadMessage, CodeSecretUnavailable, CodeSignInRefused, CodeTooManyAttempts, "bad_json", "unknown_command", "internal", "busy", "timeout", "caller_left", "too_large":
			return "", nil
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return "", nil
		}
		return e.Code, e
	}
	var findings model.Diagnostics
	if errors.As(err, &findings) {
		return "bad_definition", nil
	}
	return "", nil
}

// refusalOf makes the entry of a refused command, without what is read
// of the document; nil when it leaves none.
func (s *Store) refusalOf(p Principal, t *Tried, err error) *refusalRow {
	at := takePlace(err)
	if p.ID == "" {
		// A caller nobody can name (item 2).
		return nil
	}
	code, e := refusalCode(err)
	if code == "" {
		return nil
	}
	clean := func(text string) string { return withoutSecrets(shortened(text)) }
	r := &refusalRow{at: s.now().Unix(), by: p.ID, kind: p.Kind, acts: clean(p.For), command: t.Command, change: t.Change, name: clean(t.Name), class: clean(t.Class),
		id: withoutSecrets(upTo(t.ID, 1000)), table: clean(t.Table), user: clean(t.User), group: clean(t.Group), code: code}
	var brought, hidden Values
	one := 0
	if e != nil {
		r.variable, r.path = clean(e.Variable), clean(e.Path)
		if e.Brought != nil {
			brought = *e.Brought
		}
		if at != nil {
			r.placed, r.version, r.state, r.classVersion, r.hidden, one = at.placed, at.version, at.state, at.classVersion, at.hidden, at.one
			if at.brought != nil {
				hidden = *at.brought
			}
			if at.path != "" {
				r.path = at.path
			}
		}
	}
	r.tried = t.kept(brought, hidden, one)
	return r
}

// readRefused reads what the refusal itself did not say: the class and
// the table under their own names, and the document as it stands.
func (s *Store) readRefused(ctx context.Context, p Principal, r *refusalRow) {
	if r.table != "" {
		if t, e := s.table(r.table); e == nil {
			r.table = t.def.Name
		}
	}
	if r.class == "" {
		return
	}
	c, e := s.class(r.class)
	if e != nil {
		return
	}
	r.class = c.cls.Name
	if r.classVersion == 0 {
		r.classVersion = c.cls.Version
	}
	if r.id == "" || r.placed || c.r.getCurrent == nil {
		return
	}
	vc, row, err := s.storedRow(ctx, c, r.id)
	if err != nil || row == nil {
		return
	}
	r.placed, r.version, r.state = true, row.version, row.state
	r.hidden = r.hidden || r.code == CodeUnknownDocument && !s.seesRow(c, vc, row, options{principal: p})
}

// KeepRefusal keeps the refusal of a command (ADR-0136): err is what the
// command was refused with, p who sent it. It answers why the entry
// could not be written, when it could not; the caller is refused all the
// same. A refusal that leaves no entry, and one that is counted with
// another, answer nil.
func (s *Store) KeepRefusal(ctx context.Context, p Principal, t Tried, err error) error {
	r := s.refusalOf(p, &t, err)
	if r == nil || !s.refusing.first(r) {
		return nil
	}
	// The entry is written whether or not the caller still waits.
	ctx = context.WithoutCancel(ctx)
	s.readRefused(ctx, p, r)
	missing := s.writeRefusals(ctx, r)
	if missing != nil {
		var e *Error
		if errors.As(err, &e) {
			e.place().missing = missing
		}
	}
	return missing
}

// KeepRefusalOf is KeepRefusal for a call of the Go API, whose caller is
// in its options.
func (s *Store) KeepRefusalOf(ctx context.Context, opts []Option, t Tried, err error) error {
	o := apply(opts)
	if t.ID == "" {
		t.ID = o.id
	}
	return s.KeepRefusal(ctx, o.principal, t, err)
}

// KeepMoves keeps the refusals of a batch of moves, an entry for each
// document that was refused, however many they are, and answers how many
// were. An id that no document has is no document: it is kept as the
// refusal of any other command is, and past the entries of its caller's
// minute it is counted, so that ids somebody makes up fill no disk.
func (s *Store) KeepMoves(ctx context.Context, p Principal, t Tried, moves []MoveOutcome) (int, error) {
	// The entries are written whether or not the caller still waits.
	ctx = context.WithoutCancel(ctx)
	refused := 0
	var missing error
	var rows []*refusalRow
	for i := range moves {
		if moves[i].Refusal == nil {
			continue
		}
		refused++
		if missing != nil {
			continue
		}
		t.ID = moves[i].ID
		r := s.refusalOf(p, &t, moves[i].Refusal)
		if r == nil {
			continue
		}
		s.readRefused(ctx, p, r)
		r.ofBatch = r.placed
		if !s.refusing.first(r) {
			continue
		}
		if rows = append(rows, r); len(rows) == refusalsAtOnce {
			missing = s.writeRefusals(ctx, rows...)
			rows = rows[:0]
		}
	}
	if len(rows) > 0 {
		missing = s.writeRefusals(ctx, rows...)
	}
	return refused, missing
}

// KeepMovesOf is KeepMoves for a call of the Go API.
func (s *Store) KeepMovesOf(ctx context.Context, opts []Option, t Tried, moves []MoveOutcome) error {
	for i := range moves {
		if moves[i].Refusal != nil {
			_, err := s.KeepMoves(ctx, apply(opts).principal, t, moves)
			return err
		}
	}
	return nil
}

// keepUnseen keeps the read of a document its caller may not see by a
// command that answers such a caller with an empty list, as it answers
// for an id no document has: the caller hears nothing new, and the read
// was refused all the same.
func (s *Store) keepUnseen(ctx context.Context, command string, c *class, id string, o options) {
	_, row, err := s.storedRow(ctx, c, id)
	if err != nil || row == nil {
		return
	}
	e := noDocument(c, id)
	at := e.place()
	at.placed, at.version, at.state, at.classVersion, at.hidden = true, row.version, row.state, c.cls.Version, true
	_ = s.KeepRefusal(ctx, o.principal, Tried{Command: command, Class: c.cls.Name, ID: id}, e)
}

// writeRefusals writes entries in one transaction of their own, each
// sealed after the one before.
func (s *Store) writeRefusals(ctx context.Context, rows ...*refusalRow) error {
	err := s.addRefusals(ctx, rows)
	for _, r := range rows {
		if r.repeats != nil {
			s.refusing.wrote(r, err == nil)
		}
	}
	return err
}

func (s *Store) addRefusals(ctx context.Context, rows []*refusalRow) error {
	if len(rows) == 0 {
		return nil
	}
	var seq int64
	if err := s.saveLog(ctx, len(rows), func(ctx context.Context, w *logTo) (err error) {
		seq, err = w.refusals(ctx, rows)
		return err
	}); err != nil {
		return logErr("write the log of refusals", err)
	}
	for i := len(rows) - 1; i >= 0; i-- {
		rows[i].seq = seq
		seq--
	}
	return nil
}

// refusals writes entries of the log of refusals, each sealed after the
// one before, and answers the number of the last. The one before the
// first is asked of the database once in a save: only the log's writer
// writes this log, and it holds the log's lock.
func (w *logTo) refusals(ctx context.Context, rows []*refusalRow) (int64, error) {
	last := &w.lastRefusal
	var prev []byte
	if last.known {
		prev = last.seal[:]
	} else {
		last.seq = 0
		if err := w.conn.QueryRowContext(ctx, "SELECT seq, seal FROM fado_refusals ORDER BY seq DESC LIMIT 1").Scan(&last.seq, &prev); err != nil && err != sql.ErrNoRows {
			return 0, err
		}
	}
	for _, r := range rows {
		last.seq++
		args := r.args(last.seq)
		last.seal = sealRefusal(prev, logRow{names: refusalCols, vals: args})
		prev, last.known = last.seal[:], true
		if _, err := w.ExecContext(ctx, insertRefusal, append(args, last.seal[:])...); err != nil {
			return 0, err
		}
	}
	return last.seq, nil
}

// Counting (ADR-0136, item 11).

// refusing counts the refusals that are not written one by one, under
// its own lock: the same refusal again within a minute, and the refusals
// past maxRefusalsAMinute, of a caller and of a caller on one document of
// its batches; and the sign-ins that are counted
// (signin.go). What waits is written when its minute is over, when the
// log is read, and when the database is closed.
type refusing struct {
	// flush is held while what was counted is written, so that Close
	// waits for the timer that took it out.
	flush   sync.Mutex
	mu      sync.Mutex
	same    map[[sha256.Size]byte]*againLater
	minutes map[whose]*minute
	signIns map[string]*countedSignIn
	timer   *time.Timer
	// wake writes what is due; it is set by the store when it opens.
	wake    func()
	stopped bool
}

// againLater is a refusal that was written, and how often it came again.
type againLater struct {
	key   [sha256.Size]byte
	row   refusalRow
	start int64
	last  int64
	times int64
	of    int64
}

// whose is who has the entries of a minute: a caller; a caller by a key
// that no longer holds, which is counted apart, so that whoever has the
// key takes no entry from the user whose key it was; and a caller on one
// document of a batch, by the command of the batch, which is counted
// apart too, so that a batch leaves an entry for each of its documents
// and takes none from the caller.
type whose struct {
	by      string
	gone    bool
	command string
	change  bool
	class   string
	id      string
}

// minute is one such minute: how many entries were made in it, and how
// many refusals of each code came past them.
type minute struct {
	start int64
	n     int
	kind  string
	over  map[string]*overCode
}

type overCode struct{ last, times int64 }

// first reports whether the entry is to be written now: it is not the
// same as one of the last minute, and there is room for it in the minute
// it belongs to. Otherwise it is counted.
func (g *refusing) first(r *refusalRow) bool {
	h := sha256.New()
	for _, part := range []string{r.by, r.acts, r.command, r.name, r.class, r.id, r.table, r.user, r.group, r.code, r.variable, r.path, r.key, r.grant, r.tried} {
		_, _ = io.WriteString(h, strconv.Itoa(len(part)))
		_, _ = io.WriteString(h, ":"+part)
	}
	var key [sha256.Size]byte
	h.Sum(key[:0])
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.stopped {
		return true
	}
	if g.same == nil {
		g.same, g.minutes = map[[sha256.Size]byte]*againLater{}, map[whose]*minute{}
	}
	if have := g.same[key]; have != nil && r.at < have.start+refusalMinute {
		have.times++
		have.last = r.at
		return false
	}
	if r.ofBatch && len(g.same) >= maxCounted {
		return true
	}
	if m := g.minute(r); m.n < maxRefusalsAMinute {
		m.n++
	} else {
		o := m.over[r.code]
		if o == nil {
			o = &overCode{}
			if m.over == nil {
				m.over = map[string]*overCode{}
			}
			m.over[r.code] = o
		}
		o.last = r.at
		o.times++
		return false
	}
	if old := g.same[key]; old != nil && old.times > 0 {
		// Its minute is over and its count is not written yet: it is kept
		// under another key until it is.
		moved := key
		moved[0] ^= byte(old.start) | 1
		moved[1] ^= byte(old.start >> 8)
		g.same[moved] = old
		old.key = moved
	}
	one := &againLater{key: key, row: *r, start: r.at, last: r.at}
	one.row.tried = ""
	g.same[key] = one
	r.repeats = one
	g.later()
	return true
}

// minute is the minute the entry belongs to, begun when there is none.
func (g *refusing) minute(r *refusalRow) *minute {
	of := whose{by: r.by, gone: r.key != "" || r.grant != ""}
	if r.ofBatch {
		of.command, of.change, of.class, of.id = r.command, r.change, r.class, r.id
	}
	m := g.minutes[of]
	if m == nil || r.at >= m.start+refusalMinute && len(m.over) == 0 {
		m = &minute{start: r.at, kind: r.kind}
		g.minutes[of] = m
	} else if r.at >= m.start+refusalMinute {
		// A minute that is over and not written yet goes on until it is.
		m.start, m.n = r.at, 0
	}
	return m
}

// wrote is told that the first entry of a refusal was written, or that
// it was not, after which the next one is tried again.
func (g *refusing) wrote(r *refusalRow, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if ok {
		// The entry that counts says what the first one says, but the
		// values.
		r.repeats.of, r.repeats.row = r.seq, *r
		r.repeats.row.tried, r.repeats.row.repeats = "", nil
		return
	}
	if g.same[r.repeats.key] == r.repeats && r.repeats.times == 0 {
		delete(g.same, r.repeats.key)
	}
}

// later makes sure that what is counted is written once its minute is
// over.
func (g *refusing) later() {
	if g.timer == nil && g.wake != nil && !g.stopped {
		g.timer = time.AfterFunc((refusalMinute+1)*time.Second, g.wake)
	}
}

// due takes out what is to be written: the counts whose minute is over
// at now, or all of them.
func (g *refusing) due(now int64, all bool) (rows []*refusalRow, signIns []*countedSignIn) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for key, one := range g.same {
		if !all && now < one.start+refusalMinute {
			continue
		}
		delete(g.same, key)
		if one.times == 0 {
			continue
		}
		r := one.row
		r.at, r.times, r.of, r.repeats = one.last, one.times, one.of, nil
		rows = append(rows, &r)
	}
	for of, m := range g.minutes {
		if !all && now < m.start+refusalMinute {
			continue
		}
		delete(g.minutes, of)
		for code, o := range m.over {
			rows = append(rows, &refusalRow{at: o.last, by: of.by, kind: m.kind, command: of.command, change: of.change, class: of.class, id: of.id, code: code, times: o.times})
		}
	}
	for key, one := range g.signIns {
		if !all && now <= one.until {
			continue
		}
		delete(g.signIns, key)
		if one.tries > 0 {
			signIns = append(signIns, one)
		}
	}
	sort.SliceStable(rows, func(a, b int) bool {
		if rows[a].at != rows[b].at {
			return rows[a].at < rows[b].at
		}
		return rows[a].of < rows[b].of
	})
	sort.SliceStable(signIns, func(a, b int) bool { return signIns[a].last < signIns[b].last })
	g.timer = nil
	if len(g.same)+len(g.minutes)+len(g.signIns) > 0 {
		g.later()
	}
	return rows, signIns
}

// keepCounts writes what was counted and is due, or all of it.
func (s *Store) keepCounts(ctx context.Context, all bool) {
	s.refusing.flush.Lock()
	defer s.refusing.flush.Unlock()
	rows, signIns := s.refusing.due(s.now().Unix(), all)
	for len(rows) > 0 {
		n := min(len(rows), refusalsAtOnce)
		_ = s.addRefusals(ctx, rows[:n])
		rows = rows[n:]
	}
	s.writeCountedSignIns(ctx, signIns)
}

// startRefusals lets what is counted be written when its minute is over.
func (s *Store) startRefusals() {
	s.refusing.mu.Lock()
	s.refusing.wake = func() { s.keepCounts(context.Background(), false) }
	s.refusing.mu.Unlock()
}

// stopRefusals writes what is counted and counts no more; Close calls it
// while the database is still open.
func (s *Store) stopRefusals() {
	g := &s.refusing
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		return
	}
	g.stopped = true
	if g.timer != nil {
		g.timer.Stop()
	}
	g.mu.Unlock()
	s.keepCounts(context.Background(), true)
}

// Reading.

// Refusals lists the log of refusals, oldest first (ADR-0136, item 8).
// Whoever may read a document reads the refused changes of it, asked for
// by its class and its id, with the values that were tried, but those
// under a variable they may not read; and whoever may read a table the
// refused changes of its rows. A database administrator reads every
// entry, refused reads among them, with the names of the variables and
// not the values: whoever runs the database does not read its documents.
func (s *Store) Refusals(ctx context.Context, f RefusalsFilter, opts ...Option) ([]Refusal, error) {
	about := ""
	var c *class
	if f.Class != "" {
		if found, e := s.class(f.Class); e == nil {
			c, about = found, found.cls.Name
		}
	}
	o, e := s.asked(ctx, opts, about)
	if e != nil {
		return nil, e
	}
	if o.principal.Outside {
		return nil, &Error{Code: CodeForbidden, Message: "a caller that talks to outsiders does not read what was refused"}
	}
	if f.ID != "" && f.Class == "" {
		return nil, hintf(CodeBadValue, "", "id names a document, and no class was given", "give the class of the document too")
	}
	if f.Limit < 0 || f.Limit > MaxRefusals {
		return nil, hintf(CodeBadValue, "", fmt.Sprintf("limit is %d; it is at most %d", f.Limit, MaxRefusals), "ask again from after, the seq of the last entry answered")
	}
	if !f.Since.IsZero() && !f.Until.IsZero() && !f.Until.After(f.Since) {
		return nil, hintf(CodeBadValue, "", "the period ends before it begins", "give an until that is after since, or leave one out")
	}
	view, e2 := s.refusalView(ctx, &f, c, o)
	if e2 != nil {
		return nil, e2
	}
	s.keepCounts(context.WithoutCancel(ctx), false)
	out, err := s.listRefusals(ctx, &f, view)
	if err != nil {
		return nil, err
	}
	if err := s.logRead(ctx, o, view.read); err != nil {
		return nil, err
	}
	return out, nil
}

// refusalView is what a reader of the log is shown: every entry or the
// refused changes alone, and the values or their names.
type refusalView struct {
	changes bool
	values  bool
	// hidden answers the variables the reader may not read, upper-cased,
	// for a document in the state an entry found it in; nil hides none.
	hidden func(state string) map[string]bool
	class  *class
	read   *readLog
}

func (s *Store) refusalView(ctx context.Context, f *RefusalsFilter, c *class, o options) (*refusalView, error) {
	admin := o.principal.in(GroupAdministrators)
	view := &refusalView{changes: !admin}
	switch {
	case f.Class != "" && f.ID != "":
		if c == nil {
			if admin {
				return view, nil
			}
			_, e := s.class(f.Class)
			return nil, e
		}
		f.Class = c.cls.Name
		vc, row, err := s.storedRow(ctx, c, f.ID)
		if err != nil {
			return nil, err
		}
		view.read = o.newRead("refusals", c)
		seen := false
		if row != nil {
			if seen, err = s.look(c, vc, row, o, view.read); err != nil && !admin {
				return nil, err
			}
		}
		if !seen {
			if admin {
				return view, nil
			}
			return nil, noDocument(c, f.ID)
		}
		view.values, view.class = true, c
		if o.passes(c) {
			if o.records(c) && c.rights != nil {
				ev := s.reader()
				s.noteRights(ev, c, vc, row, o, view.read)
				s.release(ev)
			}
			return view, nil
		}
		now := s.hiddenFor(c, vc, row, o)
		by := map[string]map[string]bool{row.state: now}
		view.hidden = func(state string) map[string]bool {
			if have, ok := by[state]; ok || state == "" {
				if state == "" {
					return now
				}
				return have
			}
			// What the reader may not read now, and what they could not
			// have read in the state the document was in.
			then := *row
			then.state = state
			all := map[string]bool{}
			for name := range now {
				all[name] = true
			}
			for name := range s.hiddenFor(c, vc, &then, o) {
				all[name] = true
			}
			by[state] = all
			return all
		}
		return view, nil
	case f.Table != "" && f.Class == "":
		t, e := s.table(f.Table)
		if e != nil {
			if admin {
				return view, nil
			}
			return nil, e
		}
		f.Table = t.def.Name
		past, e := s.tableRefusal(t, false, o, s.clock(o))
		if e != nil {
			if admin {
				return view, nil
			}
			return nil, e
		}
		view.values = true
		if past {
			view.read = &readLog{command: "refusals", table: t.def.Name, rules: []string{"/access/read"}, past: true}
		}
		return view, nil
	}
	if c != nil {
		f.Class = c.cls.Name
	}
	if !admin {
		e := hintf(CodeForbidden, "", who(o.principal)+" may not read every refusal",
			"whoever may read a document asks with its class and its id, and whoever may read a table with its name; the whole log is for the members of the system group "+GroupAdministrators)
		e.Path = "/system/" + GroupAdministrators
		return nil, e
	}
	return view, nil
}

func (s *Store) listRefusals(ctx context.Context, f *RefusalsFilter, view *refusalView) ([]Refusal, error) {
	var where []string
	var args []any
	add := func(cond string, arg ...any) {
		where = append(where, cond)
		args = append(args, arg...)
	}
	if view.changes {
		add("change = 1")
	}
	if f.After > 0 {
		add("seq > ?", f.After)
	}
	if f.By != "" {
		add("by_id = ?", f.By)
	}
	if f.Class != "" {
		add("class = ?", f.Class)
	}
	if f.ID != "" {
		add("doc_id = ?", f.ID)
	}
	if f.Table != "" {
		add("tbl = ?", f.Table)
	}
	if f.Command != "" {
		add("command = ?", f.Command)
	}
	if len(f.Codes) > 0 {
		codes := make([]any, len(f.Codes))
		for i, code := range f.Codes {
			codes[i] = code
		}
		add("code IN (?"+strings.Repeat(", ?", len(codes)-1)+")", codes...)
	}
	if !f.Since.IsZero() {
		add("at >= ?", f.Since.Unix())
	}
	if !f.Until.IsZero() {
		add("at < ?", f.Until.Unix())
	}
	limit := f.Limit
	if limit == 0 {
		limit = DefaultRefusals
	}
	text := "SELECT " + strings.Join(refusalCols, ", ") + " FROM fado_refusals"
	if len(where) > 0 {
		text += " WHERE " + strings.Join(where, " AND ")
	}
	text += " ORDER BY seq LIMIT " + strconv.Itoa(limit)
	rows, err := s.db.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, storageErr("read the log of refusals", err)
	}
	defer rows.Close()
	out := []Refusal{}
	for rows.Next() {
		var r Refusal
		var kind, acts, command, name, class, id, state, table, user, group, variable, path, kept, key, grant sql.NullString
		var change, version, classVersion, hidden, times, of sql.NullInt64
		if err := rows.Scan(&r.Seq, &r.At, &r.By, &kind, &acts, &command, &change, &name, &class, &id, &version, &state, &table, &user, &group,
			&r.Code, &variable, &path, &classVersion, &hidden, &kept, &key, &grant, &times, &of); err != nil {
			return nil, storageErr("read the log of refusals", err)
		}
		r.Kind, r.For, r.Command, r.Name, r.Class, r.ID, r.State = kind.String, acts.String, command.String, name.String, class.String, id.String, state.String
		r.Table, r.User, r.Group, r.Variable, r.Path, r.Key, r.Grant = table.String, user.String, group.String, variable.String, path.String, key.String, grant.String
		r.Version, r.ClassVersion, r.Hidden, r.Times, r.Of = version.Int64, int(classVersion.Int64), hidden.Int64 == 1, times.Int64, of.Int64
		if kept.String != "" {
			var t tried
			if err := json.Unmarshal([]byte(kept.String), &t); err != nil {
				return nil, &Error{Code: CodeStorage, Message: fmt.Sprintf("what the entry %d of the log of refusals tried cannot be read", r.Seq)}
			}
			view.show(&r, &t)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, storageErr("read the log of refusals", err)
	}
	return out, nil
}

// show gives the entry what its reader may read of what was tried: a
// value, or the name of its variable.
func (v *refusalView) show(r *Refusal, t *tried) {
	r.RowCount, r.LeftOut, r.Groups, r.SystemGroups = t.RowCount, t.LeftOut, t.Groups, t.System
	var hidden map[string]bool
	if v.hidden != nil {
		hidden = v.hidden(r.State)
	}
	named := map[string]bool{}
	for _, name := range t.Variables {
		named[name] = true
	}
	may := func(name string) bool {
		if !v.values {
			return false
		}
		if v.class == nil {
			return true
		}
		// A name the class does not have, or has no longer, has no right
		// that would let the reader see its value.
		if _, ok := v.class.byName[strings.ToUpper(name)]; !ok {
			return false
		}
		return !hidden[strings.ToUpper(name)]
	}
	shown := func(from map[string]json.RawMessage) Values {
		var out Values
		for name, text := range from {
			if !may(name) {
				named[name] = true
				continue
			}
			if out == nil {
				out = Values{}
			}
			out[name] = text
		}
		return out
	}
	r.Values, r.Brought = shown(t.Values), shown(t.Brought)
	for _, row := range t.Rows {
		if one := shown(row); one != nil {
			r.Rows = append(r.Rows, one)
		}
	}
	for name := range named {
		r.Variables = append(r.Variables, name)
	}
	sort.Strings(r.Variables)
}

// Keys and passes that no longer hold (ADR-0136, item 3).

// KeepGone keeps that a command came with a key or a pass that no longer
// holds and named its user once: a key that was revoked or has ended, or
// whose user is disabled, and the pass of a grant that ended or whose
// person or agent is disabled. A door calls it once it has refused the
// request, in the words of any key it does not know. A key nobody knows
// leaves nothing, nor does a pass that only came to its end, which a
// client renews.
func (s *Store) KeepGone(ctx context.Context, command, credential string) error {
	if !s.people.on {
		return nil
	}
	r := &refusalRow{at: s.now().Unix(), command: withoutSecrets(shortened(command)), code: "unauthenticated"}
	if id, sum, ok := splitToken(credential, keyPrefix); ok {
		s.people.mu.RLock()
		k := s.people.keys[id]
		var u *User
		if k != nil {
			u = s.people.users[k.User]
		}
		s.people.mu.RUnlock()
		if k == nil || u == nil || k.hash != sum || k.RevokedAt == 0 && !u.Disabled && (k.ends == 0 || r.at < k.ends) {
			return nil
		}
		r.by, r.kind, r.key = u.ID, u.Kind, k.ID
	} else if id, sum, ok := splitToken(credential, PassPrefix); ok {
		gr, held := s.gonePass(ctx, id, sum, r.at)
		if gr == nil || held {
			return nil
		}
		r.by, r.kind, r.grant = gr.User, ActorPerson, gr.ID
		if gr.Agent != "" {
			r.by, r.kind, r.acts = gr.Agent, ActorAgent, gr.User
		}
	} else {
		return nil
	}
	if !s.refusing.first(r) {
		return nil
	}
	return s.writeRefusals(context.WithoutCancel(ctx), r)
}

// gonePass finds the grant of a pass whose secret is right, and whether
// the grant holds; nil for a pass nobody knows.
func (s *Store) gonePass(ctx context.Context, id string, sum [sha256.Size]byte, now int64) (*Grant, bool) {
	gr := &Grant{}
	var hash []byte
	var ended int64
	err := s.db.QueryRowContext(ctx, "SELECT p.hash, g.id, g.user, g.agent, g.substitution, g.used_at, g.idle, g.ended_at FROM fado_passes p JOIN fado_grants g ON g.id = p.grant_id WHERE p.id = ? AND p.kind = ?", id, passAccess).
		Scan(&hash, &gr.ID, &gr.User, &gr.Agent, &gr.Substitution, &gr.UsedAt, &gr.idle, &ended)
	if err != nil || string(hash) != string(sum[:]) {
		return nil, false
	}
	return gr, ended == 0 && s.grantGone(ctx, gr, now) == ""
}
