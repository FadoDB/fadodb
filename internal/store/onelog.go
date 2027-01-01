package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// One command over every log (ADR-0139, items 11 and 12). Each log keeps
// its own table and its own command; Log reads them all, puts their
// entries in one order, the newest first, and answers each in one shape:
// who did what, to what, when and how it ended. It never answers a value:
// neither what a document holds, nor what was tried, nor a reason, nor a
// statement.

// The logs, by the names Log knows them by.
const (
	LogConnectionChanges = "connection_changes"
	LogDefinitions       = "definitions"
	LogEvents            = "events"
	LogGroupChanges      = "group_changes"
	LogInletMessages     = "inlet_messages"
	LogLetGo             = "let_go"
	LogPlayed            = "played"
	LogReads             = "reads"
	LogRefusals          = "refusals"
	LogSignIns           = "sign_ins"
	LogTableChanges      = "table_changes"
	LogUsage             = "usage"
	LogUserChanges       = "user_changes"
)

// How what an entry tells of ended.
const (
	OutcomeDone    = "done"
	OutcomeRefused = "refused"
	OutcomeFailed  = "failed"
	// OutcomeIgnored is a message an inlet had nothing to do with.
	OutcomeIgnored = "ignored"
)

// The size of one answer of Log.
const (
	DefaultLog = 100
	MaxLog     = 1000
)

// LogEntry is one entry of one of the logs. Log and Seq find it again:
// the log it is in and its number there, 0 for a definition, which has a
// Version instead. By is who did it, of what Kind and For whom. What is
// the transition, the action, or the command that does such a thing,
// spelled the same whether it was done or refused. On is what it was done
// to: a document as Class/id, anything else as its kind and its name,
// such as user/jan. As is, in the log of what was played, the person By
// played. Times says of an entry that counts how often it came again, and
// of a log whose old entries were let go how many went.
type LogEntry struct {
	Log     string    `json:"log"`
	Seq     int64     `json:"seq,omitempty"`
	At      time.Time `json:"at"`
	By      string    `json:"by,omitempty"`
	Kind    string    `json:"kind,omitempty"`
	For     string    `json:"for,omitempty"`
	As      string    `json:"as,omitempty"`
	What    string    `json:"what"`
	On      string    `json:"on,omitempty"`
	Version int64     `json:"version,omitempty"`
	Outcome string    `json:"outcome"`
	Code    string    `json:"code,omitempty"`
	Times   int64     `json:"times,omitempty"`
}

// LogPage is an answer of Log: the entries, the newest first, and where
// to go on from, empty when there are no more.
type LogPage struct {
	Entries []LogEntry `json:"entries"`
	Next    string     `json:"next,omitempty"`
}

// LogFilter narrows Log. Every member is optional: Logs the logs, all of
// them when empty; By who did it; Class what concerns a class, and with
// ID one document of it; Table what concerns a table; Since and Until
// the period, from Since and before Until; Limit the most entries to
// answer, DefaultLog when 0, at most MaxLog; After the Next of the answer
// before, asked with the other members as they were.
type LogFilter struct {
	Logs                 []string
	By, Class, ID, Table string
	Since, Until         time.Time
	After                string
	Limit                int
}

// logSource is one of the logs, as Log reads it.
type logSource struct {
	name string
	// tables are what the log is kept in, the table of its entries first.
	// A test holds them, all together, to the tables the guard looks
	// after, so that no log is written that nobody can see.
	tables []string
	// seq numbers the entries, in the order they were written; "" for the
	// definitions, whose order is their moment.
	seq string
	// at is the moment in seconds since 1970, and unit what one second is
	// in the column a period is asked of.
	at, period string
	unit       int64
	// who are the columns of who did it: the id, the kind and for whom.
	who [3]string
	// says are the texts the entry is made of, and numbers two numbers.
	says    []string
	numbers [2]string
	// tell writes the entry from them.
	tell func(s *Store, r *logRead, e *LogEntry)
}

