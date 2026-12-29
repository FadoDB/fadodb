package analytics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
)

// The list over every class (ADR-0135) is the store's in a program that
// keeps the copy too: its pages, its totals, its figures and its counts
// are the ones a program without the copy answers, for each reader, and
// the copy is asked for none of them.

const everyBooks = `{
  "name": "Books",
  "title": "name",
  "variables": {
    "name": {"type": "text", "required": true},
    "newest":   {"mode": "live", "formula": "QUERY(SystemDocuments, {class, title, state, finished}, NOT finished, {-created_at})"},
    "by_class": {"mode": "live", "formula": "QUERY(SystemDocuments, {class, state, COUNT(id)})"},
    "how_many": {"type": "number", "mode": "live", "formula": "LOOKUP(SystemDocuments, COUNT(id), title > \"\")"},
    "seen":     {"type": "number", "mode": "live", "formula": "COUNT(newest)"}
  },
  "states": {"initial": "open", "list": ["open"]},
  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}
}`

func TestEvery_IsTheStoresBesideTheCopy(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "acme.fado")
	now := time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC)
	clock := func() time.Time { now = now.Add(time.Minute); return now }
	withCopy, err := fado.Open(path, fado.Options{Analytics: Engine{Threads: 2}, CopyEvery: time.Hour, Outbox: fado.OutboxOptions{Manual: true}, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	defer withCopy.Close()
	if _, err := withCopy.DefineClasses(ctx, [][]byte{[]byte(flowInvoice), []byte(everyBooks)}, olga); err != nil {
		t.Fatal(err)
	}
	ewa := person("ewa", "finance")
	var ids []string
	for i := 0; i < 40; i++ {
		d, err := withCopy.Create(ctx, "Invoice", fado.Values{"number": fmt.Sprintf("FV-%02d", i), "owner": []string{"jan", "ola", "ewa"}[i%3], "urgent": i%5 == 0}, ewa)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.ID)
	}
	if _, err := withCopy.TransitionMany(ctx, "Invoice", "file", ids[:15], nil, ewa); err != nil {
		t.Fatal(err)
	}
	if _, err := withCopy.Create(ctx, "Books", fado.Values{"name": "Acme"}, ewa, fado.WithID("acme")); err != nil {
		t.Fatal(err)
	}
	if err := withCopy.FeedCopy(ctx); err != nil {
		t.Fatal(err)
	}
	plain, err := fado.Open(path, fado.Options{Outbox: fado.OutboxOptions{Manual: true}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()

	said := func(v any, err error) string {
		var refusal *fado.Error
		if errors.As(err, &refusal) {
			return "refused: " + refusal.Code
		}
		if err != nil {
			return "failed: " + err.Error()
		}
		text, _ := json.Marshal(v)
		return string(text)
	}
	before, answered := withCopy.CopyState().Answers, 0
	for name, who := range map[string][]fado.Option{"ewa, who reads all": {ewa}, "jan": {person("jan")}, "somebody who reads no invoice": {person("zed")},
		"a content administrator with a reason": {fado.As(fado.Principal{ID: "root", Kind: fado.ActorPerson, System: []string{fado.GroupContentAdministrators}}), fado.Reason("audit of March")}} {
		same := func(what string, ask func(db *fado.DB) (any, error)) {
			t.Helper()
			got, want := said(ask(withCopy)), said(ask(plain))
			if got != want {
				t.Errorf("%s, %s:\nthe copy's program  %s\nthe store's program %s", name, what, got, want)
			}
			if len(got) > 2 && got[0] != 'r' && got[0] != 'f' {
				answered++
			}
		}
		for _, list := range []string{"newest", "by_class", "how_many", "seen"} {
			for _, read := range []fado.LiveRead{{}, {Limit: 2, Offset: 1}, {Where: `state = "review"`}} {
				if (list == "how_many" || list == "seen") && read.Limit > 0 {
					continue // a figure has no page
				}
				read.Class, read.ID, read.Variable = "Books", "acme", list
				same(list, func(db *fado.DB) (any, error) { return db.LivePage(ctx, read, who...) })
			}
		}
		for _, f := range []fado.Filter{{}, {Where: `NOT finished`, Order: []string{"title"}, Limit: 5, Offset: 2}, {Where: `class = "Invoice" AND state = "review"`, Order: []string{"-created_at"}}} {
			f.Class = "SystemDocuments"
			same("query", func(db *fado.DB) (any, error) { return db.Query(ctx, f, who...) })
			same("count", func(db *fado.DB) (any, error) { return db.Count(ctx, f, who...) })
		}
	}
	if answered < 40 {
		t.Errorf("only %d of the questions were answered", answered)
	}
	if state := withCopy.CopyState(); state.Answers != before || state.AskErr != nil {
		t.Errorf("the copy answered %d of the questions, and one in vain: %v; the list over every class is the store's", state.Answers-before, state.AskErr)
	}
}
