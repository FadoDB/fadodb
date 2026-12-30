package command

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/store"
)

// A free class through the commands (ADR-0142): Finance lets the group
// controlling make free classes. Ann is in it, Bob is not, and Dan is a
// designer.
func TestTheCommandsOfAFreeClass(t *testing.T) {
	ctx := context.Background()
	open := func(name string) *store.Store {
		s, err := store.Open(filepath.Join(t.TempDir(), name+".fado"), store.Options{Now: func() time.Time { return clock }})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	dan := store.Principal{ID: "dan", Kind: store.ActorPerson, System: []string{store.GroupDesigners}}
	ann := store.Principal{ID: "ann", Kind: store.ActorPerson, Groups: []string{"controlling"}}
	bob := store.Principal{ID: "bob", Kind: store.ActorPerson, Groups: []string{"purchasing"}}
	acme := open("acme")
	run(t, acme, dan, "define_app", `{"definition": {"name": "Finance", "classes": {"define": ["controlling"]}}}`)
	run(t, acme, dan, "define_class", `{"definition": {"name": "Posting", "app": "Finance", "variables": {"account": {"type": "text"}, "amount": {"type": "number"}},
 "states": {"initial": "posted", "list": ["posted"]},
 "access": {"read": "INGROUP(\"controlling\")", "create": "INGROUP(\"controlling\")", "update": "FALSE", "delete": "FALSE"}}}`)
	const page = `{"definition": {"name": "CostOfServices", "app": "Finance", "free": true,
 "variables": {
   "owner": {"type": "text", "default": "IF(ACTINGFOR() <> \"\", ACTINGFOR(), USER())"},
   "total": {"mode": "live", "formula": "LOOKUP(Posting, SUM(amount), account = \"403\")"}
 },
 "states": {"initial": "kept", "list": ["kept"]},
 "access": {"read": "owner = USER() OR owner = ACTINGFOR()", "create": "INGROUP(\"controlling\")", "update": "owner = USER()", "delete": "owner = USER()"}}}`

	// Bob is refused, and told which line refuses him. Ann defines it.
	if e := refused(t, acme, bob, "define_class", page); e.Code != store.CodeForbidden || e.Path != "/classes/define" {
		t.Errorf("Bob defines a free class: %+v", e)
	}
	made := run(t, acme, ann, "define_class", page)["class"].(map[string]any)
	if made["name"] != "CostOfServices" || made["version"] != 1.0 {
		t.Errorf("define_class answers %v", made)
	}
	// get_class says that it is free, and who made it.
	got := run(t, acme, bob, "get_class", `{"name": "CostOfServices"}`)["class"].(map[string]any)
	if got["maker"] != "ann" || got["definition"].(map[string]any)["free"] != true {
		t.Errorf("get_class answers %v", got)
	}
	if plain := run(t, acme, bob, "get_class", `{"name": "Posting"}`)["class"].(map[string]any); plain["maker"] != nil {
		t.Errorf("get_class of a designer's class answers a maker: %v", plain)
	}
	// list_classes tells the free classes from the designers', among
	// which are the two the engine brings to every database.
	for ask, want := range map[string]string{
		`{}`:                               "Substitution DesignRecord Posting CostOfServices",
		`{"free": true}`:                   "CostOfServices",
		`{"free": false}`:                  "Substitution DesignRecord Posting",
		`{"app": "Finance", "free": true}`: "CostOfServices",
		`{"app": "Finance"}`:               "Posting CostOfServices",
	} {
		names := ""
		for i, n := range run(t, acme, bob, "list_classes", ask)["classes"].([]any) {
			if i > 0 {
				names += " "
			}
			names += n.(string)
		}
		if names != want {
			t.Errorf("list_classes %s answers %q; want %q", ask, names, want)
		}
	}
	if e := refused(t, acme, bob, "list_classes", `{"app": "Nothing", "free": true}`); e.Code != store.CodeUnknownApp {
		t.Errorf("the free classes of no app: %+v", e)
	}

	// The app and its free class go into a package, and into another
	// database (ADR-0108): there the maker is whoever imported it.
	olga := store.Principal{ID: "olga", Kind: store.ActorPerson, System: []string{store.GroupAdministrators, store.GroupDesigners}}
	var pkg bytes.Buffer
	if err := acme.ExportApp(ctx, &pkg, "Finance", store.As(dan)); err != nil {
		t.Fatal(err)
	}
	globex := open("globex")
	facts, err := globex.PutBlob(ctx, "finance.fadoapp", "application/zip", bytes.NewReader(pkg.Bytes()), store.As(olga))
	if err != nil {
		t.Fatal(err)
	}
	named, _ := json.Marshal(map[string]any{"package": facts})
	// The package names the group the app lets make free classes, among
	// the groups the other database is to have.
	groups := ""
	for _, g := range run(t, globex, olga, "preview_import", string(named))["import"].(map[string]any)["groups"].([]any) {
		groups += g.(map[string]any)["name"].(string) + " "
	}
	if groups != "controlling " {
		t.Errorf("the groups the package names: %q; want controlling", groups)
	}
	if done := run(t, globex, olga, "import_app", string(named))["import"].(map[string]any); done["refused"] != false {
		t.Fatalf("import_app answers %v", done)
	}
	there := run(t, globex, olga, "get_class", `{"name": "CostOfServices"}`)["class"].(map[string]any)
	if there["maker"] != "olga" || there["definition"].(map[string]any)["free"] != true {
		t.Errorf("the free class on the other database: %v", there)
	}
	app := run(t, globex, olga, "get_app", `{"name": "Finance"}`)["app"].(map[string]any)["definition"].(map[string]any)
	if app["classes"] == nil {
		t.Errorf("the app on the other database lost who may make a free class: %v", app)
	}
	// There Ann, in controlling, makes a free class of her own, and may
	// not change the one that came with the package.
	if e := refused(t, globex, ann, "define_class", page); e.Code != store.CodeForbidden || e.Path != "/system/designers" {
		t.Errorf("Ann changes a free class that came with a package: %+v", e)
	}

	// Its maker removes it; Bob does not.
	if e := refused(t, acme, bob, "remove_class", `{"name": "CostOfServices"}`); e.Code != store.CodeForbidden {
		t.Errorf("Bob removes Ann's class: %+v", e)
	}
	if plan := run(t, acme, ann, "preview_remove", `{"class": "CostOfServices"}`); plan["removal"] == nil {
		t.Errorf("preview_remove answers %v", plan)
	}
	run(t, acme, ann, "remove_class", `{"name": "CostOfServices"}`)
	if left := run(t, acme, ann, "list_classes", `{"free": true}`)["classes"].([]any); len(left) != 0 {
		t.Errorf("the free classes after the removal: %v", left)
	}
}
