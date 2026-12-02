package command

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MojoHand70/fadodb/internal/store"
)

// Every answer that holds a document gives its link when the program
// said where documents open (ADR-0111): a create, a get, a set, a
// transition, a batch of them, a query, the history and one version, and
// the documents behind a number of the flow; and none when it said
// nothing.
func TestEveryAnswerWithADocumentGivesItsLink(t *testing.T) {
	ann := store.Principal{ID: "ann", Kind: store.ActorPerson, System: []string{store.GroupDesigners}}
	open := func(links store.DocumentLinks) *store.Store {
		t.Helper()
		s, err := store.Open(filepath.Join(t.TempDir(), "amber.fado"), store.Options{Now: func() time.Time { return clock }, Links: links})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		run(t, s, ann, "define_app", `{"definition": {"name": "Sales"}}`)
		run(t, s, ann, "define_class", `{"definition": {"name": "Order", "app": "Sales", "variables": {"what": {"type": "text"}},
 "states": {"initial": "open", "list": ["open", "shipped"]}, "transitions": [{"name": "ship", "from": "open", "to": "shipped"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}`)
		return s
	}
	const at = "https://amber-ballad-27.fadodb.app/people.html#/Sales/Order/"
	s := open(store.DocumentLinks{Document: "https://amber-ballad-27.fadodb.app/people.html#/{app}/{class}/{id}"})
	// The id is escaped as a part of a path: ORD/24003 is ORD%2F24003.
	linkOf := func(how string, doc any, _ string) {
		t.Helper()
		d, ok := doc.(map[string]any)
		if !ok {
			t.Fatalf("%s: no document: %v", how, doc)
		}
		if id, _ := d["id"].(string); d["link"] != at+url.PathEscape(id) {
			t.Errorf("%s: the document %v has the link %v", how, id, d["link"])
		}
	}
	linkOf("create", run(t, s, ann, "create", `{"class": "Order", "id": "ORD-24001", "values": {"what": "a sofa"}}`)["document"], "ORD-24001")
	linkOf("get", run(t, s, ann, "get", `{"class": "Order", "id": "ORD-24001"}`)["document"], "ORD-24001")
	linkOf("set", run(t, s, ann, "set", `{"class": "Order", "id": "ORD-24001", "values": {"what": "a grey sofa"}}`)["document"], "ORD-24001")
	linkOf("create", run(t, s, ann, "create", `{"class": "Order", "id": "ORD-24002", "values": {}}`)["document"], "")
	if got := run(t, s, ann, "create", `{"class": "Order", "id": "ORD/24003", "values": {}}`)["document"].(map[string]any)["link"]; got != at+"ORD%2F24003" {
		t.Errorf("an id with a slash: %v", got)
	}
	for _, d := range run(t, s, ann, "create_many", `{"class": "Order", "documents": [{"values": {}}, {"values": {}}]}`)["documents"].([]any) {
		linkOf("create_many", d, "")
	}
	linkOf("transition", run(t, s, ann, "transition", `{"class": "Order", "id": "ORD-24001", "transition": "ship"}`)["document"], "ORD-24001")
	for _, o := range run(t, s, ann, "transition_many", `{"class": "Order", "transition": "ship", "ids": ["ORD-24002"]}`)["outcomes"].([]any) {
		linkOf("transition_many", o.(map[string]any)["document"], "ORD-24002")
	}
	queried := run(t, s, ann, "query", `{"class": "Order"}`)["documents"].([]any)
	if len(queried) != 5 {
		t.Fatalf("query answers %v", queried)
	}
	for _, d := range queried {
		linkOf("query", d, map[string]string{"ORD-24001": "ORD-24001", "ORD-24002": "ORD-24002", "ORD/24003": "ORD%2F24003"}[d.(map[string]any)["id"].(string)])
	}
	for _, v := range run(t, s, ann, "history", `{"class": "Order", "id": "ORD-24001"}`)["versions"].([]any) {
		linkOf("history", v, "ORD-24001")
	}
	linkOf("version", run(t, s, ann, "version", `{"class": "Order", "id": "ORD-24001", "version": 1}`)["version"], "ORD-24001")
	rows := run(t, s, ann, "flow", `{"class": "Order", "documents": {"created": true}}`)["documents"].(map[string]any)["rows"].([]any)
	if len(rows) != 5 {
		t.Fatalf("the documents created: %v", rows)
	}
	for _, r := range rows {
		id := r.(map[string]any)["id"].(string)
		linkOf("flow", r, map[string]string{"ORD-24001": "ORD-24001", "ORD-24002": "ORD-24002", "ORD/24003": "ORD%2F24003"}[id])
	}

	// Told nothing, nothing changes.
	bare := open(store.DocumentLinks{})
	if d := run(t, bare, ann, "create", `{"class": "Order", "id": "ORD-24001", "values": {}}`)["document"].(map[string]any); d["link"] != nil {
		t.Errorf("a database told nothing gave the link %v", d["link"])
	}
}

// What the links cost a query that answers 1,000 documents (ADR-0111,
// item 7): the same query, answered without links and with them.
func BenchmarkAQueryOf1000Documents(b *testing.B) {
	for _, c := range []struct {
		name  string
		links store.DocumentLinks
	}{
		{"without links", store.DocumentLinks{}},
		{"with links", store.DocumentLinks{Document: "https://amber-ballad-27.fadodb.app/people.html#/{app}/{class}/{id}"}},
	} {
		b.Run(c.name, func(b *testing.B) {
			ann := store.Principal{ID: "ann", Kind: store.ActorPerson, System: []string{store.GroupDesigners}}
			s, err := store.Open(filepath.Join(b.TempDir(), "amber.fado"), store.Options{Links: c.links})
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			run(b, s, ann, "define_app", `{"definition": {"name": "Sales"}}`)
			run(b, s, ann, "define_class", `{"definition": {"name": "Order", "app": "Sales", "variables": {"what": {"type": "text"}},
 "states": {"initial": "open", "list": ["open"]}, "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}`)
			docs := strings.Repeat(`{"values": {"what": "a sofa"}},`, 999) + `{"values": {"what": "a sofa"}}`
			run(b, s, ann, "create_many", `{"class": "Order", "documents": [`+docs+`]}`)
			ctx := context.Background()
			ask := []byte(`{"class": "Order", "limit": 1000}`)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := Exec(ctx, s, ann, "query", ask); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
