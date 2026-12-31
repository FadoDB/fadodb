package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// theLog is the log as an administrator reads it.
func theLog(t *testing.T, s *Store, f LogFilter) *LogPage {
	t.Helper()
	page, err := s.Log(context.Background(), f, asSetup)
	if err != nil {
		t.Fatalf("%+v: %v", f, err)
	}
	return page
}

// line is an entry in one line, without its number and its moment.
func (e LogEntry) line() string {
	who := e.By
	if e.Kind != "" && e.Kind != ActorPerson {
		who += " (" + e.Kind + ")"
	}
	if e.For != "" {
		who += " for " + e.For
	}
	if e.As != "" {
		who += " as " + e.As
	}
	end := e.Outcome
	if e.Code != "" {
		end += " " + e.Code
	}
	if e.Times != 0 {
		end += fmt.Sprintf(" x%d", e.Times)
	}
	on := e.On
	if e.Version != 0 {
		on += fmt.Sprintf(" v%d", e.Version)
	}
	return strings.Join([]string{e.Log, who, e.What, on, end}, " | ")
}

// Every table the guard looks after is a log Log reads, so a log that
// nobody can see fails here (ADR-0139, item 11).
func TestEveryLogIsRead(t *testing.T) {
	var guarded, read []string
	for _, l := range guardedLogs {
		guarded = append(guarded, l.table)
	}
	for _, l := range logSources {
		read = append(read, l.tables...)
	}
	slices.Sort(guarded)
	slices.Sort(read)
	if !slices.Equal(guarded, read) {
		t.Errorf("the logs of the database are %v, and Log reads %v: a new log is a line in logSources", guarded, read)
	}
	if !slices.IsSorted(Logs()) {
		t.Errorf("the logs are not in the order of their names: %v", Logs())
	}
}

// A thing is called the same whether it was done or refused, by the
// command that does it: every name Log gives for a word of a log is a
// command, or the engine's own table of them has changed.
func TestTheWordsOfTheLogAreCommands(t *testing.T) {
	table, err := os.ReadFile("../command/table.go")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, words := range []map[string]string{eventCommands, groupCommands, rowCommands, changeCommands} {
		for _, command := range words {
			names = append(names, command)
		}
	}
	for _, kind := range []string{DefinitionClass, DefinitionSchema, DefinitionTable, DefinitionAction, DefinitionInlet, DefinitionApp, DefinitionWords} {
		names = append(names, "define_"+kind)
	}
	for _, kind := range []string{DefinitionClass, DefinitionTable, DefinitionApp, DefinitionWords} {
		names = append(names, "remove_"+kind)
	}
	for _, name := range append(names, EventSet, EventReset, EventRefresh) {
		if !strings.Contains(string(table), `Name: "`+name+`"`) {
			t.Errorf("Log says %s, and there is no such command", name)
		}
	}
}

