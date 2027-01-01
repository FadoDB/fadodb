package fado_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/fado"
)

// TestExampleClasses keeps examples/classes honest: every sample class
// the skills draw on validates and defines against the engine as it is,
// so a change that breaks a sample fails here before a reader meets it.
// A sample may name another, as the Invoice's rule names the Receipt it
// creates: the test defines what it can and comes back to the rest, so
// the order of the files does not matter.
func TestExampleClasses(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "examples", "classes", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no sample classes under examples/classes")
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "examples.fado"), fado.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	for len(files) > 0 {
		var later []string
		for _, f := range files {
			def, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if diags := db.ValidateClass(def); len(diags) != 0 {
				later = append(later, f)
				continue
			}
			if _, err := db.DefineClass(ctx, def, setup); err != nil {
				t.Errorf("%s does not define: %v", filepath.Base(f), err)
			}
		}
		if len(later) == len(files) {
			// Nothing more defines alone. Samples that name each other, as
			// the Purchase and the Approval do, are defined together; what
			// does not hold even so are the samples that are wrong.
			var set [][]byte
			for _, f := range later {
				def, _ := os.ReadFile(f)
				set = append(set, def)
			}
			if diags := db.ValidateClasses(set); len(diags) != 0 {
				for i, f := range later {
					t.Errorf("%s does not validate, alone or with the others (definition %d of the set):\n%v", filepath.Base(f), i, diags)
				}
				return
			}
			if _, err := db.DefineClasses(ctx, set, setup); err != nil {
				t.Errorf("the samples that name each other do not define together: %v", err)
			}
			return
		}
		files = later
	}
}

