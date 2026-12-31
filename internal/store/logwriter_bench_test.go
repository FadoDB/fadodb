package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The benchmarks of the log's writer (ADR-0139): one caller moves a
// document from step to step, each step waiting for the one before,
// alone and beside other callers whose refusals are kept at the same
// time, 100 and 1,000 of them a second. A caller waits for its entry,
// and at most 16 wait at once; a refusal that comes when they do is not
// tried. kept/s is how many entries a second were written. Give them a
// number of steps (-benchtime 1000x): how fast the first steps go says
// little about the rest. They use nothing the engine had not before
// this writer, write to disk and run only with FADODB_BENCH_DIR, like
// BenchmarkReadPastRule.

func benchMoveBesideLogs(b *testing.B, perSecond int) {
	b.Helper()
	dir := os.Getenv("FADODB_BENCH_DIR")
	if dir == "" {
		b.Skip("set FADODB_BENCH_DIR to a directory on disk to run the benchmarks of the log's writer")
	}
	path := filepath.Join(dir, fmt.Sprintf("logs-%d.fado", time.Now().UnixNano()))
	b.Cleanup(func() {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			os.Remove(path + suffix)
		}
	})
	s, err := Open(path, Options{Synchronous: "FULL"})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { s.Close() })
	ctx := context.Background()
	if _, err := s.DefineClass(ctx, []byte(`{"name": "Shift", "variables": {"place": {"type": "text"}},
		"states": {"initial": "off", "list": ["off", "on"]},
		"transitions": [{"name": "start", "from": "off", "to": "on"}, {"name": "stop", "from": "on", "to": "off"}],
		"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"start": "TRUE", "stop": "TRUE"}}}`), asSetup); err != nil {
		b.Fatal(err)
	}
	d, err := s.Create(ctx, "Shift", Values{"place": "gate 2"}, As(refusedAgent))
	if err != nil {
		b.Fatal(err)
	}
	var kept atomic.Int64
	var callers sync.WaitGroup
	stop := make(chan struct{})
	keep := func(n int) {
		defer callers.Done()
		who := Principal{ID: fmt.Sprintf("agent-%d", n), Kind: ActorAgent}
		if err := s.KeepRefusal(ctx, who, Tried{Command: "create", Change: true, Class: "Shift"}, errf(CodeForbidden, "", "no")); err != nil {
			b.Error(err)
			return
		}
		kept.Add(1)
	}
	if perSecond > 0 {
		callers.Add(1)
		go func() {
			defer callers.Done()
			begun, sent, tried := time.Now(), 0, 0
			tick := time.NewTicker(time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-stop:
					return
				case <-tick.C:
				}
				for due := int(time.Since(begun).Seconds() * float64(perSecond)); tried < due; tried++ {
					if sent-int(kept.Load()) >= 16 {
						continue
					}
					sent++
					callers.Add(1)
					go keep(tried)
				}
			}
		}()
	}
	// The callers are given a moment first, so that what waits has
	// gathered when the steps begin.
	time.Sleep(500 * time.Millisecond)
	names := []string{"start", "stop"}
	b.ResetTimer()
	from := kept.Load()
	for i := range b.N {
		if _, err := s.Transition(ctx, "Shift", d.ID, names[i%2], nil, As(refusedAgent)); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "steps/s")
	if perSecond > 0 {
		b.ReportMetric(float64(kept.Load()-from)/b.Elapsed().Seconds(), "kept/s")
	}
	close(stop)
	callers.Wait()
}

// BenchmarkMoveAlone is the steps with nobody beside them.
func BenchmarkMoveAlone(b *testing.B) { benchMoveBesideLogs(b, 0) }

// BenchmarkMoveBeside100 is the steps beside 100 refusals a second.
func BenchmarkMoveBeside100(b *testing.B) { benchMoveBesideLogs(b, 100) }

// BenchmarkMoveBeside1000 is the steps beside 1,000 refusals a second.
func BenchmarkMoveBeside1000(b *testing.B) { benchMoveBesideLogs(b, 1000) }
