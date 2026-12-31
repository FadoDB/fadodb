package store

import (
	"context"
	"path/filepath"
	"testing"
)

// BenchmarkCreate measures the making of a document by the making a
// class of today has, create (ADR-0131, item 5): the values given, the
// defaults, every formula, the row, the history row and the event. The
// database grows by a document with every round, so the rounds are
// counted and not timed: run it with -benchtime 2000x.
func BenchmarkCreate(b *testing.B) {
	s, err := Open(filepath.Join(b.TempDir(), "bench.fado"), Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, err := s.defineOpen(ctx, []byte(benchFlow), asSetup); err != nil {
		b.Fatal(err)
	}
	values := Values{"amount": 500, "qty": 5, "note": "n"}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := s.Create(ctx, "Flow", values, As(alice)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSet measures a save of a document by the staying move a class
// of today has, save, which is the command set (ADR-0131, item 10): one
// value changed, the recalculation, the history row and the event, and
// the document stays in its state.
func BenchmarkSet(b *testing.B) {
	s, err := Open(filepath.Join(b.TempDir(), "bench.fado"), Options{})
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, err := s.defineOpen(ctx, []byte(benchFlow), asSetup); err != nil {
		b.Fatal(err)
	}
	doc, err := s.Create(ctx, "Flow", Values{"amount": 500, "qty": 5, "note": "n"})
	if err != nil {
		b.Fatal(err)
	}
	amounts := [2]Values{{"amount": 500}, {"amount": 600}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		if _, err := s.Set(ctx, "Flow", doc.ID, amounts[i%2], As(alice)); err != nil {
			b.Fatal(err)
		}
	}
}