const (
	// logTexts is how many texts of a log one row of the statement
	// carries.
	logTexts = 8
	// logAhead is how many entries more than an answer holds are asked of
	// each log: one says whether there are more, and all of them where an
	// entry stands whose clock was wrong.
	logAhead = 20
)

// logRead is a row of the statement of Log. stands is the moment it
// stands at among the entries of the other logs: its own, unless the
// clock was wrong when it was written.
type logRead struct {
	log     int
	seq, at int64
	stands  int64
	who     [3]sql.NullString
	says    [logTexts]sql.NullString
	numbers [2]sql.NullInt64
}

func (r *logRead) text(i int) string { return r.says[i].String }

// logSources are the logs in the order of their names, which is the order
// of two entries of one second.
var logSources = []logSource{
	{name: LogConnectionChanges, tables: []string{"fado_connection_changes"}, seq: "seq", at: "at", period: "at", unit: 1,
		who: byColumns, says: []string{"what", "connection", "detail"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.What, e.On = commandOf(changeCommands, r.text(0)), "connection/"+r.text(1)
			if r.text(0) == ConnectionSecretSet || r.text(0) == ConnectionSecretRemoved {
				var said struct{ Secret string }
				if json.Unmarshal([]byte(r.text(2)), &said) == nil && said.Secret != "" {
					e.On = "secret/" + r.text(1) + "/" + said.Secret
				}
			}
		}},
	{name: LogDefinitions, tables: []string{"definitions"}, at: "defined_at", period: "defined_at", unit: 1,
		who: [3]string{"defined_by", "defined_kind", "defined_for"}, says: []string{"what", "name"}, numbers: [2]string{"version"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			kind, removed := strings.CutSuffix(r.text(0), removedSuffix)
			e.What, e.On, e.Version = "define_"+kind, kind+"/"+r.text(1), r.numbers[0].Int64
			if removed {
				e.What = "remove_" + kind
			}
		}},
	{name: LogEvents, tables: []string{"events", "event_docs"}, seq: "rowid", at: "ts", period: "ts", unit: 1,
		who: [3]string{"actor_id", "actor_kind", "actor_for"}, says: []string{"kind", "name", "class", "doc_id", "CASE WHEN kind = '" + EventActionFailed + "' THEN coalesce(code, '') ELSE '' END"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.What, e.On = r.text(1), r.text(2)+"/"+r.text(3)
			if e.What == "" {
				e.What = commandOf(eventCommands, r.text(0))
			}
			if r.text(0) == EventActionFailed {
				e.Outcome, e.Code = OutcomeFailed, r.text(4)
			}
		}},
	{name: LogGroupChanges, tables: []string{"fado_group_changes"}, seq: "seq", at: "at", period: "at", unit: 1,
		who: byColumns, says: []string{"what", "grp"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.What, e.On = commandOf(groupCommands, r.text(0)), "group/"+r.text(1)
		}},
	{name: LogInletMessages, tables: []string{"fado_inlet_messages"}, seq: "seq", at: "at / 1000", period: "at", unit: 1000,
		says: []string{"inlet", "status", "code"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.What, e.On, e.Code = "message", "inlet/"+r.text(0), r.text(2)
			if status := r.text(1); status != MessageTaken {
				e.Outcome = status
			}
		}},
	{name: LogLetGo, tables: []string{"fado_let_go"}, seq: "seq", at: "at", period: "at", unit: 1,
		// Nobody did it: the time of the log was over.
		says: []string{"log"}, numbers: [2]string{"entries"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.What, e.On, e.Times = LogLetGo, "log/"+r.text(0), r.numbers[0].Int64
		}},
	{name: LogPlayed, tables: []string{"fado_played", "fado_played_events"}, seq: "seq", at: "at", period: "at", unit: 1,
		// How the command ended is in the log it wrote, or was refused in.
		who: byColumns, says: []string{"command", "name", "class", "doc_id", "tbl", "user_id", "grp", "person"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.As = r.text(7)
			e.sent(r)
		}},
	{name: LogReads, tables: []string{"fado_reads"}, seq: "seq", at: "at", period: "at", unit: 1,
		// The documents of an entry can be thousands: a list that long
		// names no one document, and is not read.
		who: byColumns, says: []string{"command", "class", "tbl", "CASE WHEN length(documents) < 1000 THEN documents ELSE '' END", "blob", "failure"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.What = r.text(0)
			var documents []string
			switch {
			case r.text(2) != "":
				e.On = "table/" + r.text(2)
			case r.text(1) == "" && r.text(4) != "":
				e.On = "file/" + r.text(4)
			case json.Unmarshal([]byte(r.text(3)), &documents) == nil && len(documents) == 1:
				e.On = r.text(1) + "/" + documents[0]
			default:
				e.On = r.text(1)
			}
			if r.text(5) != "" {
				e.Outcome, e.Code = OutcomeFailed, r.text(5)
			}
		}},
	{name: LogRefusals, tables: []string{"fado_refusals"}, seq: "seq", at: "at", period: "at", unit: 1,
		who: byColumns, says: []string{"command", "name", "class", "doc_id", "tbl", "user_id", "grp", "code"}, numbers: [2]string{"times"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.Outcome, e.Code, e.Times = OutcomeRefused, r.text(7), r.numbers[0].Int64
			e.sent(r)
		}},
	{name: LogSignIns, tables: []string{"fado_sign_ins", "fado_sign_in_tries"}, seq: "seq", at: "at", period: "at", unit: 1,
		who: [3]string{"user"}, numbers: [2]string{"ok", "(SELECT tries FROM fado_sign_in_tries t WHERE t.seq = fado_sign_ins.seq)"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.What, e.Times = "sign_in", r.numbers[1].Int64
			if e.By != "" {
				e.On = "user/" + e.By
			}
			if r.numbers[0].Int64 == 0 {
				// Somebody gave the name of the user; who it was is not
				// known.
				e.By, e.Outcome = "", OutcomeRefused
			}
		}},
	{name: LogTableChanges, tables: []string{"fado_table_changes"}, seq: "seq", period: "event_id",
		who: [3]string{"actor_id", "actor_kind", "actor_for"}, says: []string{"kind", "table_key", "event_id"},
		tell: func(s *Store, r *logRead, e *LogEntry) {
			e.What, e.On = commandOf(rowCommands, r.text(0)), "table/"+r.text(1)
			if t, refusal := s.table(r.text(1)); refusal == nil {
				e.On = "table/" + t.def.Name
			}
		}},
	{name: LogUsage, tables: []string{"fado_usage", "fado_usage_counts"}, seq: "seq", at: "at", period: "at", unit: 1,
		who: byColumns, says: []string{"action", "connection"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.What, e.On = r.text(0), "connection/"+r.text(1)
		}},
	{name: LogUserChanges, tables: []string{"fado_user_changes"}, seq: "seq", at: "at", period: "at", unit: 1,
		who: byColumns, says: []string{"what", "user"},
		tell: func(_ *Store, r *logRead, e *LogEntry) {
			e.What, e.On = commandOf(changeCommands, r.text(0)), "user/"+r.text(1)
		}},
}

