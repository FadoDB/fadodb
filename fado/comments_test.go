package fado_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/internal/command"
)

// The chapter on comments is a reference (ADR-0098): who may comment, what
// a comment keeps, and what is refused. TestCommentsChapter takes the
// class out of the chapter, plays its story step by step, and holds every
// table of the chapter to what the engine answers.
func TestCommentsChapter(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "comments.md"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ola, anna, piotr := person("ola"), person("anna", "approvers"), person("piotr")
	reader := fado.As(fado.Principal{ID: "reader", Kind: fado.ActorAgent, For: "ola"})
	db := notionDB(t, fado.Options{})
	if _, err := db.DefineClass(ctx, notionClass(t, page), setup); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Create(ctx, fado.SubstitutionClass, fado.Values{"by": "reader"}, ola); err != nil {
		t.Fatal(err)
	}
	on := func(c *fado.Comment, err error) string {
		if err != nil {
			return told(err)
		}
		return fmt.Sprintf("allowed, on version %d", c.Version)
	}
	versioned := func(doc *fado.Document, err error) string {
		if err != nil {
			return told(err)
		}
		return fmt.Sprintf("allowed, version %d", doc.Version)
	}

	story := taleOf(t, page)
	step := story.step
	trip, err := db.Create(ctx, "Trip", fado.Values{"what": "Taxi to the airport", "cost": "120.00 PLN"}, ola)
	step(1, versioned(trip, err))
	if err != nil {
		t.FailNow()
	}
	step(2, on(db.Comment(ctx, "Trip", trip.ID, "Why a taxi? The train is cheaper.", anna)))
	step(3, on(db.Comment(ctx, "Trip", trip.ID, "The last train had left.", ola)))
	step(4, on(db.Comment(ctx, "Trip", trip.ID, "Nice trip.", piotr)))
	if none, err := db.Comments(ctx, "Trip", trip.ID, piotr); err == nil && len(none) == 0 {
		step(5, "none")
	} else {
		step(5, fmt.Sprint(len(none), err))
	}
	if read, err := db.Get(ctx, "Trip", trip.ID, ola); err == nil {
		step(6, fmt.Sprintf("version %d", read.Version))
	} else {
		step(6, told(err))
	}
	byReader, err := db.Comment(ctx, "Trip", trip.ID, "The receipt says 23:40.", reader)
	step(7, on(byReader, err))
	all, err := db.Comments(ctx, "Trip", trip.ID, ola)
	var who []string
	for _, c := range all {
		w := c.ActorID
		if c.ActorFor != "" {
			w += " for " + c.ActorFor
		}
		who = append(who, w)
	}
	step(8, strings.Join(who, ", ")+fmt.Sprint(map[bool]string{true: "", false: " " + fmt.Sprint(err)}[err == nil]))
	keyed, err := db.Comment(ctx, "Trip", trip.ID, "Booked by phone.", ola, fado.Key("ola-9"))
	step(9, on(keyed, err))
	if again, err := db.Comment(ctx, "Trip", trip.ID, "Booked by phone.", ola, fado.Key("ola-9")); err == nil && again.ID == keyed.ID && again.TS == keyed.TS {
		step(10, "the same comment")
	} else {
		step(10, fmt.Sprint(again, err))
	}
	step(11, on(db.Comment(ctx, "Trip", trip.ID, "Booked online.", ola, fado.Key("ola-9"))))
	step(12, versioned(db.Transition(ctx, "Trip", trip.ID, "file", nil, ola)))
	step(13, on(db.Comment(ctx, "Trip", trip.ID, "As I read it.", ola, fado.Saw(1))))
	step(14, versioned(db.Transition(ctx, "Trip", trip.ID, "pay", nil, ola)))
	step(15, on(db.Comment(ctx, "Trip", trip.ID, "Paid back on 28 November.", anna)))
	evs, err := db.Events(ctx, "Trip", trip.ID, ola)
	var kinds []string
	for _, e := range evs {
		kinds = append(kinds, e.Kind)
	}
	if err != nil {
		kinds = append(kinds, err.Error())
	}
	step(16, strings.Join(kinds, ", "))
	story.done()

	// The reader's comment, as the chapter shows it: the members the engine answers.
	var shown map[string]any
	if err := json.Unmarshal([]byte(fenced(t, page, "a comment")), &shown); err != nil {
		t.Fatal(err)
	}
	answered := map[string]any{}
	if b, err := json.Marshal(byReader); err != nil {
		t.Fatal(err)
	} else if err := json.Unmarshal(b, &answered); err != nil {
		t.Fatal(err)
	}
	keys := func(m map[string]any) []string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	if !reflect.DeepEqual(keys(shown), keys(answered)) || answered["actor_kind"] != "agent" || answered["actor_for"] != "ola" || answered["text"] != shown["text"] {
		t.Errorf("the chapter shows a comment with %v, and the engine answers %v", keys(shown), answered)
	}
	var members []string
	for _, row := range rows(marked(t, page, "the members")) {
		for _, m := range strings.Split(row[0], ",") {
			members = append(members, strings.TrimSpace(m))
		}
	}
	sort.Strings(members)
	if !reflect.DeepEqual(members, keys(answered)) {
		t.Errorf("the chapter lists the members %v, and the engine answers %v", members, keys(answered))
	}

	// What is refused: each row, as the engine refuses it.
	other, err := db.Create(ctx, "Trip", fado.Values{"what": "Hotel"}, ola)
	if err != nil {
		t.Fatal(err)
	}
	gone, err := db.Create(ctx, "Trip", fado.Values{"what": "Entered twice"}, ola)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(ctx, "Trip", gone.ID, ola); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Set(ctx, "Trip", other.ID, fado.Values{"cost": "300.00 PLN"}, ola, fado.Key("ola-set")); err != nil {
		t.Fatal(err)
	}
	refusal := func(err error) (string, string) {
		var e *fado.Error
		if !errors.As(err, &e) {
			return fmt.Sprint(err), ""
		}
		return e.Code, e.Path
	}
	tries := []func() error{
		func() error {
			_, e1 := db.Comment(ctx, "Trip", other.ID, "Seen.", piotr)
			_, e2 := db.Comment(ctx, "Trip", gone.ID, "Seen.", ola)
			if c1, _ := refusal(e1); c1 != "unknown_document" {
				return e1
			}
			return e2
		},
		func() error { _, err := db.Comment(ctx, "Trip", other.ID, " \n ", ola); return err },
		func() error { _, err := db.Comment(ctx, "Trip", other.ID, "a\x07b", ola); return err },
		func() error {
			_, err := db.Comment(ctx, "Trip", other.ID, strings.Repeat("x", 65537), ola)
			return err
		},
		func() error { _, err := db.Comment(ctx, "Trip", other.ID, "Read.", ola, fado.Saw(1)); return err },
		func() error {
			_, err := db.Comment(ctx, "Trip", other.ID, "Read.", ola, fado.Key("ola-set"))
			return err
		},
		func() error {
			_, err := db.Comment(ctx, "Trip", other.ID, "Then.", ola, fado.At(time.Now().Add(-time.Hour)))
			return err
		},
	}
	table := rows(marked(t, page, "what is refused"))
	if len(table) != len(tries) {
		t.Fatalf("the chapter refuses %d things, and the test tries %d", len(table), len(tries))
	}
	for i, row := range table {
		code, path := refusal(tries[i]())
		if code != row[1] || path != row[2] {
			t.Errorf("%s: the engine refuses with %q at %q, and the chapter says %q at %q", row[0], code, path, row[1], row[2])
		}
	}
}

