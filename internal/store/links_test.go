package store

import (
	"context"
	"path/filepath"
	"testing"
)

// Where a document opens (ADR-0111): the forms a program gives are read
// when the database is opened, and refused when they are no absolute
// address naming the document; a document's link has its app, its class
// and its id filled in, each escaped as a part of a path; a class of no
// app takes the address of such a class, or the address of a document
// when that names no app, and has no link otherwise.
func TestADocumentsLink(t *testing.T) {
	for _, bad := range []DocumentLinks{
		{Document: "people.html#/{app}/{class}/{id}"},
		{Document: "https://acme.fadodb.app/people.html#/{app}/{class}"},
		{Document: "https://acme.fadodb.app/people.html#/{app}/{kind}/{id}"},
		{Document: "https://acme.fadodb.app/people.html#/{app/{class}/{id}"},
		{Document: "ftp://acme.fadodb.app/{id}"},
		{NoApp: "https://acme.fadodb.app/people.html#/{class}/{id}"},
		{Document: "https://acme.fadodb.app/people.html#/{app}/{class}/{id}", NoApp: "https://acme.fadodb.app/people.html#/{app}/{class}/{id}"},
	} {
		if err := CheckLinks(bad); codeOf(err) != CodeBadValue {
			t.Errorf("%+v: %v", bad, err)
		}
		if _, err := Open(filepath.Join(t.TempDir(), "bad.fado"), Options{Links: bad}); codeOf(err) != CodeBadValue {
			t.Errorf("opened with %+v: %v", bad, err)
		}
	}
	ctx := context.Background()
	define := func(s *Store) {
		t.Helper()
		if _, err := s.DefineApp(ctx, []byte(`{"name": "Sales"}`), asSetup); err != nil {
			t.Fatal(err)
		}
		for _, def := range []string{
			`{"name": "Order", "app": "Sales", "variables": {"what": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]}}`,
			`{"name": "Note", "variables": {"what": {"type": "text"}}, "states": {"initial": "kept", "list": ["kept"]}}`,
		} {
			if _, err := s.DefineClass(ctx, []byte(def), asSetup); err != nil {
				t.Fatal(err)
			}
		}
	}
	both, _ := openStore(t, Options{Links: DocumentLinks{Document: "https://amber-ballad-27.fadodb.app/people.html#/{app}/{class}/{id}",
		NoApp: "https://amber-ballad-27.fadodb.app/people.html#/{class}/{id}"}})
	define(both)
	for _, c := range []struct{ class, id, link string }{
		{"Order", "ORD-24001", "https://amber-ballad-27.fadodb.app/people.html#/Sales/Order/ORD-24001"},
		{"order", "FV/2026/11 0043#2?x", "https://amber-ballad-27.fadodb.app/people.html#/Sales/Order/FV%2F2026%2F11%200043%232%3Fx"},
		{"Note", "N-1", "https://amber-ballad-27.fadodb.app/people.html#/Note/N-1"},
	} {
		link := both.DocumentLink(c.class)
		if link == nil {
			t.Errorf("%s has no link", c.class)
		} else if got := link(c.id); got != c.link {
			t.Errorf("the link of %s %s: %s", c.class, c.id, got)
		}
	}
	if both.DocumentLink("Nothing") != nil {
		t.Error("a class that is not there has a link")
	}
	// Without an address for a class of no app, its documents have none
	// when the address names the app, and take it when it does not.
	appOnly, _ := openStore(t, Options{Links: DocumentLinks{Document: "https://amber-ballad-27.fadodb.app/people.html#/{app}/{class}/{id}"}})
	define(appOnly)
	if appOnly.DocumentLink("Note") != nil || appOnly.DocumentLink("Order") == nil {
		t.Error("an address that names the app gave a class of no app a link, or a class of an app none")
	}
	plain, _ := openStore(t, Options{Links: DocumentLinks{Document: "https://acme.fadodb.app/open?class={class}&id={id}"}})
	define(plain)
	if link := plain.DocumentLink("Note"); link == nil || link("N 1") != "https://acme.fadodb.app/open?class=Note&id=N%201" {
		t.Error("a class of no app under an address that names no app has no such link")
	}
	none, _ := openStore(t, Options{})
	define(none)
	if none.DocumentLink("Order") != nil {
		t.Error("a database opened with no links gave one")
	}
}