// sent writes what a command was and what it was sent about, from the
// first seven texts of a log that keeps commands as they were sent.
func (e *LogEntry) sent(r *logRead) {
	e.What = r.text(0)
	_, kind, _ := strings.Cut(e.What, "_")
	name := r.text(1)
	if e.What == "transition" || e.What == "transition_many" {
		if name != "" {
			e.What = name
		}
		kind, name = "", ""
	}
	switch {
	case r.text(2) != "" && r.text(3) != "":
		e.On = r.text(2) + "/" + r.text(3)
	case r.text(2) != "" && kind == DefinitionClass:
		e.On = "class/" + r.text(2)
	case r.text(2) != "":
		e.On = r.text(2)
	case r.text(4) != "":
		e.On = "table/" + r.text(4)
	case r.text(5) != "":
		e.On = "user/" + r.text(5)
	case r.text(6) != "":
		e.On = "group/" + r.text(6)
	case name != "" && kind != "":
		e.On = kind + "/" + name
	default:
		e.On = name
	}
}

var byColumns = [3]string{"by_id", "by_kind", "by_for"}

// The commands behind the words the logs are written in, so that a thing
// is called the same whether it was done or refused: the log of refusals
// keeps the command. A word that is not here is of something no command
// does, such as a passkey that was added, and stays as it is.
var (
	eventCommands = map[string]string{EventCreated: "create", EventDeleted: "delete", EventMigrated: "migrate", EventCommented: "comment", EventImported: "import_app"}
	groupCommands = map[string]string{"created": "create_group", "changed": "set_group", "removed": "remove_group"}
	rowCommands   = map[string]string{ChangeImport: "import_rows", ChangeReplace: "import_rows", ChangeDelete: "delete_rows", ChangeDefine: "define_table"}
	// changeCommands are those of the changes to users and connections.
	// Two are of commands that went with passwords (ADR-0088, item 11,
	// step 4): a log of a database made before still names them so.
	changeCommands = map[string]string{UserCreated: "create_user", UserChanged: "set_user", KeyCreated: "create_key", KeyRevoked: "revoke_key",
		passwordLinkMade: "create_password_link", secondStepCleared: "clear_second_step", InvitationMade: "create_invitation", InvitationWithdrawn: "withdraw_invitation",
		PasskeyRemoved: "remove_passkey", PhoneAdded: "add_phone", PhoneRemoved: "remove_phone", ChannelsChanged: "set_channels",
		ConnectionSecretSet: "set_secret", ConnectionSecretsUsed: "set_connection", ConnectionLimitSet: "set_connection", ConnectionSecretRemoved: "remove_secret"}
)