// TestCommentsOnWordsChapter plays the chapter's part on words, threads
// and suggestions (ADR-0121), and holds its tables to the engine.
func TestCommentsOnWordsChapter(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "comments.md"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ola, anna := person("ola"), person("anna", "approvers")
	reader := fado.As(fado.Principal{ID: "reader", Kind: fado.ActorAgent, For: "ola"})
	db := notionDB(t, fado.Options{})
	if _, err := db.DefineClass(ctx, notionClass(t, page), setup); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Create(ctx, fado.SubstitutionClass, fado.Values{"by": "reader"}, ola); err != nil {
		t.Fatal(err)
	}
	said := func(c *fado.Comment, err error) string {
		switch {
		case err != nil:
			return told(err)
		case c.Kind == "":
			return fmt.Sprintf("allowed, on version %d", c.Version)
		}
		return "allowed, a " + c.Kind
	}
	text := func(s string) *string { return &s }
	story := &tale{t: t, rows: rows(marked(t, page, "on words"))}
	trip, err := db.Create(ctx, "Trip", fado.Values{"what": "Taxi to the airport", "cost": "120.00 PLN"}, ola)
	if err != nil {
		t.Fatal(err)
	}
	first, err := db.CommentWith(ctx, "Trip", trip.ID, "Which airport?", fado.CommentAsk{Variable: "what", Words: "the airport"}, anna)
	story.step(1, said(first, err))
	if err != nil {
		t.FailNow()
	}
	story.step(2, said(db.CommentWith(ctx, "Trip", trip.ID, "Chopin.", fado.CommentAsk{ReplyTo: first.ID}, ola)))
	story.step(3, said(db.Resolve(ctx, "Trip", trip.ID, first.ID, "", anna)))
	sug, err := db.CommentWith(ctx, "Trip", trip.ID, "", fado.CommentAsk{Variable: "what", Words: "the airport", ReplaceWith: text("Chopin airport")}, reader)
	story.step(4, said(sug, err))
	if err != nil {
		t.FailNow()
	}
	_, err = db.Accept(ctx, "Trip", trip.ID, sug.ID, "", anna)
	story.step(5, told(err))
	if d, err := db.Accept(ctx, "Trip", trip.ID, sug.ID, "", ola); err != nil {
		story.step(6, told(err))
	} else {
		story.step(6, fmt.Sprintf("allowed, version %d: %v", d.Version, d.Values["what"]))
	}
	train, err := db.CommentWith(ctx, "Trip", trip.ID, "", fado.CommentAsk{Variable: "what", Words: "Taxi", ReplaceWith: text("Train")}, anna)
	story.step(7, said(train, err))
	if err != nil {
		t.FailNow()
	}
	if d, err := db.Set(ctx, "Trip", trip.ID, fado.Values{"what": "Bus to Chopin airport"}, ola); err != nil {
		story.step(8, told(err))
	} else {
		story.step(8, fmt.Sprintf("allowed, version %d", d.Version))
	}
	_, err = db.Accept(ctx, "Trip", trip.ID, train.ID, "", ola)
	story.step(9, told(err))
	story.step(10, said(db.Reject(ctx, "Trip", trip.ID, train.ID, "", anna)))
	all, err := db.Comments(ctx, "Trip", trip.ID, ola)
	if err != nil {
		t.Fatal(err)
	}
	threads, open, found := 0, 0, 0
	for _, c := range all {
		if c.Open != nil {
			threads++
			if *c.Open {
				open++
			}
		}
		if c.WordsFound != nil && *c.WordsFound {
			found++
		}
	}
	none := func(n int) string {
		if n == 0 {
			return "none"
		}
		return strconv.Itoa(n)
	}
	story.step(11, fmt.Sprintf("%d comments, %d threads, %s open, the words of %s found", len(all), threads, none(open), none(found)))
	story.done()

	// The suggestion as the chapter shows it, and the members beyond a
	// comment's that any comment of the story answers.
	var shown, answered map[string]any
	if err := json.Unmarshal([]byte(fenced(t, page, "a suggestion")), &shown); err != nil {
		t.Fatal(err)
	}
	keys := func(m map[string]any) []string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	extra := map[string]bool{}
	for _, c := range all {
		var m map[string]any
		b, _ := json.Marshal(c)
		_ = json.Unmarshal(b, &m)
		if c.ID == sug.ID {
			answered = m
		}
		for k := range m {
			switch k {
			case "comment_id", "class", "doc_id", "text", "actor_id", "actor_kind", "actor_for", "version", "business_date", "ts":
			default:
				extra[k] = true
			}
		}
	}
	if !reflect.DeepEqual(keys(shown), keys(answered)) || answered["replace_with"] != shown["replace_with"] || answered["words_found"] != shown["words_found"] || answered["open"] != shown["open"] {
		t.Errorf("the chapter shows a suggestion with %v, and the engine answers %v", shown, answered)
	}
	var members, got []string
	for _, row := range rows(marked(t, page, "the members of a comment on words")) {
		for _, m := range strings.Split(row[0], ",") {
			members = append(members, strings.Trim(strings.TrimSpace(m), "`"))
		}
	}
	for k := range extra {
		got = append(got, k)
	}
	sort.Strings(members)
	sort.Strings(got)
	if !reflect.DeepEqual(members, got) {
		t.Errorf("the chapter lists the members %v, and the engine answers %v", members, got)
	}
	for _, row := range rows(marked(t, page, "the commands")) {
		cmd, ok := command.Lookup(strings.Trim(row[0], "`"))
		call, _, _ := strings.Cut(row[1], ";")
		if !ok || cmd.Call != strings.Trim(call, "`") {
			t.Errorf("the chapter names the command %s, call %s, and the engine has %v", row[0], row[1], cmd)
		}
	}

	// What is refused, row by row.
	other, err := db.Create(ctx, "Trip", fado.Values{"what": "Hotel by the sea, by the sea", "cost": "300.00 PLN"}, ola)
	if err != nil {
		t.Fatal(err)
	}
	note, err := db.CommentWith(ctx, "Trip", other.ID, "Which hotel?", fado.CommentAsk{Variable: "what", Words: "Hotel"}, anna)
	if err != nil {
		t.Fatal(err)
	}
	reply, err := db.CommentWith(ctx, "Trip", other.ID, "The one on the beach.", fado.CommentAsk{ReplyTo: note.ID}, ola)
	if err != nil {
		t.Fatal(err)
	}
	offer, err := db.CommentWith(ctx, "Trip", other.ID, "", fado.CommentAsk{Variable: "what", Words: "Hotel", ReplaceWith: text("Inn")}, anna)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := db.CommentWith(ctx, "Trip", trip.ID, "", fado.CommentAsk{Variable: "what", Words: "Bus", ReplaceWith: text("Coach")}, anna)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Set(ctx, "Trip", trip.ID, fado.Values{"what": "Tram to Chopin airport"}, ola); err != nil {
		t.Fatal(err)
	}
	refusal := func(err error) (string, string) {
		var e *fado.Error
		if !errors.As(err, &e) {
			return fmt.Sprint(err), ""
		}
		return e.Code, e.Path
	}
	on := func(ask fado.CommentAsk) error {
		_, err := db.CommentWith(ctx, "Trip", other.ID, "Here.", ask, anna)
		return err
	}
	tries := []func() error{
		func() error { return on(fado.CommentAsk{Words: "Hotel"}) },
		func() error { return on(fado.CommentAsk{Variable: "where", Words: "Hotel"}) },
		func() error { return on(fado.CommentAsk{Variable: "cost", Words: "300"}) },
		func() error { return on(fado.CommentAsk{Variable: "what", Words: "by the sea"}) },
		func() error {
			return on(fado.CommentAsk{Variable: "what", Words: "Hotel", ReplaceWith: text("Hotel")})
		},
		func() error { return on(fado.CommentAsk{ReplyTo: "01NOTACOMMENT"}) },
		func() error { return on(fado.CommentAsk{ReplyTo: reply.ID}) },
		func() error { _, err := db.Resolve(ctx, "Trip", other.ID, offer.ID, "", anna); return err },
		func() error { _, err := db.Accept(ctx, "Trip", other.ID, note.ID, "", ola); return err },
		func() error { _, err := db.Accept(ctx, "Trip", trip.ID, stale.ID, "", ola); return err },
		func() error { _, err := db.Accept(ctx, "Trip", trip.ID, train.ID, "", ola); return err },
	}
	table := rows(marked(t, page, "what is refused on words"))
	if len(table) != len(tries) {
		t.Fatalf("the chapter refuses %d things, and the test tries %d", len(table), len(tries))
	}
	for i, row := range table {
		code, path := refusal(tries[i]())
		if code != strings.Trim(row[1], "`") || path != strings.Trim(row[2], "`") {
			t.Errorf("%s: the engine refuses with %q at %q, and the chapter says %s at %s", row[0], code, path, row[1], row[2])
		}
	}

	// Sent again with its key, an accept writes nothing more.
	third, err := db.CommentWith(ctx, "Trip", other.ID, "", fado.CommentAsk{Variable: "what", Words: "Hotel", ReplaceWith: text("Guest house")}, anna, fado.Key("offer-3"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Reject(ctx, "Trip", other.ID, offer.ID, "", ola); err != nil {
		t.Fatal(err)
	}
	once, err := db.Accept(ctx, "Trip", other.ID, third.ID, "", ola, fado.Key("accept-3"))
	if err != nil {
		t.Fatal(err)
	}
	twice, err := db.Accept(ctx, "Trip", other.ID, third.ID, "", ola, fado.Key("accept-3"))
	if err != nil || twice.Version != once.Version || once.Values["what"] != "Guest house by the sea, by the sea" {
		t.Fatalf("the accept sent again: %v, %v (first %v)", twice, err, once)
	}
	evs, err := db.Events(ctx, "Trip", other.ID, ola)
	if err != nil {
		t.Fatal(err)
	}
	var cause string
	for _, e := range evs {
		if e.Kind == "set" {
			cause = e.CauseEventID
		}
	}
	if cause != third.ID {
		t.Errorf("the event of the accept names %q as its cause, want the suggestion %s", cause, third.ID)
	}
}
