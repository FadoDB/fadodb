package fado_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
)

// The chapter on every log at once (ADR-0139, item 11): the test takes
// the class out of the chapter, plays its story step by step, and holds
// the two questions and their answers, the names of the logs and the
// table of refusals to what the engine answers.
func TestEveryLogAtOnce(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "every-log-at-once.md"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Date(2026, 11, 17, 8, 0, 0, 0, time.UTC)
	db := notionDB(t, fado.Options{Users: true, Now: func() time.Time { return now }})
	at := func(clock string) {
		t.Helper()
		if now, err = time.Parse("2006-01-02 15:04", "2026-11-18 "+clock); err != nil {
			t.Fatal(err)
		}
	}
	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators}})
	tomekIs := fado.Principal{ID: "tomek", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators}}
	tomek, marek := fado.As(tomekIs), person("marek", "finance")
	payer := func(groups ...string) fado.Option {
		return fado.As(fado.Principal{ID: "payer", Kind: fado.ActorAgent, Groups: groups})
	}
	for _, name := range []string{"payables", "finance"} {
		if _, err := db.CreateGroup(ctx, fado.Group{Name: name}, olga); err != nil {
			t.Fatal(err)
		}
	}
	at("08:30")
	if _, err := db.DefineClass(ctx, notionClass(t, page), setup); err != nil {
		t.Fatal(err)
	}
	at("08:31")
	if _, err := db.CreateUser(ctx, fado.User{ID: "payer", Kind: fado.ActorAgent, Groups: []string{"payables"}}, olga); err != nil {
		t.Fatal(err)
	}

	story := taleOf(t, page)
	at("09:00")
	_, err = db.Create(ctx, "Payment", fado.Values{"supplier": "Nordic Paper", "amount": "18400.00 EUR", "account": "PL27 1140", "approved_account": "PL27 1140"}, marek, fado.WithID("P-2041"))
	story.step(1, told(err))
	at("09:10")
	_, err = db.Set(ctx, "Payment", "P-2041", fado.Values{"account": "PL61 1090"}, payer("payables"))
	story.step(2, told(err))
	at("09:11")
	_, err = db.Transition(ctx, "Payment", "P-2041", "pay", nil, payer("payables"))
	story.step(3, told(err))
	at("11:30")
	both := []string{"payables", "finance"}
	_, err = db.SetUser(ctx, "payer", fado.UserEdit{Groups: &both}, olga)
	story.step(4, told(err))
	at("11:40")
	_, err = db.Set(ctx, "Payment", "P-2041", fado.Values{"approved_account": "PL61 1090"}, payer(both...))
	story.step(5, told(err))
	at("11:41")
	_, err = db.Transition(ctx, "Payment", "P-2041", "pay", nil, payer(both...))
	story.step(6, told(err))
	at("18:05")
	_, err = db.Get(ctx, "Payment", "P-2041", tomek)
	story.step(7, told(err))
	at("18:06")
	asked := func(marker string) (string, fado.LogPage) {
		t.Helper()
		answered, err := db.Exec(ctx, tomekIs, "log", []byte(fenced(t, page, marker)))
		if err != nil {
			t.Fatal(err)
		}
		var out fado.LogPage
		if err := json.Unmarshal(answered, &out); err != nil {
			t.Fatal(err)
		}
		return string(answered), out
	}
	text, day := asked("the day")
	story.step(8, fmt.Sprintf("%d entries", len(day.Entries)))
	since := fado.LogFilter{Since: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)}
	_, err = db.Log(ctx, since, marek)
	story.step(9, told(err))
	story.done()

	// What Tomek reads, and none of the accounts.
	var got [][]string
	for _, e := range day.Entries {
		outcome := e.Outcome
		if e.Code != "" {
			outcome += ", " + e.Code
		}
		got = append(got, []string{e.At.Format("15:04"), e.Log, e.By, e.What, e.On, outcome})
	}
	if want := rows(marked(t, page, "the log")); !reflect.DeepEqual(got, want) {
		t.Errorf("the log is\n%q\nand the chapter says\n%q", got, want)
	}
	for _, value := range []string{"PL27", "PL61", "Nordic", "18400"} {
		if strings.Contains(text, value) {
			t.Errorf("the log tells %s: %s", value, text)
		}
	}

	// The refusals of the payment, as the chapter shows them.
	text, _ = asked("the refusals of P-2041")
	var have, want any
	if err := json.Unmarshal([]byte(text), &have); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(fenced(t, page, "the answer")), &want); err != nil {
		t.Fatalf("the answer the chapter shows: %v", err)
	}
	if !reflect.DeepEqual(have, want) {
		t.Errorf("log answers\n%s\nand the chapter shows\n%s", text, fenced(t, page, "the answer"))
	}

	// Page by page it is the day, and the refusal of Marek's question,
	// which is newer than the first page, is on none of them.
	since.Limit = 4
	first, err := db.Log(ctx, since, tomek)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Get(ctx, "Payment", "P-2041", tomek); err == nil {
		t.Fatal("Tomek reads the payment")
	}
	paged := first.Entries
	for next := first.Next; next != ""; {
		f := since
		f.After = next
		more, err := db.Log(ctx, f, tomek)
		if err != nil {
			t.Fatal(err)
		}
		paged, next = append(paged, more.Entries...), more.Next
	}
	if len(paged) != len(day.Entries)+1 || !reflect.DeepEqual(paged[1:], day.Entries) {
		t.Errorf("page by page the day is\n%+v, and at once\n%+v", paged, day.Entries)
	}

	// The members of an entry and the names of the logs, which the refusal
	// of a wrong name lists.
	members := map[string]bool{}
	for _, row := range rows(marked(t, page, "an entry")) {
		for _, name := range strings.Split(row[0], ", ") {
			members[name] = true
		}
	}
	members["version"] = true // told in the row of seq
	entry := reflect.TypeFor[fado.LogEntry]()
	for i := range entry.NumField() {
		name, _, _ := strings.Cut(entry.Field(i).Tag.Get("json"), ",")
		if !members[name] {
			t.Errorf("the chapter does not tell of the member %s of an entry", name)
		}
		delete(members, name)
	}
	if len(members) != 0 {
		t.Errorf("the chapter tells of members an entry does not have: %v", members)
	}
	var named []string
	for _, row := range rows(marked(t, page, "the logs")) {
		named = append(named, row[0])
	}
	_, err = db.Log(ctx, fado.LogFilter{Logs: []string{"payments"}}, tomek)
	var refusal *fado.Error
	if !errors.As(err, &refusal) || refusal.Hint != "the logs are "+strings.Join(named, ", ") {
		t.Errorf("the chapter lists the logs %v, and the engine says %+v", named, refusal)
	}

	// What is refused.
	events, err := db.Log(ctx, fado.LogFilter{Logs: []string{"events"}, Limit: 1}, tomek)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(f fado.LogFilter, as fado.Option) func(row []string) {
		return func(row []string) {
			_, err := db.Log(ctx, f, as)
			wantRefusal(t, row, err)
		}
	}
	checks(t, page, "what is refused", map[string]func(row []string){
		"is no database administrator":                  refused(fado.LogFilter{}, marek),
		"names a log there is not":                      refused(fado.LogFilter{Logs: []string{"payments"}}, tomek),
		"names a document without its class":            refused(fado.LogFilter{ID: "P-2041"}, tomek),
		"asks for more than 1,000 entries at once":      refused(fado.LogFilter{Limit: 1001}, tomek),
		"gives a period that ends before it begins":     refused(fado.LogFilter{Since: now, Until: now.Add(-time.Hour)}, tomek),
		"gives an after of a question about other logs": refused(fado.LogFilter{After: events.Next}, tomek),
	})
}