// commandOf is the command of a word, and the word when it has none.
func commandOf(commands map[string]string, word string) string {
	if command := commands[word]; command != "" {
		return command
	}
	return word
}

// logPlace is where in one log an answer goes on: with the entry Seq, or
// in the definitions with the one of these four, and those before it. The
// zero place is that of a log with nothing left.
type logPlace struct {
	Seq     int64  `json:"s,omitempty"`
	At      int64  `json:"a,omitempty"`
	What    string `json:"w,omitempty"`
	Name    string `json:"n,omitempty"`
	Version int64  `json:"v,omitempty"`
}

// readPlaces reads the after of a filter.
func readPlaces(after string) (map[string]logPlace, *Error) {
	if after == "" {
		return nil, nil
	}
	var places map[string]logPlace
	text, err := base64.RawURLEncoding.DecodeString(after)
	if err == nil {
		err = json.Unmarshal(text, &places)
	}
	if err != nil || len(places) == 0 {
		e := hintf(CodeBadValue, "", "after is no place in the logs", "give the next of the answer before, as it was")
		e.Path = "/after"
		return nil, e
	}
	return places, nil
}

// askedLogs are the places in logSources of the logs a filter names, all
// of them for none.
func askedLogs(names []string) ([]int, *Error) {
	var asked []int
	for i, l := range logSources {
		if len(names) == 0 || slices.Contains(names, l.name) {
			asked = append(asked, i)
		}
	}
	for _, name := range names {
		if !slices.Contains(Logs(), name) {
			e := hintf(CodeNotInValues, "", "there is no log "+strconv.Quote(name), "the logs are "+strings.Join(Logs(), ", "))
			e.Path = "/logs"
			return nil, e
		}
	}
	return asked, nil
}

