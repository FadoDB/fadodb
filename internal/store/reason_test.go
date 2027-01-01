package store

import (
	"context"
	"database/sql"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The reason of a failed action is kept with its event (ADR-0148).

// beforeTheReason makes the events of a database what schema 17 had,
// before an event kept the reason of a failure: the two columns gone,
// and the view of every class without them. The guard of the events
// names the columns, so it goes first; the engine makes it again when it
// opens the database.
func beforeTheReason(t testing.TB, db interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}) {
	t.Helper()
	ctx := context.Background()
	be := backend{postgres: testPath != nil}
	list := `SELECT name FROM sqlite_master WHERE type = 'view' AND name LIKE '%\_events' ESCAPE '\' ORDER BY name`
	guard := "DROP TRIGGER IF EXISTS " + guardPrefix + "events_changed"
	if be.postgres {
		list = `SELECT table_name FROM information_schema.views WHERE table_schema = current_schema() AND table_name LIKE '%\_events' ORDER BY table_name`
		guard = "DROP TRIGGER IF EXISTS " + guardPrefix + "events ON events"
	}
	rows, err := db.QueryContext(ctx, list)
	if err != nil {
		t.Fatal(err)
	}
	var views []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		views = append(views, name)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	stmts := []string{guard}
	for _, view := range views {
		stmts = append(stmts, "DROP VIEW "+quote(view))
	}
	stmts = append(stmts, "ALTER TABLE events DROP COLUMN code", "ALTER TABLE events DROP COLUMN message")
	for _, view := range views {
		now := eventsViewDDL(strings.TrimSuffix(view, "_events"))
		old := strings.Replace(now, `, e."code", e."message"`, "", 1)
		if old == now {
			t.Fatal("the view of events does not name the reason of a failure")
		}
		stmts = append(stmts, be.ddl(old))
	}
	for _, stmt := range stmts {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
}

// failedActions are the events of the document that say an action failed,
// oldest first, as the caller reads them.
func failedActions(t testing.TB, s *Store, id string, opts ...Option) []*Event {
	t.Helper()
	events, err := s.Events(context.Background(), "Order", id, opts...)
	if err != nil {
		t.Fatal(err)
	}
	var out []*Event
	for _, e := range events {
		if e.Kind == EventActionFailed {
			out = append(out, e)
		}
	}
	return out
}

// placed makes an order and places it, which queues the making of its
// note.
func placed(t testing.TB, s *Store, item string) *Document {
	t.Helper()
	ctx := context.Background()
	order, err := s.Create(ctx, "Order", Values{"item": item}, As(alice))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(ctx, "Order", order.ID, "place", nil, As(alice)); err != nil {
		t.Fatal(err)
	}
	return order
}

// The manual's case: an action dies with a refusal, and its event says
// why. It is sent again and fails for another reason: a second event,
// with its own. It is sent again and runs: both events still say why,
// which the row of the outbox no longer does. The view, the stream of
// changes and the one log say it too; an outside caller is told the code
// alone; and the seal of the log holds the reason.
func TestReason_TheEventKeepsIt(t *testing.T) {
	s, _ := openStore(t, Options{})
	defineOrders(t, s)
	ctx := context.Background()
	order := placed(t, s, "desk")
	says := "the period is closed"
	s.testStep = func(step string, row *outboxRow) *Error {
		if says != "" && step == "perform" {
			return &Error{Code: CodeActionError, Message: says}
		}
		return nil
	}
	drain := func(want int) {
		t.Helper()
		if n, err := s.Drain(ctx, asSetup); err != nil || n != want {
			t.Fatalf("drain: %d, %v; want %d", n, err, want)
		}
	}
	row := func() QueuedAction {
		t.Helper()
		rows, err := s.Outbox(ctx, OutboxFilter{DocID: order.ID}, asSetup)
		if err != nil || len(rows) != 1 {
			t.Fatalf("the rows of the order: %v, %s", err, dump(rows))
		}
		return rows[0]
	}
	drain(1)
	failed := failedActions(t, s, order.ID)
	if len(failed) != 1 || failed[0].Code != CodeActionError || failed[0].Message != "the period is closed" || failed[0].Name != "create" {
		t.Fatalf("the event of the failure: %s", dump(failed))
	}
	if q := row(); q.Status != ActionDead || q.ErrorCode != CodeActionError || q.ErrorMessage != "the period is closed" || q.OutcomeEvent != failed[0].ID {
		t.Errorf("the row of the dead action: %s", dump(q))
	}
	// Sent again, it fails for another reason.
	says = "the books are closed for the year"
	if err := s.RetryAction(ctx, row().Key, asSetup); err != nil {
		t.Fatal(err)
	}
	drain(1)
	failed = failedActions(t, s, order.ID)
	if len(failed) != 2 || failed[0].Message != "the period is closed" || failed[1].Code != CodeActionError || failed[1].Message != "the books are closed for the year" {
		t.Fatalf("the events of two failures: %s", dump(failed))
	}
	// Sent again, it runs. The row says so, and both events say what
	// they said.
	says = ""
	if err := s.RetryAction(ctx, row().Key, asSetup); err != nil {
		t.Fatal(err)
	}
	drain(1)
	if q := row(); q.Status != ActionDone || q.ErrorCode != "" || q.ErrorMessage != "" {
		t.Errorf("the row of the action that ran: %s", dump(q))
	}
	events, err := s.Events(ctx, "Order", order.ID)
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	for _, e := range events {
		log = append(log, strings.TrimSpace(e.Kind+" "+e.Code+" "+e.Message))
	}
	if want := []string{"created", "transition", "action_failed action_error the period is closed", "action_failed action_error the books are closed for the year", "action_run"}; !reflect.DeepEqual(log, want) {
		t.Errorf("the log of the order:\n%s\nwant\n%s", strings.Join(log, "\n"), strings.Join(want, "\n"))
	}
	// An outside caller is told the code, and not what was said.
	for _, e := range failedActions(t, s, order.ID, As(Principal{ID: "voice", Kind: ActorService, Outside: true})) {
		if e.Code != CodeActionError || e.Message != "" {
			t.Errorf("a failure, to an outside caller: %s", dump(e))
		}
	}
	// The view of the class's events.
	view, err := s.SQL(ctx, `SELECT "code", "message" FROM "Order_events" WHERE "kind" = 'action_failed' ORDER BY "ts", "event_id"`, nil, asSetup)
	if err != nil || !reflect.DeepEqual(view.Rows, [][]any{{CodeActionError, "the period is closed"}, {CodeActionError, "the books are closed for the year"}}) {
		t.Errorf("Order_events: %v, %v", err, view)
	}
	// The stream of changes.
	hear := func(opts ...Option) []string {
		t.Helper()
		within, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		sub, err := s.Subscribe(within, ChangeFilter{Kinds: []string{EventActionFailed}, After: LogStart}, opts...)
		if err != nil {
			t.Fatal(err)
		}
		defer sub.Close()
		var out []string
		for range 2 {
			e, err := sub.Next(within)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, e.Code+": "+e.Message)
		}
		return out
	}
	if got := hear(asSetup); !reflect.DeepEqual(got, []string{"action_error: the period is closed", "action_error: the books are closed for the year"}) {
		t.Errorf("the stream of changes: %v", got)
	}
	if got := hear(As(Principal{ID: "voice", Kind: ActorService, Outside: true})); !reflect.DeepEqual(got, []string{"action_error: ", "action_error: "}) {
		t.Errorf("the stream of changes, to an outside caller: %v", got)
	}
	// The one log says the code of each failure.
	page, err := s.Log(ctx, LogFilter{Logs: []string{LogEvents}, Class: "Order", ID: order.ID}, As(refusedAdmin))
	if err != nil {
		t.Fatal(err)
	}
	codes := 0
	for _, e := range page.Entries {
		if e.Outcome == OutcomeFailed {
			if e.Code != CodeActionError {
				t.Errorf("a failure in the one log: %s", dump(e))
			}
			codes++
		}
	}
	if codes != 2 {
		t.Errorf("the one log has %d failures of the order, want 2: %s", codes, dump(page.Entries))
	}
	// The seal holds: the reason is in what each event sealed.
	check, err := s.CheckLog(ctx, asSetup)
	if err != nil || len(check.Faults) != 0 || check.Events != check.Sealed {
		t.Fatalf("the check of the log: %v, %s", err, dump(check))
	}
}

