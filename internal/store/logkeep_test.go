package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// keepAll gives every log that takes one the same time.
func keepAll(months int) map[string]int {
	out := map[string]int{}
	for _, name := range KeptLogs() {
		out[name] = months
	}
	return out
}

// oneOfEach writes an entry into each of the four logs, with its second
// table where it has one.
func oneOfEach(t testing.TB, s *Store, n int) {
	t.Helper()
	ctx := context.Background()
	tryPay(t, s, refusedAgent, fmt.Sprint("P-", n), "PL61")
	if err := s.logRead(ctx, options{principal: refusedAdmin}, &readLog{past: true, command: "get", class: "Payment", docs: []string{"P-1"}, rules: []string{"/access/read"}}); err != nil {
		t.Fatal(err)
	}
	now := s.now()
	s.writeCountedSignIns(ctx, []*countedSignIn{{user: "ann", way: "password", address: "10.0.0.7", last: now.Unix(), tries: 5}})
	if err := s.saveLog(ctx, 1, func(ctx context.Context, w *logTo) error {
		if _, err := w.ExecContext(ctx, "INSERT INTO fado_usage (at, day, connection, secrets, what, action, app, class, document, by_id, by_kind, by_for) VALUES (?, ?, 'model', 'server', 'm', 'ask', '', '', '', 'ann', 'person', '')", now.Unix(), s.dayIn(now)); err != nil {
			return err
		}
		_, err := w.ExecContext(ctx, "INSERT INTO fado_usage_counts (reply, name, amount) SELECT max(seq), 'tokens', 7 FROM fado_usage")
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// letGoNow does what the store does every hour, once.
func letGoNow(t testing.TB, s *Store) {
	t.Helper()
	if err := s.keepLogs(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// monthsIn counts the entries of a log by the month they are of.
func monthsIn(t testing.TB, s *Store, l *keptLog) string {
	t.Helper()
	rows, err := s.db.Query("SELECT at FROM " + l.table + " ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	counts := map[string]int{}
	for rows.Next() {
		var at int64
		if err := rows.Scan(&at); err != nil {
			t.Fatal(err)
		}
		m := time.Unix(at, 0).UTC().Format("2006-01")
		if counts[m]++; counts[m] == 1 {
			out = append(out, m)
		}
	}
	for i, m := range out {
		out[i] = fmt.Sprint(m, "×", counts[m])
	}
	return strings.Join(out, " ")
}

func countOfTable(t testing.TB, s *Store, table string) (n int) {
	t.Helper()
	if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// openTimed opens a database whose logs are kept some months, and has the
// test do what the store would do every hour.
func openTimed(t *testing.T, path string, clock *still, keep map[string]int) *Store {
	t.Helper()
	s, err := Open(path, Options{Now: clock.Now, KeepLogs: keep, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	s.stopLogKeep()
	return s
}

// A log with a time of two months holds the month that runs and the two
// before it. What goes is written down, the numbers go on, and the seals
// of what stays still match (ADR-0146).
func TestALogIsLetGoByTheMonth(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "test.fado")
	s := openTimed(t, path, clock, keepAll(2))
	want := []string{"2026-01×3", "2026-01×3 2026-02×3", "2026-01×3 2026-02×3 2026-03×3", "2026-02×3 2026-03×3 2026-04×3", "2026-03×3 2026-04×3 2026-05×3"}
	for month := range want {
		clock.set(time.Date(2026, time.Month(month+1), 10, 9, 0, 0, 0, time.UTC))
		letGoNow(t, s)
		for i := range 3 {
			oneOfEach(t, s, month*10+i)
		}
		letGoNow(t, s)
		for i := range keptLogs {
			l := &keptLogs[i]
			if got := monthsIn(t, s, l); got != want[month] {
				t.Errorf("in month %d the log %s holds %s, want %s", month+1, l.name, got, want[month])
			}
			if l.more != "" && countOfTable(t, s, l.more) != countOfTable(t, s, l.table) {
				t.Errorf("in month %d %s holds %d rows for %d entries", month+1, l.more, countOfTable(t, s, l.more), countOfTable(t, s, l.table))
			}
		}
	}
	got := refusalsOf(t, s, RefusalsFilter{})
	if len(got) != 9 || got[0].Seq != 7 || got[8].Seq != 15 {
		t.Fatalf("the refusals that stay: %s", dump(got))
	}
	check, err := s.CheckLog(ctx, As(refusedAdmin))
	if err != nil || len(check.Faults) > 0 || check.Refusals != 9 || check.RefusalsLetGo != 6 {
		t.Fatalf("the check: %s, %v", dump(check), err)
	}
	page, err := s.Log(ctx, LogFilter{Logs: []string{LogLetGo}}, As(refusedAdmin))
	if err != nil || len(page.Entries) != 8 {
		t.Fatalf("what was let go: %s, %v", dump(page), err)
	}
	if e := page.Entries[0]; e.What != "let_go" || e.On != "log/usage" || e.Times != 3 || e.By != "" || e.Outcome != OutcomeDone || !e.At.Equal(clock.Now()) {
		t.Errorf("the last line: %s", dump(e))
	}

	// Nobody wrote for a year: the newest month stays, so that the numbers
	// and the seals go on from it, and goes once there is a later one.
	clock.set(time.Date(2027, 5, 10, 9, 0, 0, 0, time.UTC))
	letGoNow(t, s)
	for i := range keptLogs {
		if got := monthsIn(t, s, &keptLogs[i]); got != "2026-05×3" {
			t.Errorf("after a year the log %s holds %s", keptLogs[i].name, got)
		}
	}
	oneOfEach(t, s, 99)
	letGoNow(t, s)
	for i := range keptLogs {
		l := &keptLogs[i]
		var seq int64
		if err := s.db.QueryRow("SELECT max(seq) FROM " + l.table).Scan(&seq); err != nil || seq != 16 || monthsIn(t, s, l) != "2027-05×1" {
			t.Errorf("the log %s holds %s and ends at %d, %v", l.name, monthsIn(t, s, l), seq, err)
		}
	}
	// The close of the database checks its seals once more.
}

// A time taken off again lets nothing more go, and a log without one was
// never touched.
func TestALogWithoutATimeIsKeptForGood(t *testing.T) {
	clock := &still{now: time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "test.fado")
	s := openTimed(t, path, clock, map[string]int{LogReads: 1})
	oneOfEach(t, s, 1)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	clock.set(time.Date(2026, 8, 10, 9, 0, 0, 0, time.UTC))
	s = openTimed(t, path, clock, nil)
	oneOfEach(t, s, 2)
	letGoNow(t, s)
	for i := range keptLogs {
		if got := monthsIn(t, s, &keptLogs[i]); got != "2026-01×1 2026-08×1" {
			t.Errorf("without a time the log %s holds %s", keptLogs[i].name, got)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTimed(t, path, clock, map[string]int{LogReads: 1})
	letGoNow(t, s)
	for i := range keptLogs {
		want := "2026-01×1 2026-08×1"
		if keptLogs[i].name == LogReads {
			want = "2026-08×1"
		}
		if got := monthsIn(t, s, &keptLogs[i]); got != want {
			t.Errorf("with a time for reads the log %s holds %s, want %s", keptLogs[i].name, got, want)
		}
	}
}

// The guard lets nothing go but what the log of what was let go says, and
// a beginning that somebody took out by hand shows in the check.
func TestABeginningTakenOutByHandShows(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "test.fado")
	alteredOnPurpose(path)
	s := openTimed(t, path, clock, keepAll(1))
	for month := time.January; month <= time.April; month++ {
		clock.set(time.Date(2026, month, 10, 9, 0, 0, 0, time.UTC))
		letGoNow(t, s)
		oneOfEach(t, s, int(month))
	}
	db := behind(t, path)
	defer db.Close()
	tries := []string{"DELETE FROM fado_refusals", "DELETE FROM fado_refusals WHERE seq = 3", "UPDATE fado_reads SET by_id = 'olga'", "DELETE FROM fado_sign_in_tries", "DELETE FROM fado_usage_counts", "DELETE FROM fado_let_go", "UPDATE fado_let_go SET last_seq = 99"}
	remove := []string{"DROP TRIGGER fado_log_refusals_removed", "DELETE FROM fado_refusals WHERE seq = 3"}
	if s.be.postgres {
		for _, table := range s.log.parted {
			tries = append(tries, "TRUNCATE "+logPartName(table, 202604), "DELETE FROM "+logPartName(table, 202604), "TRUNCATE "+table)
		}
		remove = []string{"DROP TABLE fado_refusals_202603"}
	}
	for _, stmt := range tries {
		if _, err := db.Exec(stmt); !saysGuard(err) {
			t.Errorf("%s: %v", stmt, err)
		}
	}
	if check, err := s.CheckLog(ctx, As(refusedAdmin)); err != nil || len(check.Faults) > 0 || check.RefusalsLetGo != 2 || check.Refusals != 2 {
		t.Fatalf("before: %s, %v", dump(check), err)
	}
	for _, stmt := range remove {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	check, err := s.CheckLog(ctx, As(refusedAdmin))
	if err != nil || len(check.Faults) != 1 || check.Faults[0].Refusal != 4 {
		t.Errorf("the month of March taken out by hand: %s, %v", dump(check), err)
	}
}

// Letting go goes on where a program stopped halfway, and removes more
// entries than one save takes.
func TestLettingGoGoesOnWhereItStopped(t *testing.T) {
	onSQLite(t)
	ctx := context.Background()
	clock := &still{now: time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "test.fado")
	s := openTimed(t, path, clock, keepAll(1))
	many := make([]*readLog, 2*letGoAtOnce+7)
	for i := range many {
		many[i] = &readLog{past: true, command: "get", class: "Payment"}
	}
	if err := s.logRead(ctx, options{principal: refusedAdmin}, many...); err != nil {
		t.Fatal(err)
	}
	clock.set(time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC))
	oneOfEach(t, s, 1)
	l := &keptLogs[0]
	g, err := s.oldEntries(ctx, l, 202602)
	if err != nil || g.entries != int64(len(many)) || g.lastSeq != int64(len(many)) {
		t.Fatalf("what goes: %+v, %v", g, err)
	}
	// The line is there and the program stops.
	if err := s.saveLog(ctx, 1, func(ctx context.Context, w *logTo) error { return s.noteLetGo(ctx, w, l, g) }); err != nil {
		t.Fatal(err)
	}
	letGoNow(t, s)
	if got := monthsIn(t, s, l); got != "2026-03×1" {
		t.Errorf("the reads: %s", got)
	}
	if n := countOfTable(t, s, "fado_let_go"); n != 1 {
		t.Errorf("%d lines for one letting go", n)
	}
}

// What a time may not be.
func TestATimeALogDoesNotTake(t *testing.T) {
	for _, c := range []struct {
		keep map[string]int
		code string
	}{
		{map[string]int{"events": 12}, CodeNotInValues},
		{map[string]int{"inlet_messages": 12}, CodeNotInValues},
		{map[string]int{"nothing": 12}, CodeNotInValues},
		{map[string]int{LogReads: 0}, CodeOutOfRange},
		{map[string]int{LogReads: MaxKeepMonths + 1}, CodeOutOfRange},
	} {
		s, err := Open(t.TempDir()+"/no.fado", Options{KeepLogs: c.keep})
		if err == nil {
			s.Close()
		}
		if codeOf(err) != c.code {
			t.Errorf("%v: %v, want %s", c.keep, err, c.code)
		}
	}
}

func TestMonths(t *testing.T) {
	for _, c := range []struct{ month, n, want int }{{202612, 1, 202701}, {202601, -1, 202512}, {202601, -24, 202401}, {202603, -3, 202512}, {202606, 120, 203606}} {
		if got := monthPlus(c.month, c.n); got != c.want {
			t.Errorf("%d and %d months is %d, want %d", c.month, c.n, got, c.want)
		}
	}
	// In UTC, whatever the zone of the moment.
	warsaw := time.FixedZone("CET", 3600)
	if m := monthOf(time.Date(2027, 1, 1, 0, 30, 0, 0, warsaw)); m != 202612 {
		t.Errorf("half past midnight in Warsaw is of %d", m)
	}
}

func partsOf(t testing.TB, s *Store, table string) []int {
	t.Helper()
	parts, err := s.logParts(context.Background(), s.db)
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	for _, p := range parts {
		if p.table == table {
			if !p.guarded {
				t.Errorf("the part %s has no guard", logPartName(p.table, p.month))
			}
			out = append(out, p.month)
		}
	}
	return out
}

// A log that was there before its time is the part of the month it is
// given one in, with every entry it has, and goes with that month.
func TestALogGoesIntoParts(t *testing.T) {
	onPostgres(t)
	ctx := context.Background()
	clock := &still{now: time.Date(2025, 6, 10, 9, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "test.fado")
	s := openTimed(t, path, clock, nil)
	for i := range 5 {
		oneOfEach(t, s, i)
	}
	if got := partsOf(t, s, "fado_reads"); got != nil {
		t.Fatalf("without a time a log is in parts: %v", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	clock.set(time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC))
	s = openTimed(t, path, clock, keepAll(1))
	letGoNow(t, s)
	for _, table := range s.log.parted {
		if got := partsOf(t, s, table); !slices.Equal(got, []int{202601, 202602}) {
			t.Errorf("the parts of %s: %v", table, got)
		}
	}
	if got := monthsIn(t, s, &keptLogs[1]); got != "2025-06×5" {
		t.Errorf("the refusals from before: %s", got)
	}
	oneOfEach(t, s, 9)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// Opened again, with a guard somebody took off, and a time for one log
	// only: the others stay in parts and go on.
	db := behind(t, path)
	defer db.Close()
	if _, err := db.Exec("DROP TRIGGER fado_log_usage ON fado_usage_202601"); err != nil {
		t.Fatal(err)
	}
	clock.set(time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC))
	s = openTimed(t, path, clock, map[string]int{LogUsage: 1})
	letGoNow(t, s)
	oneOfEach(t, s, 10)
	letGoNow(t, s)
	// February, which nobody wrote in, is no older than the time yet.
	if got := partsOf(t, s, "fado_usage"); !slices.Equal(got, []int{202602, 202603, 202604}) {
		t.Errorf("the parts of the usage: %v", got)
	}
	if got := partsOf(t, s, "fado_refusals"); !slices.Equal(got, []int{202601, 202602, 202603, 202604}) {
		t.Errorf("the parts of the refusals: %v", got)
	}
	var seq, times int64
	if err := s.db.QueryRow("SELECT last_seq, entries FROM fado_let_go").Scan(&seq, &times); err != nil || seq != 6 || times != 6 {
		t.Errorf("what was let go of the usage: up to %d, %d entries, %v", seq, times, err)
	}
	if check, err := s.CheckLog(ctx, As(refusedAdmin)); err != nil || len(check.Faults) > 0 || check.Refusals != 7 {
		t.Errorf("the check: %s, %v", dump(check), err)
	}
	// The indexes of the whole are the ones the store made it with.
	var plan string
	if err := s.db.QueryRow("SELECT string_agg(indexname::text, ' ' ORDER BY indexname) FROM pg_indexes WHERE schemaname = current_schema() AND tablename = 'fado_refusals'").Scan(&plan); err != nil || plan != "fado_refusals_by fado_refusals_document fado_refusals_pkey fado_refusals_table" {
		t.Errorf("the indexes of the refusals: %s, %v", plan, err)
	}
}

// A month nobody made the parts of ahead gets them with its first entry,
// by either writer, and a clock that goes back keeps to the later month.
func TestAMonthThatWasNotMade(t *testing.T) {
	onPostgres(t)
	ctx := context.Background()
	clock := &still{now: time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "test.fado")
	s := openTimed(t, path, clock, keepAll(24))
	letGoNow(t, s)
	oneOfEach(t, s, 1)
	clock.set(time.Date(2026, 5, 10, 9, 0, 0, 0, time.UTC))
	// A sign-in that is let through is written with its session, by the
	// writer of the documents; one that is taken back leaves no part.
	signIn := func(end string) {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := s.beginWriter(ctx, "BEGIN IMMEDIATE"); err != nil {
			t.Fatal(err)
		}
		if err := s.logSignIn(ctx, s.writer, s.now().Unix(), "ann", "password", "10.0.0.7", true); err != nil {
			t.Fatal(err)
		}
		if _, err := s.writer.ExecContext(ctx, end); err != nil {
			t.Fatal(err)
		}
	}
	signIn("ROLLBACK")
	if got := partsOf(t, s, "fado_sign_ins"); !slices.Equal(got, []int{202601, 202602}) {
		t.Errorf("after a sign-in that was taken back: %v", got)
	}
	signIn("COMMIT")
	if got := partsOf(t, s, "fado_sign_ins"); !slices.Equal(got, []int{202601, 202602, 202605}) {
		t.Errorf("after a sign-in in May: %v", got)
	}
	oneOfEach(t, s, 2)
	clock.set(time.Date(2026, 4, 30, 9, 0, 0, 0, time.UTC))
	tryPay(t, s, refusedAgent, "P-3", "PL61")
	where := func(want string) {
		t.Helper()
		var got string
		if err := s.db.QueryRow("SELECT string_agg(month::text, ' ' ORDER BY seq) FROM fado_refusals").Scan(&got); err != nil || got != want {
			t.Errorf("the months of the refusals: %s, want %s, %v", got, want, err)
		}
	}
	where("202601 202605 202605")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openTimed(t, path, clock, keepAll(24))
	tryPay(t, s, refusedAgent, "P-4", "PL61")
	where("202601 202605 202605 202605")
	// An entry written without the lock of the log is refused.
	db := behind(t, path)
	defer db.Close()
	if _, err := db.Exec("INSERT INTO fado_sign_ins (at, user, way, address, ok) VALUES (1, 'x', 'x', 'x', 0)"); err == nil || !strings.Contains(err.Error(), monthSetting) {
		t.Errorf("an entry without its month: %v", err)
	}
}

// Somebody who reads a log for long holds a month back, and holds up
// nobody else for longer than the wait.
func TestAReaderHoldsAMonthBack(t *testing.T) {
	onPostgres(t)
	ctx := context.Background()
	clock := &still{now: time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "test.fado")
	s := openTimed(t, path, clock, keepAll(1))
	oneOfEach(t, s, 1)
	clock.set(time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC))
	oneOfEach(t, s, 2)
	db := behind(t, path)
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRow("SELECT count(*) FROM fado_reads").Scan(&n); err != nil || n != 2 {
		t.Fatalf("%d reads, %v", n, err)
	}
	began := time.Now()
	if err := s.keepLogs(ctx); err == nil {
		t.Error("the month went while somebody read it")
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it waited %v", took)
	}
	oneOfEach(t, s, 3)
	// The reads are all there and no line says otherwise; the logs nobody
	// reads went without them.
	if countOfTable(t, s, "fado_reads") != 3 {
		t.Error("the month went while somebody read it")
	}
	var gone string
	if err := s.db.QueryRow("SELECT string_agg(log, ' ' ORDER BY log) FROM fado_let_go").Scan(&gone); err != nil || gone != "refusals sign_ins usage" {
		t.Errorf("the lines are of %q, %v", gone, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	letGoNow(t, s)
	if got := monthsIn(t, s, &keptLogs[0]); got != "2026-03×2" {
		t.Errorf("the reads: %s", got)
	}
}

// Whoever runs the database is told why old entries stay.
func TestEntriesPastTheirTimeAreTold(t *testing.T) {
	clock := &still{now: time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)}
	path := filepath.Join(t.TempDir(), "test.fado")
	s := openTimed(t, path, clock, keepAll(1))
	oneOfEach(t, s, 1)
	clock.set(time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC))
	oneOfEach(t, s, 2)
	db := behind(t, path)
	defer db.Close()
	// Nothing can be written down of a letting go of the reads, and so
	// nothing of them goes; the other logs are held back by none of it.
	fault := "CREATE TRIGGER no_line BEFORE INSERT ON fado_let_go WHEN NEW.log = 'reads' BEGIN SELECT RAISE(ABORT, 'the disk is full'); END"
	if s.be.postgres {
		fault = "ALTER TABLE fado_let_go ADD CONSTRAINT the_disk_is_full CHECK (log <> 'reads')"
	}
	if _, err := db.Exec(fault); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	told := make(chan error, 1)
	s, err := Open(path, Options{Now: clock.Now, KeepLogs: keepAll(1), KeepLogsFailed: func(err error) { told <- err }, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	select {
	case err := <-told:
		if text := err.Error(); !strings.Contains(text, "reads") || !strings.Contains(strings.ReplaceAll(text, "_", " "), "the disk is full") {
			t.Errorf("told: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("nobody was told")
	}
	for i := range keptLogs {
		want := "2026-03×1"
		if keptLogs[i].name == LogReads {
			want = "2026-01×1 2026-03×1"
		}
		if got := monthsIn(t, s, &keptLogs[i]); got != want {
			t.Errorf("the log %s holds %s, want %s", keptLogs[i].name, got, want)
		}
	}
}
