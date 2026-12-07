package command

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/store"
)

// A person's phones and channels (ADR-0118, items 6, 8 and 9), command
// by command: Ann adds the phone in her pocket, lists it, turns mail
// off for herself and removes the phone; Olga, an administrator, gives
// Ann's addresses and reads them, and Jan does not.
func TestTheCommandsOfTellingPeople(t *testing.T) {
	// A program that sends to phones: the function of Send to the phone
	// is given, and the push service of the test is one a phone may name.
	o := store.Options{Users: true, Now: func() time.Time { return clock }, PushServices: []string{"push.test"}}
	o.Actions = map[string]store.ActionFunc{"notify.push": func(context.Context, *store.ActionCall) (store.Values, error) { return nil, nil }}
	s, err := store.Open(filepath.Join(t.TempDir(), "tell.fado"), o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	olga := store.Principal{ID: "olga", Kind: store.ActorPerson, System: []string{store.GroupAdministrators}}
	ann, jan := store.Principal{ID: "ann", Kind: store.ActorPerson}, store.Principal{ID: "jan", Kind: store.ActorPerson}
	run(t, s, store.Principal{System: []string{store.GroupAdministrators}}, "create_user", `{"id": "olga", "kind": "person", "system_groups": ["administrators"]}`)
	made := run(t, s, olga, "create_user", `{"id": "ann", "kind": "person", "email": "ann@acme.example", "mobile": "+48 601 200 300", "slack": "U04ANN2QX"}`)["user"].(map[string]any)
	if made["mobile"] != "+48601200300" || made["slack"] != "U04ANN2QX" {
		t.Fatalf("create_user answers %v", made)
	}
	run(t, s, olga, "create_user", `{"id": "jan", "kind": "person"}`)
	changed := run(t, s, olga, "set_user", `{"id": "ann", "teams": "29:1abc", "slack": ""}`)["user"].(map[string]any)
	if changed["teams"] != "29:1abc" || changed["slack"] != nil || changed["mobile"] != "+48601200300" {
		t.Errorf("set_user answers %v", changed)
	}
	if e := refused(t, s, olga, "set_user", `{"id": "ann", "mobile": "601200300"}`); e.Code != store.CodeBadValue || e.Path != "/mobile" {
		t.Errorf("a mobile number without its country: %+v", e)
	}
	// Where Ann is reached is hers and an administrator's to read.
	if u := run(t, s, jan, "get_user", `{"id": "ann"}`)["user"].(map[string]any); u["mobile"] != nil || u["teams"] != nil || u["email"] != "ann@acme.example" {
		t.Errorf("Jan reads of Ann: %v", u)
	}
	if u := run(t, s, ann, "get_user", `{"id": "ann"}`)["user"].(map[string]any); u["mobile"] != "+48601200300" {
		t.Errorf("Ann reads of herself: %v", u)
	}
	for _, u := range run(t, s, jan, "list_users", `{}`)["users"].([]any) {
		if u := u.(map[string]any); u["mobile"] != nil {
			t.Errorf("Jan lists a mobile number: %v", u)
		}
	}

	key := run(t, s, ann, "push_key", `{}`)["key"].(string)
	if raw, err := base64.RawURLEncoding.DecodeString(key); err != nil || len(raw) != 65 || raw[0] != 4 {
		t.Fatalf("push_key answers %q", key)
	}
	if again := run(t, s, jan, "push_key", `{}`)["key"]; again != key {
		t.Errorf("the key is %v for Jan and %s for Ann", again, key)
	}
	pocket, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sub := fmt.Sprintf(`{"endpoint": "https://push.test/send/abc", "expirationTime": null, "keys": {"p256dh": %q, "auth": "BTBZMqHH6r4Tts7J_aSIgg"}}`,
		base64.RawURLEncoding.EncodeToString(pocket.PublicKey().Bytes()))
	phone := run(t, s, ann, "add_phone", `{"subscription": `+sub+`, "label": "Ann's iPhone"}`)["phone"].(map[string]any)
	if phone["user"] != "ann" || phone["label"] != "Ann's iPhone" || phone["service"] != "push.test" || phone["endpoint"] != nil {
		t.Errorf("add_phone answers %v", phone)
	}
	for object, path := range map[string]string{
		`{"subscription": {"endpoint": "https://elsewhere.test/x", "keys": {"p256dh": "AA", "auth": "AA"}}}`: "/subscription/endpoint",
		`{"subscription": {"endpoint": "https://push.test/x", "keys": {"p256dh": "AA", "auth": "AA"}}}`:      "/subscription",
	} {
		if e := refused(t, s, ann, "add_phone", object); e.Code != store.CodeBadValue || e.Path != path {
			t.Errorf("add_phone %s: %+v", object, e)
		}
	}
	if e := refused(t, s, ann, "add_phone", `{"subscription": "a text"}`); e.Path != "/subscription" {
		t.Errorf("a subscription that is no object: %+v", e)
	}
	list := run(t, s, ann, "list_phones", `{}`)["phones"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["id"] != phone["id"] {
		t.Fatalf("list_phones answers %v", list)
	}
	if e := refused(t, s, jan, "list_phones", `{"user": "ann"}`); e.Code != store.CodeForbidden {
		t.Errorf("Jan lists Ann's phones: %+v", e)
	}
	if got := run(t, s, olga, "list_phones", `{"user": "ann"}`)["phones"].([]any); len(got) != 1 {
		t.Errorf("Olga lists Ann's phones: %v", got)
	}

	// Ann is reached on her phone, and no other channel is set up here:
	// she turns mail off, and may not turn the phone off too.
	quiet := run(t, s, ann, "set_channels", `{"quiet": ["mail"]}`)["user"].(map[string]any)
	if fmt.Sprint(quiet["quiet"]) != "[mail]" {
		t.Errorf("set_channels answers %v", quiet)
	}
	if e := refused(t, s, ann, "set_channels", `{"quiet": ["mail", "push"]}`); e.Code != store.CodeBadValue || e.Path != "/quiet" {
		t.Errorf("a list that leaves no way to reach Ann: %+v", e)
	}
	if e := refused(t, s, store.Principal{ID: "jan", Kind: store.ActorPerson, For: "ann"}, "set_channels", `{"quiet": []}`); e.Code != store.CodeForbidden {
		t.Errorf("Jan chooses Ann's channels: %+v", e)
	}

	if e := refused(t, s, jan, "remove_phone", `{"phone": "`+phone["id"].(string)+`"}`); e.Code != store.CodeUnknownPhone || e.Path != "/phone" {
		t.Errorf("Jan removes Ann's phone: %+v", e)
	}
	run(t, s, ann, "remove_phone", `{"phone": "`+phone["id"].(string)+`"}`)
	if got := run(t, s, ann, "list_phones", `{}`)["phones"].([]any); len(got) != 0 {
		t.Errorf("list_phones after the removal: %v", got)
	}

	// A server that sends nothing to phones offers no key, and a page
	// then offers no phone.
	plain, err := store.Open(filepath.Join(t.TempDir(), "plain.fado"), store.Options{Users: true})
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	run(t, plain, store.Principal{System: []string{store.GroupAdministrators}}, "create_user", `{"id": "ann", "kind": "person"}`)
	if e := refused(t, plain, ann, "push_key", `{}`); e.Code != store.CodeNotSupported {
		t.Errorf("push_key on a server that sends nothing to phones: %+v", e)
	}
}
