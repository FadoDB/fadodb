package command

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/MojoHand70/fadodb/internal/store"
)

// An app's package is put as a file and named by its facts (ADR-0108,
// item 8): preview_import says what an import would do, and import_app
// does it. Olga designs; Bob, who is no designer, may do neither.
func TestTheCommandsOfAnImport(t *testing.T) {
	ctx := context.Background()
	open := func(name string) *store.Store {
		s, err := store.Open(filepath.Join(t.TempDir(), name+".fado"), store.Options{Users: true, Now: func() time.Time { return clock }})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	olga := store.Principal{ID: "olga", Kind: store.ActorPerson, System: []string{store.GroupAdministrators, store.GroupDesigners}}
	bob := store.Principal{ID: "bob", Kind: store.ActorPerson}
	sandbox, acme := open("acme-sandbox"), open("acme")
	run(t, sandbox, olga, "define_app", `{"definition": {"name": "Travel_requests"}}`)
	run(t, sandbox, olga, "define_class", `{"definition": {"name": "TravelRequest", "app": "Travel_requests", "variables": {"destination": {"type": "text"}},
 "states": {"initial": "asked", "list": ["asked", "approved"], "final": ["approved"]}, "transitions": [{"name": "approve", "from": "asked", "to": "approved"}],
 "access": {"read": "TRUE", "create": "INGROUP(\"travellers\")", "update": "TRUE", "delete": "FALSE"}}}`)
	var pkg bytes.Buffer
	if err := sandbox.ExportApp(ctx, &pkg, "Travel_requests", store.As(olga)); err != nil {
		t.Fatal(err)
	}
	facts, err := acme.PutBlob(ctx, "travel.fadoapp", "application/zip", bytes.NewReader(pkg.Bytes()), store.As(olga))
	if err != nil {
		t.Fatal(err)
	}
	named, _ := json.Marshal(map[string]any{"package": facts})

	plan := run(t, acme, olga, "preview_import", string(named))["import"].(map[string]any)
	things := plan["things"].([]any)
	if plan["refused"] != false || len(things) != 2 || things[1].(map[string]any)["status"] != "new" || plan["groups"].([]any)[0].(map[string]any)["name"] != "travellers" {
		t.Fatalf("preview_import answers %v", plan)
	}
	if e := refused(t, acme, bob, "import_app", string(named)); e.Code != store.CodeForbidden {
		t.Errorf("Bob imports: %+v", e)
	}
	done := run(t, acme, olga, "import_app", string(named))["import"].(map[string]any)
	if done["app"] != "Travel_requests" || done["refused"] != false {
		t.Errorf("import_app answers %v", done)
	}
	if got := run(t, acme, olga, "list_classes", `{"app": "Travel_requests"}`); len(got["classes"].([]any)) != 1 {
		t.Errorf("the classes of the app on acme: %v", got)
	}
	// A package the store does not hold, and bytes that are no package.
	if e := refused(t, acme, olga, "preview_import", `{"package": {"hash": "`+string(bytes.Repeat([]byte("a"), 64))+`"}}`); e.Code != store.CodeUnknownBlob {
		t.Errorf("a package nobody put: %+v", e)
	}
	other, _ := acme.PutBlob(ctx, "notes.txt", "text/plain", bytes.NewReader([]byte("no zip at all")), store.As(olga))
	notOne, _ := json.Marshal(map[string]any{"package": other})
	if e := refused(t, acme, olga, "preview_import", string(notOne)); e.Code != store.CodeBadValue {
		t.Errorf("bytes that are no package: %+v", e)
	}
}
