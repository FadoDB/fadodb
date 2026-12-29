package fado_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
)

// The chapter on the log of refusals (ADR-0136): the test takes the class
// out of the chapter, plays its story step by step, and holds the
// command and its answer, the log Tomek reads and the table of refusals
// to what the engine answers.
func TestTheLogOfRefusals(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "the-log-of-refusals.md"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Unix(1794992400, 0).UTC()
	db := notionDB(t, fado.Options{Now: func() time.Time { return now }})
	if _, err := db.DefineClass(ctx, notionClass(t, page), setup); err != nil {
		t.Fatal(err)
	}
	marekIs := fado.Principal{ID: "marek", Kind: fado.ActorPerson, Groups: []string{"finance"}}
	marek, zoe := fado.As(marekIs), person("zoe", "sales")
	payer := fado.As(fado.Principal{ID: "payer", Kind: fado.ActorAgent, Groups: []string{"payables"}})
	tomek := fado.As(fado.Principal{ID: "tomek", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators}})

	story := taleOf(t, page)
	_, err = db.Create(ctx, "Payment", fado.Values{"supplier": "Nordic Paper", "amount": "18400.00 EUR", "account": "PL27 1140", "approved_account": "PL27 1140"}, marek, fado.WithID("P-2041"))
	story.step(1, told(err))
	_, err = db.Set(ctx, "Payment", "P-2041", fado.Values{"account": "PL61 1090"}, payer)
	story.step(2, told(err))
	pay := func() string {
		_, err := db.Transition(ctx, "Payment", "P-2041", "pay", nil, payer)
		return told(err)
	}
	story.step(3, pay())
	now = now.Add(10 * time.Second)
	_, err = db.Set(ctx, "Payment", "P-2041", fado.Values{"approved_account": "PL61 1090"}, payer)
	story.step(4, told(err))
	answers := map[string]bool{}
	for range 5 {
		now = now.Add(7 * time.Second)
		answers[pay()] = true
	}
	var all []string
	for a := range answers {
		all = append(all, a)
	}
	story.step(5, strings.Join(all, " or "))
	now = now.Add(time.Hour)
	answered, err := db.Exec(ctx, marekIs, "refusals", []byte(fenced(t, page, "what was refused on P-2041")))
	if err != nil {
		t.Fatal(err)
	}
	var have, want struct{ Refusals []map[string]any }
	if err := json.Unmarshal(answered, &have); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(fenced(t, page, "the answer")), &want); err != nil {
		t.Fatalf("the answer the chapter shows: %v", err)
	}
	story.step(6, fmt.Sprintf("%d entries", len(have.Refusals)))
	if !reflect.DeepEqual(have, want) {
		t.Errorf("refusals answers\n%s\nand the chapter shows\n%s", answered, fenced(t, page, "the answer"))
	}
	_, err = db.Get(ctx, "Payment", "P-2041", zoe)
	story.step(7, told(err))
	_, err = db.Refusals(ctx, fado.RefusalsFilter{Class: "Payment", ID: "P-2041"}, zoe)
	story.step(8, told(err))
	log, err := db.Refusals(ctx, fado.RefusalsFilter{}, tomek)
	if err != nil {
		t.Fatal(err)
	}
	story.step(9, fmt.Sprintf("%d entries", len(log)))
	story.done()

	// The payment is as the agent's one change left it.
	doc, err := db.Get(ctx, "Payment", "P-2041", marek)
	if err != nil {
		t.Fatal(err)
	}
	if events, err := db.History(ctx, "Payment", "P-2041", marek); err != nil || doc.Version != 2 || len(events) != 2 {
		t.Errorf("the payment is at version %d with %d events: %v", doc.Version, len(events), err)
	}

	// What Tomek reads.
	var got [][]string
	for _, r := range log {
		var more []string
		if len(r.Variables) > 0 {
			more = append(more, "variables "+strings.Join(r.Variables, " "))
		}
		if r.Times > 0 {
			more = append(more, fmt.Sprintf("%d times more, after entry %d", r.Times, r.Of))
		}
		if r.Hidden {
			more = append(more, "hidden")
		}
		if len(r.Values) > 0 {
			more = append(more, fmt.Sprintf("values %v", r.Values))
		}
		got = append(got, []string{fmt.Sprint(r.Seq), r.By, strings.TrimSpace(r.Command + " " + r.Name), r.Code, r.Path, strings.Join(more, ", ")})
	}
	if want := rows(marked(t, page, "the log")); !reflect.DeepEqual(got, want) {
		t.Errorf("the log is\n%q\nand the chapter says\n%q", got, want)
	}

	// What is refused.
	refused := func(f fado.RefusalsFilter, as fado.Option) func(row []string) {
		return func(row []string) {
			_, err := db.Refusals(ctx, f, as)
			wantRefusal(t, row, err)
		}
	}
	checks(t, page, "what is refused", map[string]func(row []string){
		"asks for the whole log, and is no database administrator": refused(fado.RefusalsFilter{}, marek),
		"asks about a document they may not read":                  refused(fado.RefusalsFilter{Class: "Payment", ID: "P-2041"}, zoe),
		"names a document without its class":                       refused(fado.RefusalsFilter{ID: "P-2041"}, tomek),
		"asks for more than 10,000 entries at once":                refused(fado.RefusalsFilter{Limit: 10_001}, tomek),
		"talks to people outside the company": refused(fado.RefusalsFilter{Class: "Payment", ID: "P-2041"},
			fado.As(fado.Principal{ID: "guide", Kind: fado.ActorAgent, Groups: []string{"payables"}, Outside: true})),
	})
}