// TestExampleApps keeps examples/apps honest: every folder there is one
// app, its definition in app.json and each of its classes in a file of
// its own, and the engine takes the app and then the classes together,
// leaving no rule out. Each class says it belongs to the app of its
// folder, and each folder has a README and a row in the list of the
// samples.
func TestExampleApps(t *testing.T) {
	root := filepath.Join("..", "examples", "apps")
	folders, err := filepath.Glob(filepath.Join(root, "*", "app.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(folders) == 0 {
		t.Fatal("no sample apps under examples/apps")
	}
	list, err := os.ReadFile(filepath.Join(root, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, appFile := range folders {
		folder := filepath.Dir(appFile)
		name := filepath.Base(folder)
		if _, err := os.Stat(filepath.Join(folder, "README.md")); err != nil {
			t.Errorf("%s has no README.md", name)
		}
		if !strings.Contains(string(list), "("+name+"/)") {
			t.Errorf("examples/apps/README.md does not list %s", name)
		}
		db, err := fado.Open(filepath.Join(t.TempDir(), name+".fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
		if err != nil {
			t.Fatal(err)
		}
		def, err := os.ReadFile(appFile)
		if err != nil {
			t.Fatal(err)
		}
		app, err := db.DefineApp(ctx, def, setup)
		if err != nil {
			t.Errorf("%s: the app does not define: %v", name, err)
			db.Close()
			continue
		}
		files, err := filepath.Glob(filepath.Join(folder, "*.json"))
		if err != nil {
			t.Fatal(err)
		}
		var set [][]byte
		for _, f := range files {
			if filepath.Base(f) == "app.json" {
				continue
			}
			def, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var of struct {
				App string `json:"app"`
			}
			if err := json.Unmarshal(def, &of); err != nil || of.App != app.Name {
				t.Errorf("%s/%s says it belongs to the app %q, and its folder is the app %s", name, filepath.Base(f), of.App, app.Name)
			}
			set = append(set, def)
		}
		if len(set) == 0 {
			t.Errorf("%s has no class", name)
		}
		classes, err := db.DefineClasses(ctx, set, setup)
		if err != nil {
			t.Errorf("%s: its classes do not define together: %v", name, err)
		}
		for _, cls := range classes {
			if len(cls.Notes) != 0 {
				t.Errorf("%s: the class %s is defined with notes: %v", name, cls.Name, cls.Notes)
			}
		}
		db.Close()
	}
}

// TestExampleApprovals walks the Purchase and Approval samples through
// what their descriptions promise: submitting a purchase asks every
// approver, each answers their own, and the purchase moves when all have
// granted, or at the first refusal.
func TestExampleApprovals(t *testing.T) {
	var set [][]byte
	for _, name := range []string{"purchase.json", "approval.json"} {
		def, err := os.ReadFile(filepath.Join("..", "examples", "classes", name))
		if err != nil {
			t.Fatal(err)
		}
		set = append(set, def)
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "approvals.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	// The purchase does not validate alone: its rule and its guards name
	// the Approval class. The approval does, since its role may name a
	// class that is defined next (ADR-0116). The two go in together.
	if diags := db.ValidateClass(set[0]); len(diags) == 0 {
		t.Error("the purchase validates alone; the README says it names the Approval class")
	}
	if diags := db.ValidateClass(set[1]); len(diags) != 0 {
		t.Errorf("the approval alone: %v", diags)
	}
	if _, err := db.DefineClasses(ctx, set, setup); err != nil {
		t.Fatal(err)
	}
	ann, bob := fado.As(fado.Principal{ID: "ann"}), fado.As(fado.Principal{ID: "bob"})
	state := func(id string) string {
		t.Helper()
		doc, err := db.Get(ctx, "Purchase", id, ann)
		if err != nil {
			t.Fatal(err)
		}
		return doc.State
	}
	answer := func(id, transition string, as fado.Option) {
		t.Helper()
		if _, err := db.Transition(ctx, "Approval", id, transition, nil, as); err != nil {
			t.Fatalf("%s %s: %v", transition, id, err)
		}
		if _, err := db.Drain(ctx, setup); err != nil {
			t.Fatal(err)
		}
	}
	// A purchase that names fewer approvers than it needs is not sent:
	// two must grant it, and one alone could never do so.
	if _, err := db.Create(ctx, "Purchase", fado.Values{"number": "P-0", "approvers": []any{"ann"}}, fado.WithID("P-0"), ann); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Transition(ctx, "Purchase", "P-0", "submit", nil, ann); err == nil {
		t.Error("a purchase with one approver of the two it needs was submitted")
	}
	for _, id := range []string{"P-1", "P-2"} {
		if _, err := db.Create(ctx, "Purchase", fado.Values{"number": id, "approvers": []any{"ann", "bob"}}, fado.WithID(id), ann); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Transition(ctx, "Purchase", id, "submit", nil, ann); err != nil {
			t.Fatal(err)
		}
	}
	// Each submit asks two approvers, and each approval made checks the
	// purchase it names: four documents and four checks.
	if n, err := db.Drain(ctx, setup); err != nil || n != 8 {
		t.Fatalf("submitting two purchases ran %d actions: %v", n, err)
	}
	for _, id := range []string{"P-1-ann", "P-1-bob", "P-2-ann", "P-2-bob"} {
		doc, err := db.Get(ctx, "Approval", id, ann)
		if err != nil {
			t.Fatal(err)
		}
		if want := "Purchase:" + id[:3]; doc.Values["purchase"] != want {
			t.Errorf("%s names %v, not %s", id, doc.Values["purchase"], want)
		}
	}
	// Only the approver answers their own approval.
	if _, err := db.Transition(ctx, "Approval", "P-1-ann", "grant", nil, bob); err == nil {
		t.Error("bob granted ann's approval")
	}
	answer("P-1-ann", "grant", ann)
	if got := state("P-1"); got != "waiting" {
		t.Errorf("after one of two approvals the purchase is %s", got)
	}
	answer("P-1-bob", "grant", bob)
	if got := state("P-1"); got != "approved" {
		t.Errorf("after both approvals the purchase is %s", got)
	}
	// One refusal rejects the other purchase, whatever the rest say.
	answer("P-2-bob", "refuse", bob)
	if got := state("P-2"); got != "rejected" {
		t.Errorf("after a refusal the purchase is %s", got)
	}
	// Whoever acts for an approver answers for them, once the approver
	// said so with a substitution, and not before (ADR-0053).
	carolForAnn := fado.As(fado.Principal{ID: "carol", For: "ann"})
	if _, err := db.Transition(ctx, "Approval", "P-2-ann", "grant", nil, carolForAnn); err == nil || !strings.Contains(err.Error(), "no substitution lets carol act for ann") {
		t.Errorf("carol answered for ann with no substitution: %v", err)
	}
	if _, err := db.Create(ctx, fado.SubstitutionClass, fado.Values{"by": "carol"}, ann); err != nil {
		t.Fatal(err)
	}
	answer("P-2-ann", "grant", carolForAnn)
	events, err := db.Events(ctx, "Approval", "P-2-ann", ann)
	if err != nil || len(events) == 0 {
		t.Fatal(err)
	}
	if last := events[len(events)-1]; last.ActorID != "carol" || last.ActorFor != "ann" {
		t.Errorf("the approval carol gave for ann is recorded as %s for %s", last.ActorID, last.ActorFor)
	}
}
