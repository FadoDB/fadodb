package store

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/internal/model"
)

// A database made before ADR-0121: no table of marks, and the class of
// design records whose update and revise any designer took. Opened by
// this engine, it gets the table and the next version of the class; the
// records it held are worked with under it, and a comment on words, a
// suggestion and its accept stand across a reopening.
func TestCommentsOnWordsAcrossAReopening(t *testing.T) {
	ctx := context.Background()
	now := &clock{now: start}
	s, path := openStore(t, Options{Now: now.Now})
	if _, err := s.DefineApp(ctx, []byte(desApp), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.defineOpen(ctx, []byte(remarkClass), asSetup); err != nil {
		t.Fatal(err)
	}
	// The class as the engine before brought it.
	before := strings.NewReplacer(` AND STATE() = \"proposed\" AND (USERKIND() = \"person\" OR (CREATEDBY() = USER() AND ISBLANK(confirmed_by)))`, ` AND STATE() = \"proposed\"`,
		`"revise":   "INGROUP(\"designers\") AND USERKIND() = \"person\""`, `"revise":   "INGROUP(\"designers\")"`).Replace(string(model.DesignRecordDefinition()))
	if before == string(model.DesignRecordDefinition()) {
		t.Fatal("the test no longer finds the lines it takes back")
	}
	s.bringing = true
	_, err := s.defineClasses(ctx, [][]byte{[]byte(before)}, false, engineActor)
	s.bringing = false
	if err != nil {
		t.Fatal(err)
	}
	record := desRecord(t, s, desDan, Values{"app": "Purchases", "kind": "note", "heading": "Away", "text": "Bob is away in August."})
	if _, err := s.Set(ctx, model.DesignRecordClass, record.ID, Values{"text": "Bob is away in August; Olga approves then."}, As(desClaude)); err != nil {
		t.Fatalf("the class before let an agent change the words: %v", err)
	}
	memo, err := s.Create(ctx, "Remark", Values{"what": "Two nights in Gdańsk"}, As(memoAnn))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, model.SubstitutionClass, Values{"by": memoAgent.ID}, As(memoAnn)); err != nil {
		t.Fatal(err)
	}
	on, err := s.CommentWith(ctx, "Remark", memo.ID, "Why two?", CommentAsk{Variable: "what", Words: "Two nights"}, As(memoAuditor))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// On SQLite the file loses the table, as an engine before left it; a
	// store on Postgres is opened again as it is.
	older := testPath == nil
	if older {
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := raw.Exec("DROP TABLE fado_comment_marks"); err != nil {
			t.Fatal(err)
		}
		raw.Close()
	}

	s, err = Open(path, Options{Now: now.Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	// The comment of the engine before is a comment on the whole memo; on
	// a store that kept the table it is still on its words.
	list, err := s.Comments(ctx, "Remark", memo.ID, As(memoAnn))
	if err != nil || len(list) != 1 || list[0].ID != on.ID || older != (list[0].Words == "") || list[0].Open == nil || !*list[0].Open {
		t.Fatalf("the comments after the reopening: %v %s", err, dump(list))
	}
	with := "One night"
	sug, err := s.CommentWith(ctx, "Remark", memo.ID, "", CommentAsk{Variable: "what", Words: "Two nights", ReplaceWith: &with}, As(memoAgent))
	if err != nil {
		t.Fatal(err)
	}
	// Dan's record of the class before: the agent no longer changes its
	// words, and suggests; Dan accepts.
	if _, err := s.Set(ctx, model.DesignRecordClass, record.ID, Values{"text": "Olga approves in August."}, As(desClaude)); codeOf(err) != CodeForbidden {
		t.Fatalf("the agent changed the words under the new version: %v", err)
	}
	put := "Olga approves then, and Ann files as before."
	change, err := s.CommentWith(ctx, model.DesignRecordClass, record.ID, "", CommentAsk{Variable: "text", Words: "Olga approves then.", ReplaceWith: &put}, As(desClaude))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, Options{Now: now.Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	d, err := s.Accept(ctx, "Remark", memo.ID, sug.ID, "", As(memoAnn))
	if err != nil || d.Values["what"] != "One night in Gdańsk" {
		t.Fatalf("the accept after a reopening: %v %s", err, dump(d))
	}
	r, err := s.Accept(ctx, model.DesignRecordClass, record.ID, change.ID, "", As(desDan))
	if err != nil || r.Values["text"] != "Bob is away in August; Olga approves then, and Ann files as before." {
		t.Fatalf("Dan's accept: %v %s", err, dump(r))
	}
	list, err = s.Comments(ctx, "Remark", memo.ID, As(memoAnn))
	if err != nil || len(list) != 3 || list[2].Kind != CommentAccepted || list[2].MadeVersion != 2 || *list[1].Open || *list[1].WordsFound {
		t.Fatalf("the thread after the accept: %v %s", err, dump(list))
	}
}

// An accept and a reject of one suggestion, one after the other: the
// second is refused, and the document changes once.
func TestASuggestionIsDecidedOnce(t *testing.T) {
	ctx := context.Background()
	s, _ := openStore(t, Options{})
	if _, err := s.defineOpen(ctx, []byte(remarkClass), asSetup); err != nil {
		t.Fatal(err)
	}
	memo, err := s.Create(ctx, "Remark", Values{"what": "Taxi"}, As(memoAnn))
	if err != nil {
		t.Fatal(err)
	}
	empty := ""
	sug, err := s.CommentWith(ctx, "Remark", memo.ID, "Take it out.", CommentAsk{Variable: "what", Words: "Taxi", ReplaceWith: &empty}, As(memoAuditor))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(ctx, "Remark", memo.ID, sug.ID, "", As(memoAuditor)); codeOf(err) != CodeForbidden {
		t.Fatalf("the auditor may not change the memo: %v", err)
	}
	d, err := s.Accept(ctx, "Remark", memo.ID, sug.ID, "", As(memoAnn))
	if err != nil || d.Values["what"] != nil && d.Values["what"] != "" || d.Version != 2 {
		t.Fatalf("taking the words out: %v %s", err, dump(d))
	}
	if _, err := s.Reject(ctx, "Remark", memo.ID, sug.ID, "", As(memoAnn)); codeOf(err) != CodeNotAllowed {
		t.Fatalf("rejecting an accepted suggestion: %v", err)
	}
	if _, err := s.Accept(ctx, "Remark", memo.ID, sug.ID, "", As(memoAnn)); codeOf(err) != CodeNotAllowed {
		t.Fatalf("accepting it twice: %v", err)
	}
	if _, err := s.Accept(ctx, "Remark", memo.ID, sug.ID, "", As(memoBob)); codeOf(err) != CodeUnknownDocument {
		t.Fatalf("Bob, who may not see the memo: %v", err)
	}
	if got, err := s.Get(ctx, "Remark", memo.ID, As(memoAnn)); err != nil || got.Version != 2 {
		t.Fatalf("the memo: %v %s", err, dump(got))
	}
}