// A day at a company, with something in every log: Log answers all of it,
// the newest first, each entry in one line, and none of the values.
func TestLogReadsEveryLog(t *testing.T) {
	const hush = "HUSH"
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	net := &fakeOutbound{connections: map[string][]string{"model": {"model.example"}}}
	server := newVault(map[string]string{"model/key": "k"})
	s := bankDatabase(t, Options{Outbound: net, Inbound: true, HostAnswersFor: true, Now: func() time.Time { return now },
		Secrets: func(ctx context.Context, connection, name string) (string, error) {
			if connection == "model" {
				return server.get(ctx, connection, name)
			}
			return secretsOfTheBank(ctx, connection, name)
		},
		SetSecret: server.put,
		Usage:     map[string]UsageOf{"model": {Counts: map[string]string{"tokens_in": "usage.input_tokens"}}}})
	begun := now.Add(10 * time.Second)
	var want []string
	// done is a step of the day, ten seconds after the one before, and the
	// lines it leaves, those of one second in the order of the logs.
	done := func(what func() error, refused string, lines ...string) {
		t.Helper()
		now = now.Add(10 * time.Second)
		err := what()
		var e *Error
		if errors.As(err, &e); (err != nil) != (refused != "") || e != nil && e.Code != refused {
			t.Fatalf("%v: %v, want the code %q", lines, err, refused)
		}
		want = append(lines, want...)
	}
	keep := func(by Principal, tried Tried, err error) error {
		if kept := s.KeepRefusal(ctx, by, tried, err); kept != nil {
			t.Fatal(kept)
		}
		return err
	}
	ann := Principal{ID: "ann", Kind: ActorPerson, Groups: []string{"finance"}}
	desk := Principal{ID: "desk", Kind: ActorAgent, For: "ann"}
	reader := Principal{ID: "carl", Kind: ActorPerson, System: []string{GroupContentAdministrators, GroupAnalysts}}

	done(func() error { _, err := s.DefineInlet(ctx, []byte(bankPaid), olgaBoth); return err }, "",
		"definitions | olga | define_inlet | inlet/bank.paid v1 | done")
	done(func() error { _, err := s.DefineAction(ctx, []byte(askModel), olgaBoth); return err }, "",
		"definitions | olga | define_action | action/model.ask v1 | done")
	note := fmt.Sprintf(askingNote, "Note", `"access": {"read": "USER() = \"ann\" OR ACTINGFOR() = \"ann\"", "create": "TRUE", "update": "TRUE", "delete": "TRUE", "transition": {"ask": "TRUE"}}, `)
	done(func() error { _, err := s.DefineClass(ctx, []byte(note), olgaBoth); return err }, "",
		"definitions | olga | define_class | class/Note v1 | done")
	done(func() error {
		_, err := s.DefineTable(ctx, []byte(`{"name": "Rate", "columns": {"code": "text", "rate": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}`), olgaBoth)
		return err
	}, "", "definitions | olga | define_table | table/Rate v1 | done")
	done(func() error {
		_, err := s.ImportRows(ctx, "Rate", []Values{{"code": "EUR", "rate": hush}}, As(ann))
		return err
	}, "", "table_changes | ann | import_rows | table/Rate | done")
	done(func() error { return s.SetSecret(ctx, "model", "key", hush, olgaBoth) }, "",
		"connection_changes | olga | set_secret | secret/model/key | done")
	done(func() error { _, err := s.CreateGroup(ctx, Group{Name: "night", Label: hush}, olgaBoth); return err }, "",
		"group_changes | olga | create_group | group/night | done")
	done(func() error {
		_, err := s.CreateUser(ctx, User{ID: "eve", Kind: ActorPerson, Name: hush}, olgaBoth)
		return err
	}, "",
		"user_changes | olga | create_user | user/eve | done")
	done(func() error { _, err := s.CreateKey(ctx, "eve", hush, "", olgaBoth); return err }, "",
		"user_changes | olga | create_key | user/eve | done")
	done(func() error {
		_, err := s.Create(ctx, "Note", Values{"question": hush}, As(ann), WithID("N/1"))
		return err
	}, "", "events | ann | create | Note/N/1 | done")
	done(func() error {
		_, err := s.Set(ctx, "Note", "N/1", Values{"question": hush + "?"}, As(desk))
		return err
	}, "",
		"events | desk (agent) for ann | set | Note/N/1 | done")
	done(func() error { _, err := s.Transition(ctx, "Note", "N/1", "ask", nil, As(ann)); return err }, "",
		"events | ann | ask | Note/N/1 | done")
	net.script(&fakeReply{Body: json.RawMessage(`{"text": "` + hush + `", "stop": "end", "usage": {"input_tokens": 5}}`)})
	done(func() error { _, err := s.Drain(ctx, olgaBoth); return err }, "",
		"events | ann | set | Note/N/1 | done", "events | ann | model.ask | Note/N/1 | done", "usage | ann | model.ask | connection/model | done")
	done(func() error { _, err := s.Get(ctx, "Note", "N/1", As(reader), Reason(hush)); return err }, "",
		"reads | carl | get | Note/N/1 | done")
	done(func() error { _, err := s.SQL(ctx, "SELECT '"+hush+"'", nil, As(reader)); return err }, "",
		"reads | carl | sql |  | done")
	done(func() error { _, err := s.SQL(ctx, "SELECT "+hush+" FROM nothing", nil, As(reader)); return err }, CodeBadValue,
		"reads | carl | sql |  | failed bad_value")
	done(func() error {
		_, err := s.Transition(ctx, "Note", "N/1", "ask", nil, As(desk))
		return keep(desk, Tried{Command: "transition", Change: true, Class: "Note", ID: "N/1", Name: "ask"}, err)
	}, CodeWrongState, "refusals | desk (agent) for ann | ask | Note/N/1 | refused wrong_state")
	done(func() error {
		_, err := s.CreateUser(ctx, User{ID: "mallory", Kind: ActorPerson}, As(ann))
		return keep(ann, Tried{Command: "create_user", Change: true, User: "mallory"}, err)
	}, CodeForbidden, "refusals | ann | create_user | user/mallory | refused forbidden")
	done(func() error {
		err := s.SetSecret(ctx, "model", "key", hush, As(ann))
		return keep(ann, Tried{Command: "set_secret", Change: true, Name: "model/key"}, err)
	}, CodeForbidden, "refusals | ann | set_secret | secret/model/key | refused forbidden")
	done(func() error {
		// Only a sandbox plays anybody (ADR-0137, item 23).
		s.sandboxOf = "acme"
		defer func() { s.sandboxOf = "" }()
		plays := desk
		plays.handed = true
		_, err := s.Play(ctx, plays, "eve", Tried{Command: "transition", Change: true, Class: "Note", ID: "N/1", Name: "ask", Values: Values{"question": hush}})
		return err
	}, "", "played | desk (agent) for ann as eve | ask | Note/N/1 | done")
	done(func() error { return s.keepSignIn(ctx, "ann", WayPassword, hush) }, "",
		"sign_ins |  | sign_in | user/ann | refused")
	done(func() error {
		s.writeCountedSignIns(ctx, []*countedSignIn{{user: "ann", way: WayPassword, address: hush, last: now.Unix(), tries: 3}})
		return nil
	}, "", "sign_ins |  | sign_in | user/ann | refused x3")
	done(func() error {
		s.NoteInletMessage(InletMessage{At: now.UnixMilli(), Inlet: "bank.paid", Status: MessageTaken, Document: "Invoice/FV/2026/11/0043"})
		return nil
	}, "", "inlet_messages |  | message | inlet/bank.paid | done")
	done(func() error {
		s.NoteInletMessage(InletMessage{At: now.UnixMilli() + 999, Inlet: "bank.paid", Status: MessageRefused, Code: "wrong_state"})
		return nil
	}, "", "inlet_messages |  | message | inlet/bank.paid | refused wrong_state")
	done(func() error { return s.Delete(ctx, "Note", "N/1", As(ann)) }, "",
		"events | ann | delete | Note/N/1 | done")
	done(func() error {
		return s.saveLog(ctx, 1, func(ctx context.Context, w *logTo) error {
			return s.noteLetGo(ctx, w, &keptLogs[0], goes{entries: 12, lastSeq: 12})
		})
	}, "", "let_go |  | let_go | log/reads | done x12")

	page := theLog(t, s, LogFilter{Since: begun})
	var got []string
	in := map[string]bool{}
	for _, e := range page.Entries {
		got, in[e.Log] = append(got, e.line()), true
		if e.At.Before(begun) || e.At.After(now) || e.At.Nanosecond() != 0 || (e.Seq == 0) != (e.Log == LogDefinitions) {
			t.Errorf("the moment or the number of %+v", e)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the log is\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, name := range Logs() {
		if !in[name] {
			t.Errorf("the day has nothing in %s", name)
		}
	}
	if text := dump(page); strings.Contains(text, hush) {
		t.Errorf("the log says a value:\n%s", text)
	}
	if page.Next != "" {
		t.Errorf("there is more after everything: %q", page.Next)
	}

	// What concerns a document, a class and a table, and what somebody did.
	for _, tc := range []struct {
		f    LogFilter
		want func(line string) bool
	}{
		{LogFilter{Class: "note", ID: "N/1"}, func(l string) bool {
			return strings.Contains(l, "| Note/N/1 |") || strings.HasPrefix(l, "usage |")
		}},
		{LogFilter{Class: "Note"}, func(l string) bool {
			return strings.Contains(l, "| Note/N/1 |") || strings.HasPrefix(l, "usage |") || strings.Contains(l, "| class/Note ")
		}},
		{LogFilter{Class: "Invoice", ID: "FV/2026/11/0043"}, func(l string) bool { return strings.HasSuffix(l, "inlet/bank.paid | done") }},
		{LogFilter{Table: "rate"}, func(l string) bool { return strings.Contains(l, "| table/Rate") }},
		{LogFilter{By: "ann"}, func(l string) bool { return strings.Contains(l, " | ann | ") }},
		{LogFilter{By: "ann", Logs: []string{LogUsage, LogRefusals}}, func(l string) bool {
			return strings.Contains(l, " | ann | ") && (strings.HasPrefix(l, "usage") || strings.HasPrefix(l, "refusals"))
		}},
		{LogFilter{Class: "Note", Table: "Rate"}, func(string) bool { return false }},
	} {
		tc.f.Since = begun
		var narrowed, all []string
		for _, e := range theLog(t, s, tc.f).Entries {
			narrowed = append(narrowed, e.line())
		}
		for _, l := range want {
			if tc.want(l) {
				all = append(all, l)
			}
		}
		if !reflect.DeepEqual(narrowed, all) {
			t.Errorf("%+v answers\n%s\nwant\n%s", tc.f, strings.Join(narrowed, "\n"), strings.Join(all, "\n"))
		}
	}
}

// Read page by page, the log is the log: whatever the size of a page, in
// one order, no entry twice and none left out, and none of those written
// while it is read. Every log has many entries in one second, and entries
// whose clock went back.
func TestLogPageByPage(t *testing.T) {
	ctx := context.Background()
	s, path := openStore(t, Options{})
	alteredOnPurpose(path)
	db := behind(t, path)
	defer db.Close()
	begin := start.Unix() + 1000
	random := rand.New(rand.NewPCG(1, 2))
	put := func(at int64) {
		t.Helper()
		n := random.IntN(1_000_000_000)
		blob := map[bool]string{false: "x'01'", true: "'x'::bytea"}[s.be.postgres]
		for _, stmt := range []string{
			fmt.Sprintf("INSERT INTO events (event_id, class, doc_id, kind, name, business_date, ts, actor_id) VALUES ('e%d', 'C', 'd', 'transition', 'go', 1, %d, 'u%d')", n, at, n%3),
			fmt.Sprintf("INSERT INTO fado_table_changes (event_id, table_key, kind, actor_id) VALUES ('%s0000000000000000', 'T', 'import', 'u%d')", idsFrom(time.Unix(at, 0)), n%3),
			fmt.Sprintf("INSERT INTO definitions (what, name, version, defined_at, defined_by) VALUES ('%s', '%c%d', %d, %d, 'u%d')", []string{"class", "table", "table removed"}[n%3], "aBcD"[n%4], n%5, n, at, n%3),
			fmt.Sprintf("INSERT INTO fado_group_changes (grp, what, at, by_id, by_kind, by_for, detail) VALUES ('g', 'changed', %d, 'u%d', '', '', '')", at, n%3),
			fmt.Sprintf("INSERT INTO fado_connection_changes (connection, what, at, by_id, by_kind, by_for, detail) VALUES ('c', 'limit_set', %d, 'u%d', '', '', '')", at, n%3),
			fmt.Sprintf("INSERT INTO fado_reads (at, by_id, by_kind, by_for, command, class, tbl, documents, rules, reason, statement, args, blob, failure) VALUES (%d, 'u%d', '', '', 'get', 'C', '', '[]', '[]', '', '', '', '', '')", at, n%3),
			fmt.Sprintf("INSERT INTO fado_refusals (seq, at, by_id, command, code, seal) SELECT coalesce(max(seq), 0) + 1, %d, 'u%d', 'get', 'no', %s FROM fado_refusals", at, n%3, blob),
			fmt.Sprintf("INSERT INTO fado_usage (seq, at, day, connection, secrets, what, action, app, class, document, by_id, by_kind, by_for) SELECT coalesce(max(seq), 0) + 1, %d, 1, 'c', '', '', 'a', '', 'C', 'C/d', 'u%d', '', '' FROM fado_usage", at, n%3),
			fmt.Sprintf("INSERT INTO fado_inlet_messages (at, inlet, status, code, document, took_ms) VALUES (%d, 'i', 'taken', '', 'C/d', 1)", at*1000+int64(n%1000)),
		} {
			if random.IntN(3) == 0 {
				continue
			}
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				t.Fatalf("%v\n%s", err, stmt)
			}
		}
	}
	for i := range 60 {
		at := begin + int64(i/8)
		switch {
		case i%17 == 0:
			at -= 5
		case i == 40:
			at = 7
		}
		put(at)
	}
	key := func(e LogEntry) string {
		return fmt.Sprintf("%s %d %s v%d %d", e.Log, e.Seq, e.On, e.Version, e.At.Unix())
	}
	later := begin + 100
	for _, f := range []LogFilter{{}, {By: "u1"}, {Class: "C"}, {Logs: []string{LogDefinitions}}, {Logs: []string{LogEvents, LogDefinitions}, Table: "T"},
		{Since: time.Unix(begin+2, 0), Until: time.Unix(begin+5, 0)}} {
		whole := f
		whole.Limit = MaxLog
		all := theLog(t, s, whole)
		if len(all.Entries) == 0 && f.Table == "" || all.Next != "" {
			t.Fatalf("%+v answers %d entries and more: %q", f, len(all.Entries), all.Next)
		}
		var want []string
		last := map[string]LogEntry{}
		for i, e := range all.Entries {
			want = append(want, key(e))
			if had, ok := last[e.Log]; ok && e.Seq != 0 && e.Seq >= had.Seq {
				t.Errorf("%+v: %s stands before %s", f, key(had), key(e))
			}
			last[e.Log] = e
			if i > 0 {
				// Where no clock went back the moments only fall, and in one
				// second the logs stand in the order of their names.
				had := all.Entries[i-1]
				if back := func(e LogEntry) bool {
					return e.At.Unix() < begin || e.At.Unix() <= begin+7 && had.At.Unix() <= begin+7
				}; !back(e) && !back(had) &&
					(e.At.After(had.At) || e.At.Equal(had.At) && e.Log < had.Log) {
					t.Errorf("%+v: %s stands before %s", f, key(had), key(e))
				}
				// An entry of 1970 stands among those written with it, two
				// thirds of the way through. The definitions have no order
				// but their moment.
				if e.At.Unix() == 7 && e.Log != LogDefinitions && i > len(all.Entries)*3/4 {
					t.Errorf("%+v: %s is entry %d of %d", f, key(e), i, len(all.Entries))
				}
			}
			if !f.Since.IsZero() && (e.At.Before(f.Since) || !e.At.Before(f.Until)) || f.By != "" && e.By != f.By {
				t.Errorf("%+v answers %+v", f, e)
			}
		}
		for _, size := range []int{1, 7, 50} {
			part := f
			part.Limit = size
			var got []string
			for {
				page := theLog(t, s, part)
				for _, e := range page.Entries {
					got = append(got, key(e))
				}
				if page.Next == "" {
					break
				}
				if len(page.Entries) != size {
					t.Fatalf("%+v: a page of %d with more after it", part, len(page.Entries))
				}
				part.After = page.Next
				if len(got) == size && f.Until.IsZero() {
					// Written while the log is read: it is on no page.
					later++
					put(later)
				}
			}
			if f.Until.IsZero() {
				// The entries of the round before are in the log by now.
				got = got[max(len(got)-len(want), 0):]
			}
			if !slices.Equal(got, want) {
				t.Errorf("%+v by %d answers %d entries, want %d:\n%s\nwant\n%s", f, size, len(got), len(want), strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		}
	}
}

// Who may read every log at once, and what is refused.
func TestLogIsRefused(t *testing.T) {
	ctx := context.Background()
	s, ids := acme(t)
	more := theLog(t, s, LogFilter{Limit: 1})
	if more.Next == "" {
		t.Fatal("the log has one entry")
	}
	other := theLog(t, s, LogFilter{Limit: 1, Logs: []string{LogEvents}})
	for name, tc := range map[string]struct {
		by   Principal
		f    LogFilter
		want string
	}{
		"nobody":                  {Principal{}, LogFilter{}, "forbidden /system/administrators"},
		"a person of the class":   {acmeEwa, LogFilter{Class: "SalaryReview", ID: ids["jan"]}, "forbidden /system/administrators"},
		"a content administrator": {acmeOlga, LogFilter{}, "forbidden /system/administrators"},
		"an analyst":              {acmeMarek, LogFilter{}, "forbidden /system/administrators"},
		"an administrator":        {acmeTomek, LogFilter{Class: "SalaryReview", ID: ids["jan"]}, ""},
		"a log there is not":      {acmeTomek, LogFilter{Logs: []string{"events", "letters"}}, "not_in_values /logs"},
		"a document of no class":  {acmeTomek, LogFilter{ID: "x"}, "bad_value "},
		"too many":                {acmeTomek, LogFilter{Limit: MaxLog + 1}, "bad_value "},
		"fewer than none":         {acmeTomek, LogFilter{Limit: -1}, "bad_value "},
		"a period of nothing":     {acmeTomek, LogFilter{Since: start, Until: start}, "bad_value "},
		"an after of its own":     {acmeTomek, LogFilter{After: "tomorrow"}, "bad_value /after"},
		"an after that is empty":  {acmeTomek, LogFilter{After: "e30"}, "bad_value /after"},
		"the after of others":     {acmeTomek, LogFilter{After: other.Next}, "bad_value /after"},
		"the after of more":       {acmeTomek, LogFilter{After: more.Next, Logs: []string{LogEvents}}, ""},
	} {
		page, err := s.Log(ctx, tc.f, As(tc.by))
		got := ""
		var e *Error
		if errors.As(err, &e) {
			got = e.Code + " " + e.Path
		} else if err != nil {
			got = err.Error()
		}
		if got != tc.want || (page == nil) != (tc.want != "") {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	// A step on a document Tomek may not read: who, when and which.
	page := theLog(t, s, LogFilter{Class: "SalaryReview", ID: ids["jan"]})
	if len(page.Entries) != 1 || page.Entries[0].line() != "events | hana | create | SalaryReview/"+ids["jan"]+" | done" {
		t.Errorf("Jan's review in the log: %s", dump(page))
	}
}

// The moment of an id, and the least id of a moment.
func TestTheMomentOfAnID(t *testing.T) {
	var g idGen
	for _, at := range []time.Time{start, start.Add(time.Millisecond), time.UnixMilli(1<<48 - 1)} {
		id := g.next(at)
		if got := idMoment(id); !got.Equal(at.Truncate(time.Millisecond)) {
			t.Errorf("%s was made at %s, and says %s", id, at, got)
		}
		if id < idsFrom(at) || id >= idsFrom(at.Add(time.Millisecond)) && at.UnixMilli() != 1<<48-1 {
			t.Errorf("%s is not between %s and the one after", id, idsFrom(at))
		}
	}
	for _, text := range []string{"", "x", strings.Repeat("u", 26)} {
		if got := idMoment(text); !got.IsZero() {
			t.Errorf("%q was made at %s", text, got)
		}
	}
}
