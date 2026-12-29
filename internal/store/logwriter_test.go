package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// holdLog keeps the log's writer from its turn until the answer is
// called: on SQLite the turn is the store's one writer's, on Postgres
// the lock on fado_log_writer, which another program can hold.
func holdLog(t *testing.T, s *Store, path string) (release func()) {
	t.Helper()
	if testPath == nil {
		s.mu.Lock()
		return sync.OnceFunc(s.mu.Unlock)
	}
	other := behind(t, path)
	theirs, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := theirs.Exec(`LOCK TABLE fado_log_writer IN EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	return sync.OnceFunc(func() {
		theirs.Rollback()
		other.Close()
	})
}

// waitForLog waits until n callers wait for the save of another.
func waitForLog(t *testing.T, s *Store, n int) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(time.Millisecond) {
		s.log.mu.Lock()
		busy, waiting := s.log.busy, len(s.log.waiting)
		s.log.mu.Unlock()
		if busy && waiting == n {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("somebody saves: %v, and %d wait; %d were to", busy, waiting, n)
		}
	}
}

// aStatement is the entry of a statement of Marek's.
func aStatement(text string) *readLog {
	return &readLog{command: "sql", sql: true, statement: text, past: true}
}

// Entries that come while one is being saved are saved together, in one
// transaction, and each caller is answered when its own is there
// (ADR-0139, item 4).
func TestLog_WhatWaitsIsSavedTogether(t *testing.T) {
	ctx := context.Background()
	s, path := openStore(t, Options{})
	release := holdLog(t, s, path)
	defer release()
	const callers = 25
	// How many callers each save took along, as its first entry sees it.
	var saves []int
	answers := make(chan error, callers)
	for i := range callers {
		go func() {
			r := aStatement(fmt.Sprintf("SELECT %d", i))
			answers <- s.saveLog(ctx, 1, func(ctx context.Context, w *logTo) error {
				if s.log.group[0].turn == nil && len(saves) == 0 || len(saves) > 0 {
					saves = append(saves, len(s.log.group))
				}
				return s.insertRead(ctx, w, options{principal: acmeMarek}, r)
			})
		}()
	}
	waitForLog(t, s, callers-1)
	select {
	case err := <-answers:
		t.Fatalf("a caller was answered before its entry was saved: %v", err)
	default:
	}
	release()
	for range callers {
		if err := <-answers; err != nil {
			t.Error(err)
		}
	}
	if len(saves) != callers || saves[0] != callers {
		t.Errorf("%d callers waited, and the saves took along %v", callers, saves)
	}
	if got := logOf(t, s, ReadsFilter{}); len(got) != callers {
		t.Errorf("the log holds %d entries of %d", len(got), callers)
	}
}

// A save takes logAtOnce entries at most, and the rest goes with the
// next, however many wait.
func TestLog_ASaveHasASize(t *testing.T) {
	ctx := context.Background()
	s, path := openStore(t, Options{})
	release := holdLog(t, s, path)
	defer release()
	var took []int
	answers := make(chan error, 4)
	save := func(entries int) {
		answers <- s.saveLog(ctx, entries, func(context.Context, *logTo) error {
			took = append(took, entries)
			if n := len(s.log.group); n > 2 {
				t.Errorf("one save took along %d callers", n)
			}
			return nil
		})
	}
	go save(1)
	waitForLog(t, s, 0)
	for i, entries := range []int{logAtOnce - 1, logAtOnce, 1} {
		go save(entries)
		waitForLog(t, s, i+1)
	}
	release()
	for range 4 {
		if err := <-answers; err != nil {
			t.Error(err)
		}
	}
	if fmt.Sprint(took) != fmt.Sprint([]int{1, logAtOnce - 1, logAtOnce, 1}) {
		t.Errorf("the entries were saved as %v", took)
	}
}

// An entry that cannot be written is its caller's trouble alone: those
// it was saved with have theirs, once each (ADR-0139, item 4).
func TestLog_NobodyPaysForTheEntryOfAnother(t *testing.T) {
	for _, bad := range []int{0, 3, 6} {
		t.Run(fmt.Sprintf("the entry of caller %d", bad), func(t *testing.T) {
			ctx := context.Background()
			s, path := openStore(t, Options{})
			release := holdLog(t, s, path)
			defer release()
			answers := make([]error, 7)
			var all sync.WaitGroup
			for i := range answers {
				all.Add(1)
				go func() {
					defer all.Done()
					answers[i] = s.saveLog(ctx, 1, func(ctx context.Context, w *logTo) error {
						if err := s.insertRead(ctx, w, options{principal: acmeMarek}, aStatement(fmt.Sprintf("SELECT %d", i))); err != nil {
							return err
						}
						if i == bad {
							return errors.New("no such thing")
						}
						return nil
					})
				}()
				waitForLog(t, s, i)
			}
			release()
			all.Wait()
			for i, err := range answers {
				if (err != nil) != (i == bad) {
					t.Errorf("caller %d, when the entry of %d could not be written: %v", i, bad, err)
				}
			}
			var texts []string
			for _, r := range logOf(t, s, ReadsFilter{}) {
				texts = append(texts, r.Statement)
			}
			if len(texts) != len(answers)-1 || strings.Contains(strings.Join(texts, ","), fmt.Sprintf("SELECT %d", bad)) {
				t.Errorf("the log holds %v", texts)
			}
		})
	}
}

// A fault in the writing of one entry leaves nobody waiting, and the
// next save finds no transaction open.
func TestLog_AFaultLeavesNobodyWaiting(t *testing.T) {
	ctx := context.Background()
	s, path := openStore(t, Options{})
	release := holdLog(t, s, path)
	defer release()
	fell, waited := make(chan any, 1), make(chan error, 1)
	go func() {
		defer func() { fell <- recover() }()
		_ = s.saveLog(ctx, 1, func(context.Context, *logTo) error { panic("a fault") })
	}()
	waitForLog(t, s, 0)
	go func() { waited <- s.saveLog(ctx, 1, func(context.Context, *logTo) error { return nil }) }()
	waitForLog(t, s, 1)
	release()
	if got := <-fell; got != "a fault" {
		t.Errorf("the caller with the fault: %v", got)
	}
	select {
	case err := <-waited:
		if code(err) != CodeStorage {
			t.Errorf("the caller beside it: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the caller beside it still waits")
	}
	if err := s.logRead(ctx, options{principal: acmeMarek}, aStatement("SELECT 1")); err != nil {
		t.Errorf("the next entry: %v", err)
	}
	defineInvoice(t, s)
	if _, err := s.Create(ctx, "Invoice", sampleValues(), As(alice)); err != nil {
		t.Errorf("the next document: %v", err)
	}
}

// Close lets the save that runs end, and answers whoever waits.
func TestLog_ClosingAnswersWhoeverWaits(t *testing.T) {
	ctx := context.Background()
	s, path := openStore(t, Options{})
	release := holdLog(t, s, path)
	defer release()
	answers := make(chan error, 5)
	for i := range cap(answers) {
		go func() {
			answers <- s.logRead(ctx, options{principal: acmeMarek}, aStatement("SELECT 1"))
		}()
		waitForLog(t, s, i)
	}
	closed := make(chan error, 1)
	go func() { closed <- s.Close() }()
	release()
	for range cap(answers) {
		select {
		case err := <-answers:
			// Saved before the store closed, or told that it did.
			if err != nil && code(err) != CodeClosed {
				t.Errorf("a caller who waited as the store closed: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("a caller still waits after the store closed")
		}
	}
	if err := <-closed; err != nil {
		t.Fatal(err)
	}
	if err := s.logRead(ctx, options{principal: acmeMarek}, aStatement("SELECT 1")); code(err) != CodeClosed {
		t.Errorf("an entry after the store closed: %v", err)
	}
}

// Whoever left before the entry was given leaves none, and hears so.
func TestLog_ACallerWhoLeft(t *testing.T) {
	s, _ := openStore(t, Options{})
	ctx, leave := context.WithCancel(context.Background())
	leave()
	if err := s.logRead(ctx, options{principal: acmeMarek}, aStatement("SELECT 1")); code(err) != CodeStorage {
		t.Errorf("the entry of a caller who left: %v", err)
	}
	if got := logOf(t, s, ReadsFilter{}); len(got) != 0 {
		t.Errorf("the log holds %v", got)
	}
}

// The five logs at once, with documents moving beside them: every entry
// is there, each log is in one order, and the seals of the refusals and
// of the events hold.
func TestLog_FiveLogsBesideTheDocuments(t *testing.T) {
	ctx := context.Background()
	at := &still{now: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)}
	s := openUsers(t, filepath.Join(t.TempDir(), "acme.fado"), at)
	if _, err := s.CreateUser(ctx, User{ID: "ann", Kind: ActorPerson}, machine); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(salaryReview), asSetup); err != nil {
		t.Fatal(err)
	}
	d, err := s.Create(ctx, "SalaryReview", Values{"employee": "jan", "manager": "ewa", "salary": 21000}, As(acmeHana))
	if err != nil {
		t.Fatal(err)
	}
	const callers, each = 6, 12
	var all sync.WaitGroup
	run := func(what func(i, n int) error) {
		for i := range callers {
			all.Add(1)
			go func() {
				defer all.Done()
				for n := range each {
					if err := what(i, n); err != nil {
						t.Error(err)
					}
				}
			}()
		}
	}
	run(func(i, n int) error { // a read past a rule
		_, err := s.Get(ctx, "SalaryReview", d.ID, As(acmeOlga), why)
		return err
	})
	run(func(i, n int) error { // a refusal
		e := errf(CodeForbidden, "", "no")
		return s.KeepRefusal(ctx, Principal{ID: fmt.Sprintf("agent-%d-%d", i, n), Kind: ActorAgent}, Tried{Command: "create", Change: true, Class: "SalaryReview"}, e)
	})
	run(func(i, n int) error { // a refused sign-in
		return s.keepSignIn(ctx, "ann", WayPassword, "10.0.0.7")
	})
	run(func(i, n int) error { // a message
		return s.saveLog(ctx, 1, func(ctx context.Context, w *logTo) error {
			_, err := w.ExecContext(ctx, "INSERT INTO fado_inlet_messages (at, inlet, status, code, document, took_ms) VALUES (?, ?, ?, ?, ?, ?)", 1, "bank.paid", MessageTaken, "", "", 1)
			return err
		})
	})
	run(func(i, n int) error { // a document
		_, err := s.Create(ctx, "SalaryReview", Values{"employee": "ann", "manager": "ewa", "salary": 20000}, As(acmeHana))
		return err
	})
	all.Wait()
	for table, want := range map[string]int{"fado_reads": callers * each, "fado_refusals": callers * each, "fado_sign_ins": callers * each, "fado_inlet_messages": callers * each, "events": callers*each + 1} {
		var got int
		if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&got); err != nil || got != want {
			t.Errorf("%s holds %d entries of %d: %v", table, got, want, err)
		}
	}
	if check, err := s.checkLog(ctx); err != nil || len(check.Faults) != 0 {
		t.Errorf("the seals: %+v, %v", check, err)
	}
}

// The log's writer writes its five logs and nothing else: its commit
// wakes no stream of changes, so an event or a document it wrote would
// be told to nobody.
func TestLog_ItsWriterWritesTheFiveLogsAlone(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	net := &fakeOutbound{connections: map[string][]string{"model": {"model.example"}}}
	server := newVault(map[string]string{"model/key": "k"})
	s := bankDatabase(t, Options{Outbound: net, Inbound: true, HostAnswersFor: true, Users: true, Now: func() time.Time { return now },
		Secrets: func(ctx context.Context, connection, name string) (string, error) {
			if connection == "model" {
				return server.get(ctx, connection, name)
			}
			return secretsOfTheBank(ctx, connection, name)
		},
		Usage: map[string]UsageOf{"model": {Counts: map[string]string{"tokens_in": "usage.input_tokens"}}}})
	if _, err := s.DefineInlet(ctx, []byte(bankPaid), olgaBoth); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineAction(ctx, []byte(askModel), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.defineOpen(ctx, []byte(fmt.Sprintf(askingNote, "Note", "")), asSetup); err != nil {
		t.Fatal(err)
	}
	net.script(modelReply("m", 5, 7, "end"))
	if _, err := s.Create(ctx, "Note", Values{"question": "is it?"}, WithID("N-1"), As(alice)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(ctx, "Note", "N-1", "ask", nil, As(alice)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Drain(ctx, asSetup); err != nil {
		t.Fatal(err)
	}
	s.NoteInletMessage(InletMessage{At: now.UnixMilli(), Inlet: "bank.paid", Status: MessageTaken})
	s.flushInletLog(ctx)
	if err := s.logRead(ctx, options{principal: acmeMarek}, aStatement("SELECT 1")); err != nil {
		t.Fatal(err)
	}
	if err := s.keepSignIn(ctx, "ann", WayPassword, "10.0.0.7"); err != nil {
		t.Fatal(err)
	}
	s.writeCountedSignIns(ctx, []*countedSignIn{{user: "ann", way: WayPassword, last: now.Unix(), tries: 3}})
	if err := s.KeepRefusal(ctx, acmeMarek, Tried{Command: "create", Class: "Note"}, errf(CodeForbidden, "", "no")); err != nil {
		t.Fatal(err)
	}
	wrote := map[string]bool{}
	for text := range s.log.to.stmts {
		words := strings.Fields(text)
		switch {
		case words[0] == "INSERT" && words[1] == "INTO":
			wrote[words[2]] = true
		case strings.HasPrefix(text, "DELETE FROM fado_inlet_messages "):
			// The messages past the days they are kept.
		default:
			t.Errorf("the log's writer runs %q", text)
		}
	}
	for _, table := range []string{"fado_reads", "fado_refusals", "fado_sign_ins", "fado_sign_in_tries", "fado_usage", "fado_usage_counts", "fado_inlet_messages"} {
		if !wrote[table] {
			t.Errorf("the log's writer did not write %s", table)
		}
		delete(wrote, table)
	}
	if len(wrote) != 0 {
		t.Errorf("the log's writer wrote %v", wrote)
	}
}
