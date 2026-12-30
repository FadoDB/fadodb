package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// The benchmark of reading every log at once (ADR-0139, item 12): a
// million events over a hundred days, and a hundred thousand entries in
// each of the five logs that are written on their own. It writes to disk
// and runs only with FADODB_BENCH_DIR, like BenchmarkReadPastRule;
// FADODB_BENCH_EVENTS is another number of events.

func fillLogs(b *testing.B, s *Store, events int) (from time.Time) {
	b.Helper()
	from = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	begin, span := strconv.FormatInt(from.Unix(), 10), strconv.Itoa(100*24*3600)
	each := func(n int) string {
		return "WITH RECURSIVE c(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM c WHERE n < " + strconv.Itoa(n) + ") "
	}
	// n over the hundred days, in whole seconds.
	at := func(n int) string {
		return "(" + begin + " + CAST(n AS BIGINT) * " + span + " / " + strconv.Itoa(n) + ")"
	}
	own := events / 10
	who := "'user-' || (n % 200)"
	for _, stmt := range []string{
		"INSERT INTO events (event_id, class, doc_id, kind, name, from_state, to_state, actor_id, actor_kind, before_version, after_version, business_date, ts) " + each(events) +
			"SELECT '01K' || (10000000 + n) || '000000000000000', CASE WHEN n % 10000 = 0 THEN 'Rare' ELSE 'Payment' END, 'P-' || (n / 5), 'transition', 'approve', 'open', 'approved', " + who + ", 'person', 1, 2, 20000, " + at(events) + " FROM c",
		"INSERT INTO fado_reads (at, by_id, by_kind, by_for, command, class, tbl, documents, rules, reason, statement, args, blob, failure) " + each(own) +
			"SELECT " + at(own) + ", " + who + ", 'person', '', 'get', 'Payment', '', '[\"P-' || (n / 5) || '\"]', '[\"/access/read\"]', 'the audit of the year', '', '', '', '' FROM c",
		"INSERT INTO fado_refusals (seq, at, by_id, by_kind, command, change, name, class, doc_id, code, seal) " + each(own) +
			"SELECT n, " + at(own) + ", " + who + ", 'agent', 'transition', 1, 'approve', 'Payment', 'P-' || (n / 5), 'guard_false', " + map[bool]string{false: "x'01'", true: "'x'::bytea"}[s.be.postgres] + " FROM c",
		"INSERT INTO fado_sign_ins (at, user, way, address, ok) " + each(own) + "SELECT " + at(own) + ", " + who + ", 'password', '10.0.0.1', 1 FROM c",
		"INSERT INTO fado_usage (seq, at, day, connection, secrets, what, action, app, class, document, by_id, by_kind, by_for) " + each(own) +
			"SELECT n, " + at(own) + ", 20000, 'claude', 'server', '', 'ask', '', 'Payment', 'Payment/P-' || (n / 5), " + who + ", 'person', '' FROM c",
		"INSERT INTO fado_inlet_messages (at, inlet, status, code, document, took_ms) " + each(own) + "SELECT " + at(own) + " * 1000, 'orders', 'taken', '', 'Payment/P-' || (n / 5), 4 FROM c",
		"INSERT INTO fado_user_changes (user, what, at, by_id, by_kind, by_for, detail) " + each(1000) + "SELECT " + who + ", 'changed', " + at(1000) + ", 'olga', 'person', '', '{}' FROM c",
		"INSERT INTO definitions (what, name, version, defined_at, defined_by, defined_kind) " + each(1000) + "SELECT 'class', 'Class' || (n % 50), n, " + at(1000) + ", 'olga', 'person' FROM c",
	} {
		if _, err := s.writer.ExecContext(context.Background(), stmt); err != nil {
			b.Fatalf("%v\n%s", err, stmt)
		}
	}
	if s.be.postgres {
		// What Postgres does by itself a minute after so many rows came.
		if _, err := s.writer.ExecContext(context.Background(), "ANALYZE"); err != nil {
			b.Fatal(err)
		}
	}
	return from
}

func BenchmarkLog(b *testing.B) {
	dir := os.Getenv("FADODB_BENCH_DIR")
	if dir == "" {
		b.Skip("set FADODB_BENCH_DIR to a directory on disk to run the benchmark of reading every log")
	}
	events := 1_000_000
	if n, err := strconv.Atoi(os.Getenv("FADODB_BENCH_EVENTS")); err == nil {
		events = n
	}
	path := filepath.Join(dir, fmt.Sprintf("log-%d.fado", time.Now().UnixNano()))
	b.Cleanup(func() {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			os.Remove(path + suffix)
		}
	})
	s, err := Open(path, Options{})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { s.Close() })
	from := fillLogs(b, s, events)
	day := func(n int) time.Time { return from.Add(time.Duration(n) * 24 * time.Hour) }
	newest, err := s.Log(context.Background(), LogFilter{}, asSetup)
	if err != nil {
		b.Fatal(err)
	}
	for _, q := range []struct {
		name string
		f    LogFilter
	}{
		{"newest-100", LogFilter{}},
		{"newest-1000", LogFilter{Limit: 1000}},
		{"next-page", LogFilter{After: newest.Next}},
		{"last-day", LogFilter{Since: day(99)}},
		{"empty-since", LogFilter{Since: day(200)}},
		{"day-in-the-middle", LogFilter{Since: day(50), Until: day(51)}},
		{"first-day", LogFilter{Until: day(1)}},
		{"by-somebody", LogFilter{By: "user-7"}},
		{"by-nobody-known", LogFilter{By: "nobody"}},
		{"class", LogFilter{Class: "Payment"}},
		{"rare-class", LogFilter{Class: "Rare"}},
		{"class-unknown", LogFilter{Class: "None"}},
		{"document", LogFilter{Class: "Payment", ID: "P-100"}},
		{"one-log", LogFilter{Logs: []string{LogRefusals}}},
	} {
		b.Run(q.name, func(b *testing.B) {
			b.ReportAllocs()
			var got *LogPage
			for b.Loop() {
				if got, err = s.Log(context.Background(), q.f, asSetup); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(len(got.Entries)), "entries")
		})
	}
}