// Change the reason of a failure behind the engine's back, and the check
// of the log finds the event.
func TestReason_TheSealCoversIt(t *testing.T) {
	s, path := openStore(t, Options{})
	defineOrders(t, s)
	ctx := context.Background()
	order := placed(t, s, "desk")
	s.testStep = func(step string, row *outboxRow) *Error {
		if step == "perform" {
			return &Error{Code: CodeActionError, Message: "the period is closed"}
		}
		return nil
	}
	if n, err := s.Drain(ctx, asSetup); err != nil || n != 1 {
		t.Fatalf("drain: %d, %v", n, err)
	}
	failed := failedActions(t, s, order.ID)
	if len(failed) != 1 {
		t.Fatalf("the failure: %s", dump(failed))
	}
	// The database itself refuses the change (ADR-0139).
	if _, err := s.writer.ExecContext(ctx, "UPDATE events SET message = 'all went well' WHERE event_id = ?", failed[0].ID); err == nil || !strings.Contains(err.Error(), guardSays) {
		t.Errorf("a change of the reason of a failure, with the guard on: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	alteredOnPurpose(path)
	raw := behind(t, path)
	takeGuardOff(t, raw)
	if _, err := raw.Exec("UPDATE events SET message = 'all went well' WHERE event_id = " + lit(failed[0].ID)); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	s, err := Open(path, Options{Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check, err := s.CheckLog(ctx, asSetup)
	if err != nil || len(check.Faults) != 1 || check.Faults[0].Event != failed[0].ID {
		t.Fatalf("the check of a log whose reason was changed: %v, %s", err, dump(check))
	}
}

// A database of schema 17 holds a dead action whose event has no reason
// of its own. Opened, it is at this engine's schema with every seal it
// had; the old event answers its code from the row of the outbox, as it
// did, and nothing was written into it; a new failure keeps its reason;
// and once the old action is sent again its event answers no code, as
// before this schema.
func TestReason_ADatabaseOfSchema17IsBroughtUp(t *testing.T) {
	s, path := openStore(t, Options{})
	defineOrders(t, s)
	ctx := context.Background()
	old := placed(t, s, "desk")
	refuse := func(step string, row *outboxRow) *Error {
		if step == "perform" {
			return &Error{Code: CodeActionError, Message: "the period is closed"}
		}
		return nil
	}
	// The failure as an engine of schema 17 wrote it.
	s.testBeforeReason, s.testStep = true, refuse
	if n, err := s.Drain(ctx, asSetup); err != nil || n != 1 {
		t.Fatalf("drain: %d, %v", n, err)
	}
	before, err := s.CheckLog(ctx, asSetup)
	if err != nil || len(before.Faults) != 0 {
		t.Fatalf("the check before: %v, %s", err, dump(before))
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	raw := behind(t, path)
	beforeTheReason(t, raw)
	stmts := []string{`UPDATE schema_version SET version = 17`}
	if testPath != nil {
		// A schema on Postgres says which engine laid it out: one of
		// schema 17 did, by another mark.
		stmts = append(stmts, `UPDATE metadata SET value = 'an engine of schema 17' WHERE key = '`+layoutKey+`'`)
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	raw.Close()

	s, err = Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatalf("open a database of schema 17: %v", err)
	}
	defer s.Close()
	var version int64
	if err := s.db.QueryRowContext(ctx, "SELECT version FROM schema_version").Scan(&version); err != nil || version != engineSchema {
		t.Fatalf("the schema after the opening: %d, %v; want %d", version, err, engineSchema)
	}
	// Nothing was written into the event of before: it has no reason of
	// its own, and is answered its code from the row, and no message.
	var code, message sql.NullString
	if err := s.db.QueryRowContext(ctx, "SELECT code, message FROM events WHERE kind = ?", EventActionFailed).Scan(&code, &message); err != nil || code.Valid || message.Valid {
		t.Fatalf("the event of before, in the table: %v, %v, %v", err, code, message)
	}
	if failed := failedActions(t, s, old.ID); len(failed) != 1 || failed[0].Code != CodeActionError || failed[0].Message != "" {
		t.Fatalf("the event of before, as it is answered: %s", dump(failed))
	}
	// Every seal the log had holds.
	after, err := s.CheckLog(ctx, asSetup)
	if err != nil || len(after.Faults) != 0 || after.Events != before.Events || after.Sealed != before.Sealed || after.SealedFrom != before.SealedFrom {
		t.Fatalf("the check after the opening: %v, %s; before it %s", err, dump(after), dump(before))
	}
	// The view has the two columns, and the guard of the events is back.
	view, err := s.SQL(ctx, `SELECT "code", "message" FROM "Order_events" WHERE "kind" = 'action_failed'`, nil, asSetup)
	if err != nil || !reflect.DeepEqual(view.Rows, [][]any{{nil, nil}}) {
		t.Errorf("Order_events after the opening: %v, %v", err, view)
	}
	if _, err := s.writer.ExecContext(ctx, "UPDATE events SET code = 'ok' WHERE kind = ?", EventActionFailed); err == nil || !strings.Contains(err.Error(), guardSays) {
		t.Errorf("a change of the code of an event, after the opening: %v", err)
	}
	// A new failure keeps its reason.
	s.testStep = refuse
	next := placed(t, s, "chair")
	if n, err := s.Drain(ctx, asSetup); err != nil || n != 1 {
		t.Fatalf("drain: %d, %v", n, err)
	}
	if failed := failedActions(t, s, next.ID); len(failed) != 1 || failed[0].Code != CodeActionError || failed[0].Message != "the period is closed" {
		t.Fatalf("a failure after the opening: %s", dump(failed))
	}
	// The old action is sent again and runs: its event of before answers
	// no code, as before this schema.
	s.testStep = nil
	rows, err := s.Outbox(ctx, OutboxFilter{DocID: old.ID}, asSetup)
	if err != nil || len(rows) != 1 {
		t.Fatalf("the row of before: %v, %s", err, dump(rows))
	}
	if err := s.RetryAction(ctx, rows[0].Key, asSetup); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Drain(ctx, asSetup); err != nil || n != 1 {
		t.Fatalf("drain: %d, %v", n, err)
	}
	if failed := failedActions(t, s, old.ID); len(failed) != 1 || failed[0].Code != "" || failed[0].Message != "" {
		t.Errorf("the event of before, once its action was sent again: %s", dump(failed))
	}
	if last, err := s.CheckLog(ctx, asSetup); err != nil || len(last.Faults) != 0 {
		t.Fatalf("the check at the end: %v, %s", err, dump(last))
	}
}

// The copy for analytics carries the reason of a failure with the event.
func TestReason_TheCopyCarriesIt(t *testing.T) {
	c := newMemCopy()
	s, _, ctx := copied(t, c)
	defineOrders(t, s)
	placed(t, s, "desk")
	s.testStep = func(step string, row *outboxRow) *Error {
		if step == "perform" {
			return &Error{Code: CodeActionError, Message: "the period is closed"}
		}
		return nil
	}
	if n, err := s.Drain(ctx, asSetup); err != nil || n != 1 {
		t.Fatalf("drain: %d, %v", n, err)
	}
	mustFeed(t, s)
	said := func(column string) string {
		var out []string
		for _, v := range c.column(t, copyEvents, column) {
			if v != "<nil>" {
				out = append(out, v)
			}
		}
		return strings.Join(out, "|")
	}
	if code, message := said("code"), said("message"); code != CodeActionError || message != "the period is closed" {
		t.Errorf("the reason of the failure in the copy: %q, %q", code, message)
	}
}
