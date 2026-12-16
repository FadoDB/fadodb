package formula

import (
	"strings"
	"testing"
)

// CONTAINS over a list of pointers of the documents a condition runs
// over (ADR-0116, item 17): inside a LOOKUP over a class, the rows carry
// their version, so the list is read in it; over the documents as they
// are now, a filter, the view of the list's present rows says it all.
// Either reads the rows of the list by their value first, which its
// index answers.
func TestHolds_SQL(t *testing.T) {
	remittance := &Source{Name: "Remittance", Class: true, Key: []string{"id"}, Indexed: []string{"id"},
		Columns: []Field{{Name: "id", Type: Scalar(KindText)}, {Name: "version", Type: Scalar(KindNumber)}, {Name: "state", Type: Scalar(KindText)}},
		Lists:   []Field{{Name: "pays", Type: ArrayOf(KindRef)}}}
	scope, err := NewScope(Variable{Name: "n", Type: Scalar(KindText)})
	if err != nil {
		t.Fatal(err)
	}
	prog, err := Bind(`LOOKUP(Remittance, COUNT(id), CONTAINS(pays, REF()) AND state = "sent")`, scope,
		BindOptions{Sources: NewSourceSet(remittance), Class: "Invoice"})
	if err != nil {
		t.Fatal(err)
	}
	cond := prog.Queries[0].Cond
	if len(cond.Holds) != 1 || cond.Holds[0] != (HoldSlot{Source: "Remittance", List: "pays"}) {
		t.Fatalf("the condition holds %+v", cond.Holds)
	}
	stmt, err := GenerateSQLBound(cond, NewSQLite(), SQLBinding{Column: func(s Slot) string { return `q."` + s.Name + `"` }})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`q."id" IN (SELECT "doc_id" FROM "Remittance_pays_history" WHERE "value" = `,
		`EXISTS (SELECT 1 FROM "Remittance_pays_history" h_ WHERE h_."doc_id" = q."id" AND h_."version" = q."version" AND h_."value" = `,
	} {
		if !strings.Contains(stmt.Value, want) {
			t.Errorf("the SQL of the condition:\n%s\nwants\n%s", stmt.Value, want)
		}
	}

	// A filter over the documents of the class.
	rows, err := NewScope(Variable{Name: "id", Type: Scalar(KindText)}, Variable{Name: "pays", Type: ArrayOf(KindRef)})
	if err != nil {
		t.Fatal(err)
	}
	filter, err := Bind(`CONTAINS(pays, REF("Invoice", "I-3"))`, rows, BindOptions{Class: "Remittance", Rows: remittance})
	if err != nil {
		t.Fatal(err)
	}
	stmt, err = GenerateSQLBound(filter, NewSQLite(), SQLBinding{Column: func(s Slot) string { return `"` + s.Name + `"` }, Row: func(name string) string { return `"` + name + `"` }})
	if err != nil {
		t.Fatal(err)
	}
	if want := `("id" IN (SELECT "doc_id" FROM "Remittance_pays" WHERE "value" = `; !strings.HasPrefix(stmt.Value, want) {
		t.Errorf("the SQL of the filter:\n%s\nwants to begin\n%s", stmt.Value, want)
	}

	// No VM asks it: the store does, inside its statement.
	if _, err := NewVM().Run(filter, make([]Value, len(filter.Slots)), nil); err == nil || !strings.Contains(err.Error(), "asked by the store") {
		t.Errorf("the VM over the filter: %v", err)
	}

	// The value is one for every document, and a pointer.
	for src, words := range map[string]string{
		`LOOKUP(Remittance, COUNT(id), CONTAINS(pays, state))`:  "reads none of their variables",
		`LOOKUP(Remittance, COUNT(id), CONTAINS(pays, THIS.n))`: "holds pointers, and the value is text",
	} {
		if _, err := Bind(src, scope, BindOptions{Sources: NewSourceSet(remittance), Class: "Invoice"}); err == nil || !strings.Contains(err.Error(), words) {
			t.Errorf("%s: %v, want ...%s...", src, err, words)
		}
	}
}
