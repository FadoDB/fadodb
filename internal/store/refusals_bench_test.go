package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The benchmarks of the log of refusals (ADR-0136): one payment on disk
// that its guard refuses, first with no entry, as before the log; then
// with the entry each refusal leaves; and then the same refusal again
// within a minute, which is counted and not written. They write to disk
// and run only with FADODB_BENCH_DIR, like BenchmarkReadPastRule.

// benchPayments is a database on disk with the class of the payments.
func benchPayments(b *testing.B) (*Store, *still) {
	b.Helper()
	dir := os.Getenv("FADODB_BENCH_DIR")
	if dir == "" {
		b.Skip("set FADODB_BENCH_DIR to a directory on disk to run the benchmarks of the log of refusals")
	}
	path := filepath.Join(dir, fmt.Sprintf("refusals-%d.fado", time.Now().UnixNano()))
	b.Cleanup(func() {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			os.Remove(path + suffix)
		}
	})
	clock := &still{now: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)}
	s, err := Open(path, Options{Now: clock.Now})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { s.Close() })
	if _, err := s.DefineClass(context.Background(), []byte(`{"name": "Payment", "variables": {"account": {"type": "text"}, "approved_account": {"type": "text"}},
		"states": {"initial": "matched", "list": ["matched", "paid"]},
		"transitions": [{"name": "pay", "from": "matched", "to": "paid", "guard": "account = approved_account"}],
		"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"pay": "TRUE"}}}`), asSetup); err != nil {
		b.Fatal(err)
	}
	return s, clock
}

func benchRefused(b *testing.B, apart time.Duration, keep bool) {
	b.Helper()
	s, clock := benchPayments(b)
	ctx := context.Background()
	d, err := s.Create(ctx, "Payment", Values{"account": "PL61 1090", "approved_account": "PL27 1140"}, As(refusedAgent))
	if err != nil {
		b.Fatal(err)
	}
	tried := Tried{Command: "transition", Change: true, Name: "pay", Class: "Payment", ID: d.ID}
	at := clock.now
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		_, err := s.Transition(ctx, "Payment", d.ID, "pay", nil, As(refusedAgent))
		if err == nil {
			b.Fatal("the payment is not refused")
		}
		if !keep {
			continue
		}
		if err := s.KeepRefusal(ctx, refusedAgent, tried, err); err != nil {
			b.Fatal(err)
		}
		at = at.Add(apart)
		clock.set(at)
	}
}

// BenchmarkRefusedMove is the refusal alone, which leaves nothing.
func BenchmarkRefusedMove(b *testing.B) { benchRefused(b, 0, false) }

// BenchmarkRefusedMoveKept is the refusal and its entry: each comes a
// minute after the one before, so none is counted.
func BenchmarkRefusedMoveKept(b *testing.B) { benchRefused(b, 2*time.Minute, true) }

// BenchmarkRefusedMoveCounted is the refusal that comes again within the
// minute of the first.
func BenchmarkRefusedMoveCounted(b *testing.B) { benchRefused(b, 0, true) }

// benchRefusedBatch is a batch of 1,000 payments on disk that are all
// refused by their guard: the batch alone, or with an entry for each
// document.
func benchRefusedBatch(b *testing.B, keep bool) {
	b.Helper()
	s, clock := benchPayments(b)
	ctx := context.Background()
	docs := make([]Values, 1000)
	for i := range docs {
		docs[i] = Values{"account": "PL61 1090", "approved_account": "PL27 1140"}
	}
	made, err := s.CreateMany(ctx, "Payment", docs, As(refusedAgent))
	if err != nil {
		b.Fatal(err)
	}
	ids := make([]string, len(made))
	for i, d := range made {
		ids[i] = d.ID
	}
	tried := Tried{Command: "transition_many", Change: true, Name: "pay", Class: "Payment"}
	at := clock.now
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		moves, err := s.TransitionMany(ctx, "Payment", "pay", ids, nil, As(refusedAgent))
		if err != nil {
			b.Fatal(err)
		}
		if !keep {
			continue
		}
		if refused, err := s.KeepMoves(ctx, refusedAgent, tried, moves); err != nil || refused != len(ids) {
			b.Fatal(refused, err)
		}
		at = at.Add(2 * time.Minute)
		clock.set(at)
	}
}

// BenchmarkRefusedBatch is the batch alone, which leaves nothing.
func BenchmarkRefusedBatch(b *testing.B) { benchRefusedBatch(b, false) }

// BenchmarkRefusedBatchKept is the batch with its 1,000 entries: each
// comes a minute after the one before, so none is counted.
func BenchmarkRefusedBatchKept(b *testing.B) { benchRefusedBatch(b, true) }

// TestTheSizeOfARefusal says how many bytes of the file an entry takes,
// for the record; it writes 20,000 and runs only with FADODB_BENCH_DIR.
func TestTheSizeOfARefusal(t *testing.T) {
	if os.Getenv("FADODB_BENCH_DIR") == "" {
		t.Skip("set FADODB_BENCH_DIR to a directory on disk to measure the size of an entry")
	}
	const entries = 20_000
	for _, kind := range []struct {
		what  string
		tried Tried
		err   error
	}{
		{"a move whose guard does not hold", Tried{Command: "transition", Change: true, Name: "pay", Class: "Payment"}, guardRefused().(*Error).ruled("/transitions/pay/guard")},
		{"a set of one value with no right to it", Tried{Command: "set", Change: true, Class: "Payment", Values: Values{"approved_account": "PL61 1090 1014 0000 0712 1981 2874"}},
			hintf(CodeForbidden, "approved_account", "payer may not write approved_account", "").ruled("/rights/matched/approved_account/write")},
	} {
		clock := &still{now: time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)}
		s, _ := openStore(t, Options{Now: clock.Now})
		ctx := context.Background()
		pages := func() (n int64) {
			t.Helper()
			if err := s.db.QueryRowContext(ctx, "SELECT page_count * page_size FROM pragma_page_count, pragma_page_size").Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		before := pages()
		rows := make([]*refusalRow, 0, 100)
		for i := range entries {
			kind.tried.ID = fmt.Sprintf("01KDMZ8Q4T%016d", i)
			clock.set(clock.now.Add(time.Second))
			e := *(kind.err.(*Error))
			at := *e.at
			e.at = &at
			at.placed, at.version, at.state, at.classVersion = true, 3, "matched", 7
			r := s.refusalOf(Principal{ID: "payer", Kind: ActorAgent, For: "ann"}, &kind.tried, &e)
			rows = append(rows, r)
			if len(rows) == cap(rows) {
				if err := s.addRefusals(ctx, rows); err != nil {
					t.Fatal(err)
				}
				rows = rows[:0]
			}
		}
		t.Logf("%s: %d bytes an entry", kind.what, (pages()-before)/entries)
	}
}
