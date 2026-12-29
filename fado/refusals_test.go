package fado_test

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/fado"
)

// TestEveryRefusedCallIsKept goes over the calls of the package that take
// a caller, as an agent that acts for somebody who gave it no leave, and
// holds each to ADR-0136, item 1: a call that is refused leaves an entry,
// one and not two, by whichever door it came. A new call that forgets it
// fails here.
func TestEveryRefusedCallIsKept(t *testing.T) {
	ctx := context.Background()
	db, err := fado.Open(filepath.Join(t.TempDir(), "acme.fado"), fado.Options{Users: true, Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tomek := fado.As(fado.Principal{ID: "tomek", Kind: "person", System: []string{fado.GroupAdministrators}})
	entries := func(by string) []fado.Refusal {
		t.Helper()
		out, err := db.Refusals(ctx, fado.RefusalsFilter{By: by}, tomek)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	// What only asks, and a sign-in, which has a log of its own.
	asks := func(name string) bool { return strings.HasPrefix(name, "Preview") || strings.HasPrefix(name, "Try") }
	// These are not refused for whom the caller acts: what waits for
	// changes and what counts the design records ask class by class, a
	// file is put by anybody who has an id, and Whoami answers anybody.
	otherwise := map[string]bool{"Subscribe": true, "WaitForChanges": true, "DesignCounts": true, "PutBlob": true, "Whoami": true}

	value := reflect.ValueOf(db)
	option := reflect.TypeOf([]fado.Option{})
	failure := reflect.TypeOf((*error)(nil)).Elem()
	seen := 0
	for i := 0; i < value.NumMethod(); i++ {
		name, call := value.Type().Method(i).Name, value.Method(i)
		is := call.Type()
		if !is.IsVariadic() || is.In(is.NumIn()-1) != option || is.NumOut() == 0 || is.Out(is.NumOut()-1) != failure || otherwise[name] {
			continue
		}
		seen++
		who := "caller-of-" + name
		args := make([]reflect.Value, 0, is.NumIn())
		for j := 0; j < is.NumIn()-1; j++ {
			switch in := is.In(j); {
			case in == reflect.TypeOf((*context.Context)(nil)).Elem():
				args = append(args, reflect.ValueOf(ctx))
			case in == reflect.TypeOf((*io.Reader)(nil)).Elem():
				args = append(args, reflect.ValueOf(strings.NewReader("bytes")))
			case in == reflect.TypeOf((*io.Writer)(nil)).Elem():
				args = append(args, reflect.ValueOf(&bytes.Buffer{}))
			default:
				args = append(args, reflect.Zero(in))
			}
		}
		args = append(args, reflect.ValueOf(fado.As(fado.Principal{ID: who, Kind: "agent", For: "nobody-gave-leave"})))
		out := call.Call(args)
		refusal, _ := out[len(out)-1].Interface().(error)
		if refusal == nil {
			t.Errorf("%s was not refused: give it a case, or say why it is refused otherwise", name)
			continue
		}
		got := entries(who)
		switch {
		case asks(name):
			if len(got) != 0 {
				t.Errorf("%s only asks, and left %+v", name, got)
			}
		case len(got) != 1 || got[0].Command == "" || got[0].Kind != "agent" || got[0].For != "nobody-gave-leave" || got[0].Code != fado.ErrorCode(refusal):
			t.Errorf("%s was refused with %v and left %+v", name, refusal, got)
		}
	}
	if seen < 110 {
		t.Errorf("%d calls take a caller; the test found fewer than there are", seen)
	}

	mallory := fado.As(fado.Principal{ID: "mallory", Kind: "agent"})
	if _, err := db.WaitForChanges(ctx, fado.ChangeFilter{}, fado.Wait{Seconds: -1}, mallory); err == nil {
		t.Error("a wait of less than nothing was not refused")
	}
	if _, err := db.Subscribe(ctx, fado.ChangeFilter{Classes: []string{"Nothing"}}, mallory); err == nil {
		t.Error("a stream of a class there is not was not refused")
	}
	if got := entries("mallory"); len(got) != 2 || got[0].Command != "wait_for_changes" || got[1].Command != "subscribe" {
		t.Errorf("the stream and the wait left %+v", got)
	}
}
