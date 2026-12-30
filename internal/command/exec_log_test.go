package command

import (
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/internal/store"
)

// The command that reads every log (ADR-0139, item 11): an administrator
// finds in one list who prepared a payment, who tried to pay it and that
// they were refused, and no value of the payment.
func TestLogAnswersEveryLog(t *testing.T) {
	s := payments(t, false)
	run(t, s, payer, "set", `{"class": "Payment", "id": "P-2041", "values": {"account": "`+falseAccount+`"}, "for": "ann"}`)
	refused(t, s, payer, "transition", `{"class": "Payment", "id": "P-2041", "transition": "pay", "for": "ann"}`)

	// Tomek may not read a payment, and sees the steps on it.
	if e := refused(t, s, tomek, "get", `{"class": "Payment", "id": "P-2041"}`); e.Code != store.CodeUnknownDocument {
		t.Fatalf("Tomek reads the payment: %+v", e)
	}
	got := run(t, s, tomek, "log", `{"class": "payment", "id": "P-2041", "logs": ["events", "refusals"]}`)
	want := `{"entries":[` +
		`{"at":"2026-11-13T09:30:00Z","by":"payer","for":"ann","kind":"agent","log":"events","on":"Payment/P-2041","outcome":"done","seq":5,"what":"set"},` +
		`{"at":"2026-11-13T09:30:00Z","by":"marek","kind":"person","log":"events","on":"Payment/P-2041","outcome":"done","seq":1,"what":"create"},` +
		`{"at":"2026-11-13T09:30:00Z","by":"tomek","code":"unknown_document","kind":"person","log":"refusals","on":"Payment/P-2041","outcome":"refused","seq":2,"what":"get"},` +
		`{"at":"2026-11-13T09:30:00Z","by":"payer","code":"guard_false","for":"ann","kind":"agent","log":"refusals","on":"Payment/P-2041","outcome":"refused","seq":1,"what":"pay"}]}`
	if text(got) != want {
		t.Fatalf("log answers\n%s, want\n%s", text(got), want)
	}

	// Everything at once, and no account and no amount in it.
	all := text(run(t, s, tomek, "log", `{}`))
	for _, value := range []string{falseAccount, rightAccount, "18400"} {
		if strings.Contains(all, value) {
			t.Errorf("the log tells the value %s: %s", value, all)
		}
	}

	// Page by page it is the same entries.
	entries := run(t, s, tomek, "log", `{}`)["entries"].([]any)
	var paged []any
	after := ""
	for range entries {
		page := run(t, s, tomek, "log", `{"limit": 2, "after": "`+after+`"}`)
		paged = append(paged, page["entries"].([]any)...)
		next, more := page["next"].(string)
		if !more {
			break
		}
		after = next
	}
	if text(paged) != text(entries) {
		t.Errorf("by twos the log is\n%s, and at once\n%s", text(paged), text(entries))
	}

	// The period, and who did it.
	for object, want := range map[string]int{
		`{"by": "payer"}`:                                  2,
		`{"by": "payer", "logs": ["refusals"]}`:            1,
		`{"by": "zoe"}`:                                    0,
		`{"since": "2026-11-13T09:30:01Z"}`:                0,
		`{"by": "payer", "since": "2026-11-13T09:30:00Z"}`: 2,
		`{"by": "payer", "since": "2026-11-13T10:30:00+01:00", "until": "2026-11-13 09:30:01"}`: 2,
		`{"by": "payer", "since": 1794562200}`:                                                  2,
		`{"until": "2026-11-13 09:30:00"}`:                                                      0,
		`{"table": "suppliers"}`:                                                                1,
		`{"class": "Payment", "logs": ["reads"]}`:                                               0,
	} {
		if got := run(t, s, tomek, "log", object)["entries"].([]any); len(got) != want {
			t.Errorf("%s answers %d entries, want %d: %s", object, len(got), want, text(got))
		}
	}

	// It is an administrator's, and who asks and may not is refused.
	for object, want := range map[string]*store.Error{
		`{}`:                                   {Code: store.CodeForbidden, Path: "/system/administrators"},
		`{"class": "Payment", "id": "P-2041"}`: {Code: store.CodeForbidden, Path: "/system/administrators"},
	} {
		if e := refused(t, s, marek, "log", object); e.Code != want.Code || e.Path != want.Path {
			t.Errorf("%s of Marek: %+v", object, e)
		}
	}
	for object, code := range map[string]string{
		`{"logs": ["payments"]}`: store.CodeNotInValues,
		`{"since": "yesterday"}`: store.CodeBadValue,
		`{"until": "tomorrow"}`:  store.CodeBadValue,
		`{"limit": 1001}`:        store.CodeBadValue,
		`{"limit": "many"}`:      CodeBadJSON,
		`{"logs": "refusals"}`:   CodeBadJSON,
		`{"after": "seq 4"}`:     store.CodeBadValue,
		`{"id": "P-2041"}`:       store.CodeBadValue,
	} {
		if e := refused(t, s, tomek, "log", object); e.Code != code {
			t.Errorf("%s: %+v", object, e)
		}
	}
}

// The text of the command names the logs there are.
func TestLogNamesTheLogs(t *testing.T) {
	cmd, _ := Lookup("log")
	for _, f := range cmd.Fields {
		if f.Name != "logs" {
			continue
		}
		_, named, _ := strings.Cut(f.Does, "of ")
		named, _, _ = strings.Cut(named, ";")
		if want := strings.Join(store.Logs(), ", "); named != want {
			t.Errorf("the command names the logs\n%s, and there are\n%s", named, want)
		}
		return
	}
	t.Error("log takes no logs")
}