// Logs are the names of the logs, in the order of their names.
func Logs() []string {
	names := make([]string, len(logSources))
	for i, l := range logSources {
		names[i] = l.name
	}
	return names
}

// Log reads every log of the database, or the ones named, as one: the
// newest entry first, each with who did what, to what, when and how it
// ended, and never a value (ADR-0139, item 11). The entries of one log
// stand in the order they were written, also where a clock was set back.
// Most logs keep the second and no less, so entries of two logs in one
// second stand in the order of the logs' names. It is a database
// administrator's, who sees of a document they may not read which step
// was taken, by whom and when.
//
// Each answer is of one moment. Its Next goes on from there: an entry
// written meanwhile is in none of the pages that follow, and none is in
// two of them.
func (s *Store) Log(ctx context.Context, f LogFilter, opts ...Option) (*LogPage, error) {
	o, e := s.asked(ctx, opts, "")
	if e != nil {
		return nil, e
	}
	if !o.principal.in(GroupAdministrators) {
		e := hintf(CodeForbidden, "", who(o.principal)+" may not read every log",
			"log is for the members of the system group "+GroupAdministrators+"; whoever may read a document reads its history and its events, and what was refused on it with refusals")
		e.Path = "/system/" + GroupAdministrators
		return nil, e
	}
	if f.ID != "" && f.Class == "" {
		return nil, hintf(CodeBadValue, "", "id names a document, and no class was given", "give the class of the document too")
	}
	if f.Limit < 0 || f.Limit > MaxLog {
		return nil, hintf(CodeBadValue, "", fmt.Sprintf("limit is %d; it is at most %d", f.Limit, MaxLog), "ask again with after, the next of the answer before")
	}
	if !f.Since.IsZero() && !f.Until.IsZero() && !f.Until.After(f.Since) {
		return nil, hintf(CodeBadValue, "", "the period ends before it begins", "give an until that is after since, or leave one out")
	}
	if f.Limit == 0 {
		f.Limit = DefaultLog
	}
	logs, e := askedLogs(f.Logs)
	if e != nil {
		return nil, e
	}
	places, e := readPlaces(f.After)
	if e != nil {
		return nil, e
	}
	if f.Class != "" {
		if c, e := s.class(f.Class); e == nil {
			f.Class = c.cls.Name
		}
	}
	if f.Table != "" {
		if t, e := s.table(f.Table); e == nil {
			f.Table = t.def.Name
		}
	}
	// What waits in memory is written first: the refusals and the sign-ins
	// that are counted, and the messages of the inlets.
	s.keepCounts(context.WithoutCancel(ctx), false)
	s.flushInletLog(ctx)

	var parts []string
	var args []any
	for _, i := range logs {
		l := &logSources[i]
		place, known := places[l.name]
		if places != nil && !known {
			e := hintf(CodeBadValue, "", "after is of another question: it says nothing of the log "+l.name, "ask on with the same members as before, and only another after")
			e.Path = "/after"
			return nil, e
		}
		if known && place == (logPlace{}) {
			continue
		}
		if text, given, can := s.logQuery(i, &f, place); can {
			parts, args = append(parts, text), append(args, given...)
		}
	}
	page := &LogPage{Entries: []LogEntry{}}
	if len(parts) == 0 {
		return page, nil
	}
	found, err := s.readLogs(ctx, strings.Join(parts, " UNION ALL "), args)
	if err != nil {
		return nil, err
	}
	left := 0
	for _, rows := range found {
		left += len(rows)
	}
	for ; left > 0 && len(page.Entries) < f.Limit; left-- {
		// The newest of the entries that are next in their logs; of two of
		// one second the one of the log that is named first.
		first := -1
		for i, rows := range found {
			if len(rows) > 0 && (first < 0 || rows[0].stands > found[first][0].stands) {
				first = i
			}
		}
		r := &found[first][0]
		found[first] = found[first][1:]
		l := &logSources[r.log]
		entry := LogEntry{Log: l.name, Seq: r.seq, At: time.Unix(r.at, 0).UTC(), By: r.who[0].String, Kind: r.who[1].String, For: r.who[2].String, Outcome: OutcomeDone}
		l.tell(s, r, &entry)
		page.Entries = append(page.Entries, entry)
	}
	if left == 0 {
		return page, nil
	}
	// More entries were asked of each log than an answer holds, so a log
	// that has none left here has no more.
	next := map[string]logPlace{}
	for _, i := range logs {
		var place logPlace
		if len(found[i]) > 0 {
			place = found[i][0].place()
		}
		next[logSources[i].name] = place
	}
	text, err := json.Marshal(next)
	if err != nil {
		return nil, &Error{Code: CodeStorage, Message: "write where the logs go on: " + err.Error()}
	}
	page.Next = base64.RawURLEncoding.EncodeToString(text)
	return page, nil
}

