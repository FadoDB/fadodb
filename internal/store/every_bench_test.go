package store

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

// everyWide is a database of a hundred classes in ten apps with 150,000
// documents, 60,000 of them in the first class, made over two years: the
// database ADR-0135 states its budget over. Each class lets finance read
// and whoever made a document. The documents are written into the tables
// of the classes as they stand, without their commits: what is measured
// reads those tables alone.
func everyWide(b *testing.B) *Store {
	b.Helper()
	path := filepath.Join(b.TempDir(), "every.fado")
	alteredOnPurpose(path) // rows without the commits that would have made them
	s, err := Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { s.Close() })
	ctx := context.Background()
	const classes, big, small = 100, 60000, 900 // and ten in each of the hundred, at the end
	for i := 0; i < 10; i++ {
		if _, err := s.DefineApp(ctx, []byte(fmt.Sprintf(`{"name": "App%d"}`, i)), asSetup); err != nil {
			b.Fatal(err)
		}
	}
	set := [][]byte{}
	for i := 0; i < classes; i++ {
		set = append(set, []byte(fmt.Sprintf(`{"name": "C%d", "app": "App%d", "title": "number", "variables": {"number": {"type": "text"}, "note": {"type": "text"}},
		  "states": {"initial": "draft", "list": ["draft", "review", "paid"], "final": ["paid"]},
		  "access": {"read": "CREATEDBY() = USER() OR INGROUP(\"finance\")", "create": "TRUE"}}`, i, i%10)))
	}
	set = append(set, []byte(`{"name": "Desk", "variables": {"n": {"type": "text"},
	  "open": {"mode": "live", "formula": "QUERY(SystemDocuments, {app, COUNT(id)}, NOT finished)"}},
	  "states": {"initial": "a", "list": ["a"], "final": ["a"]}, "access": {"read": "TRUE", "create": "TRUE"}}`))
	if _, err := s.DefineClasses(ctx, set, asSetup); err != nil {
		b.Fatal(err)
	}
	if _, err := s.Create(ctx, "Desk", Values{}, As(benchReader), WithID("d")); err != nil {
		b.Fatal(err)
	}
	const years = 2 * 365 * 24 * 3600 * 1000
	for i := 0; i < classes; i++ {
		n := small + 10
		if i == 0 {
			n = big
		}
		if _, err := s.writer.ExecContext(ctx, fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %d)
			INSERT INTO "doc_C%d" ("id", "title", "state", "version", "class_version", "created_at", "updated_at", "state_entered_at", "created_by", "updated_by", "state_entered_by", "number", "note")
			SELECT 'D' || i, 'FV-' || i, CASE i %% 10 WHEN 0 THEN 'draft' WHEN 1 THEN 'review' ELSE 'paid' END, 1, 1, m, m, m, u, u, u, 'FV-' || i, 'a note of the length that notes have'
			FROM (SELECT i, %d + i * %d + %d AS m, 'user' || (i %% 300) AS u FROM n)`,
			n, i, start.UnixMilli()-years, years/n, i*37)); err != nil {
			b.Fatal(err)
		}
	}
	return s
}

// benchEvery measures a page of the list over every class.
func benchEvery(b *testing.B, f Filter, who Principal, want int) {
	s := everyWide(b)
	ctx := context.Background()
	f.Class = "SystemDocuments"
	ask := func() {
		docs, err := s.Query(ctx, f, As(who))
		if err != nil || len(docs) != want {
			b.Fatalf("%d documents, %v; want %d", len(docs), err, want)
		}
	}
	for i := 0; i < 5; i++ {
		ask()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		ask()
	}
}

// BenchmarkEveryNewest reads the newest fifty documents of every class,
// a hundred classes with 150,000 documents: the budget of ADR-0135 is
// under 50 ms, and the gate watches it.
func BenchmarkEveryNewest(b *testing.B) {
	benchEvery(b, Filter{Order: []string{"-created_at"}, Limit: 50}, benchReader, 50)
}

// BenchmarkEveryStarted reads the newest fifty that one person started,
// of the five hundred that person did.
func BenchmarkEveryStarted(b *testing.B) {
	benchEvery(b, Filter{Where: "CREATEDBY() = USER()", Order: []string{"-created_at"}, Limit: 50}, Principal{ID: "user7"}, 50)
}

// BenchmarkEveryStartedNone reads the same for somebody who started
// nothing, whom no index serves: every document is looked at.
func BenchmarkEveryStartedNone(b *testing.B) {
	benchEvery(b, Filter{Where: "CREATEDBY() = USER()", Order: []string{"-created_at"}, Limit: 50}, Principal{ID: "nobody"}, 0)
}

// BenchmarkEveryOpenByApp reads how many documents are not finished in
// each app, a live list of totals.
func BenchmarkEveryOpenByApp(b *testing.B) {
	s := everyWide(b)
	ctx := context.Background()
	ask := func() {
		v, err := s.LivePage(ctx, LiveRead{Class: "Desk", ID: "d", Variable: "open"}, As(benchReader))
		if err != nil || len(v.Rows) != 10 {
			b.Fatalf("%v, %v; want ten apps", v, err)
		}
	}
	for i := 0; i < 5; i++ {
		ask()
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		ask()
	}
}
