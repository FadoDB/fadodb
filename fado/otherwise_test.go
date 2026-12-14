package fado_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/FadoDB/fadodb/fado"
)

// The chapter on the class plays its refund (ADR-0125): a rule with an
// otherwise runs one of its two lists. Jan files a chair and a server,
// and the chair again until it is stopped, as the chapter tells it.
func TestOtherwise_TheManualsRefund(t *testing.T) {
	db, err := fado.Open(filepath.Join(t.TempDir(), "otherwise.fado"), fado.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.DefineClass(ctx, classIn(t, "class.md", "Refund"), setup); err != nil {
		t.Fatal(err)
	}
	jan, ewa := person("jan"), person("ewa", "approvers")
	file := func(what string, amount int) *fado.Document {
		t.Helper()
		doc, err := db.Create(ctx, "Refund", fado.Values{"what": what, "amount": amount}, jan)
		if err != nil {
			t.Fatal(err)
		}
		if doc, err = db.Transition(ctx, "Refund", doc.ID, "file", nil, jan); err != nil {
			t.Fatal(err)
		}
		return doc
	}
	custom := func(doc *fado.Document) (names []string) {
		t.Helper()
		events, err := db.Events(ctx, "Refund", doc.ID, jan)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			if e.Kind == "custom" {
				names = append(names, e.Name)
			}
		}
		return names
	}

	// A chair for 300: the condition is FALSE, otherwise runs.
	chair := file("A chair", 300)
	if chair.Values["approver"] != "manager" || len(custom(chair)) != 0 {
		t.Errorf("a chair for 300: approver %v, events %v", chair.Values["approver"], custom(chair))
	}
	// A server for 7 200: it is TRUE, do runs, with its event.
	server := file("A server", 7200)
	if names := custom(server); server.Values["approver"] != "board" || len(names) != 1 || names[0] != "over_the_limit" {
		t.Errorf("a server for 7 200: approver %v, events %v", server.Values["approver"], names)
	}
	// Ewa sends the chair back and Jan files it again: the third filing
	// counts and does not stop it, the fourth stops it and does not count.
	for filing := 2; filing <= 4; filing++ {
		if _, err := db.Transition(ctx, "Refund", chair.ID, "back", nil, ewa); err != nil {
			t.Fatal(err)
		}
		// What the move would do, asked first: which list of the second rule.
		pv, err := db.Preview(ctx, "Refund", chair.ID, nil, "file", jan)
		if err != nil {
			t.Fatal(err)
		}
		if len(pv.Rules) != 2 || pv.Rules[1].Path != "/rules/1" || pv.Rules[1].Ran != (filing < 4) || pv.Rules[1].Otherwise != (filing == 4) {
			t.Errorf("filing %d, the preview of the count: %+v", filing, pv.Rules)
		}
		if chair, err = db.Transition(ctx, "Refund", chair.ID, "file", nil, jan); err != nil {
			t.Fatal(err)
		}
		wantFiled, wantStopped := []string{"", "", "2", "3", "3"}[filing], filing == 4
		if chair.Values["filed"] != wantFiled || chair.Values["stopped"] != wantStopped {
			t.Errorf("filing %d: filed %v, stopped %v; want %s, %v", filing, chair.Values["filed"], chair.Values["stopped"], wantFiled, wantStopped)
		}
	}
}