// place is where an answer goes on that begins with the row.
func (r *logRead) place() logPlace {
	if logSources[r.log].seq == "" {
		return logPlace{At: r.at, What: r.text(0), Name: r.text(1), Version: r.numbers[0].Int64}
	}
	return logPlace{Seq: r.seq}
}

// logQuery is the part of the statement that reads one log: its newest
// entries the filter lets through, from the place on, some more than an
// answer holds. false is a log that can hold no such entry.
func (s *Store) logQuery(i int, f *LogFilter, place logPlace) (string, []any, bool) {
	l := &logSources[i]
	var where []string
	var args []any
	add := func(cond string, arg ...any) {
		where = append(where, cond)
		args = append(args, arg...)
	}
	if !s.logConcerns(l, f, add) {
		return "", nil, false
	}
	order := l.seq + " DESC"
	switch {
	case l.seq == "":
		order = "defined_at DESC, what DESC, name DESC, version DESC"
		if place != (logPlace{}) {
			add("(defined_at < ? OR defined_at = ? AND (what < ? OR what = ? AND (name < ? OR name = ? AND version <= ?)))",
				place.At, place.At, place.What, place.What, place.Name, place.Name, place.Version)
		}
	case place.Seq > 0:
		add(l.seq+" <= ?", place.Seq)
	}
	if !f.Since.IsZero() {
		add(l.period+" >= ?", l.moment(f.Since))
	}
	if !f.Until.IsZero() {
		add(l.period+" < ?", l.moment(f.Until))
	}
	from := l.tables[0]
	if l.fromEnd(f) {
		from += s.be.unindexed()
	}
	cols := []string{strconv.Itoa(i), orElse(l.seq, "0"), orElse(l.at, "0")}
	for _, c := range l.who {
		cols = append(cols, orElse(c, "''"))
	}
	for n := range logTexts {
		if n < len(l.says) {
			cols = append(cols, l.says[n])
		} else {
			cols = append(cols, "''")
		}
	}
	for _, c := range l.numbers {
		cols = append(cols, orElse(c, "0"))
	}
	text := "SELECT " + strings.Join(cols, ", ") + " FROM " + from
	if len(where) > 0 {
		text += " WHERE " + strings.Join(where, " AND ")
	}
	return "SELECT * FROM (" + text + " ORDER BY " + order + " LIMIT " + strconv.Itoa(f.Limit+logAhead) + ") AS log_" + strconv.Itoa(i), args, true
}

func orElse(column, otherwise string) string {
	if column == "" {
		return otherwise
	}
	return column
}

// moment is a moment as the log keeps it: in seconds, in milliseconds,
// or as the beginning of an id.
func (l *logSource) moment(t time.Time) any {
	if l.unit == 0 {
		return idsFrom(t)
	}
	if l.unit == 1000 {
		return t.UnixMilli()
	}
	return t.Unix()
}

// logConcerns adds what the filter asks of who did it and what it was
// done to. false is a log that says nothing of it.
func (s *Store) logConcerns(l *logSource, f *LogFilter, add func(string, ...any)) bool {
	if f.By != "" {
		if l.who[0] == "" {
			return false
		}
		add(l.who[0]+" = ?", f.By)
		if l.name == LogSignIns {
			add("ok = 1")
		}
	}
	if f.Class != "" {
		document := f.Class + "/" + f.ID
		switch l.name {
		case LogEvents, LogPlayed, LogRefusals:
			add("class = ?", f.Class)
			if f.ID != "" {
				add("doc_id = ?", f.ID)
			}
		case LogReads:
			add("class = ?", f.Class)
			if f.ID != "" {
				add("EXISTS (SELECT 1 FROM "+s.be.jsonEach("documents", "d")+" WHERE d.value = ?)", f.ID)
			}
		case LogUsage:
			if f.ID == "" {
				add("class = ?", f.Class)
			} else {
				add("document = ?", document)
			}
		case LogInletMessages:
			if f.ID == "" {
				add("substr(document, 1, "+strconv.Itoa(utf8.RuneCountInString(document))+") = ?", document)
			} else {
				add("document = ?", document)
			}
		case LogDefinitions:
			if f.ID != "" {
				return false
			}
			add("what IN (?, ?) AND name = ?", DefinitionClass, DefinitionClass+removedSuffix, f.Class)
		default:
			return false
		}
	}
	if f.Table != "" {
		switch l.name {
		case LogTableChanges:
			add("table_key = ?", strings.ToUpper(f.Table))
		case LogPlayed, LogReads, LogRefusals:
			add("tbl = ?", f.Table)
		case LogDefinitions:
			add("what IN (?, ?) AND name = ?", DefinitionTable, DefinitionTable+removedSuffix, f.Table)
		default:
			return false
		}
	}
	return true
}

// fromEnd says that a log is read from its end and by no index, where
// SQLite would take the index of what the filter names and sort all it
// finds: the events of a class, say, which may be nearly all of them.
func (l *logSource) fromEnd(f *LogFilter) bool {
	switch l.name {
	case LogEvents:
		return f.ID == ""
	case LogRefusals:
		return f.Class != "" && f.ID == "" && f.By == "" && f.Table == ""
	case LogUsage, LogInletMessages:
		return true
	}
	return false
}

// readLogs runs the statement of Log and answers the rows of each log in
// the order they came, by the log's place in logSources.
func (s *Store) readLogs(ctx context.Context, text string, args []any) ([][]logRead, error) {
	rows, err := s.db.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, storageErr("read the logs", err)
	}
	defer rows.Close()
	found := make([][]logRead, len(logSources))
	var r logRead
	into := []any{&r.log, &r.seq, &r.at, &r.who[0], &r.who[1], &r.who[2]}
	for i := range r.says {
		into = append(into, &r.says[i])
	}
	into = append(into, &r.numbers[0], &r.numbers[1])
	for rows.Next() {
		if err := rows.Scan(into...); err != nil {
			return nil, storageErr("read the logs", err)
		}
		if logSources[r.log].at == "" {
			// The moment of a change of a table's rows is in its id.
			r.at = idMoment(r.text(2)).Unix()
		}
		found[r.log] = append(found[r.log], r)
	}
	if err := rows.Err(); err != nil {
		return nil, storageErr("read the logs", err)
	}
	// An entry is no older than the ones written before it, whatever its
	// clock said. By its own moment alone, one entry of 1970 would hold
	// back every older one of its log until the other logs have ended.
	for _, of := range found {
		for i := len(of) - 1; i >= 0; i-- {
			of[i].stands = of[i].at
			if i+1 < len(of) {
				of[i].stands = max(of[i].at, of[i+1].stands)
			}
		}
	}
	return found, nil
}
