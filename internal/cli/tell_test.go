package cli

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The server tells people what waits for them (ADR-0118): told nothing
// it carries out Send to the phone, and a rule on a state's door reaches
// the phone a person added, through the push service the phone named.
// The settings turn it off.
func TestAServerSendsToThePhone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme.fado")
	for _, args := range [][]string{
		{"init", path},
		{"user", "add", "olga", "--kind", "person", "--system", "administrators", "--system", "designers", "--db", path},
		{"user", "add", "ann", "--kind", "person", "--group", "approvers", "--db", path},
	} {
		if code, _, said := tool(args...); code != 0 {
			t.Fatalf("fadodb %s: %d\n%s", strings.Join(args, " "), code, said)
		}
	}
	key := func(user string) string {
		t.Helper()
		code, key, said := tool("key", "new", user, "--db", path)
		if code != 0 {
			t.Fatalf("key new %s: %d\n%s", user, code, said)
		}
		return strings.TrimSpace(key)
	}
	olga, ann := key("olga"), key("ann")

	// The push service of Ann's phone: it keeps what it is sent.
	var mu sync.Mutex
	var pushed []http.Header
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		pushed = append(pushed, r.Header.Clone())
		mu.Unlock()
		w.WriteHeader(201)
	}))
	defer service.Close()
	settings := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(settings, []byte(`{"notify": {"push_services": ["http://`+service.Listener.Addr().String()+`"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	addr, said, stop := serving(t, path, "--listen", "127.0.0.1:0", "--settings", settings)
	client := &http.Client{}
	send := func(key, command, object string) map[string]any {
		t.Helper()
		code, body := ask(t, client, "POST", "http://"+addr+"/v1/"+command, key, object)
		var out map[string]any
		if json.Unmarshal([]byte(body), &out) != nil || code != 200 {
			t.Fatalf("%s %s: %d %s", command, object, code, body)
		}
		return out
	}
	// ran waits until the worker of the server has run every action
	// that was queued.
	ran := func() {
		t.Helper()
		for range 200 {
			waits := false
			for _, q := range send(olga, "outbox", `{}`)["actions"].([]any) {
				waits = waits || q.(map[string]any)["status"] == "pending"
			}
			if !waits {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("the actions of the door did not run in four seconds")
	}
	if !strings.Contains(said.String(), tellsPhones) {
		t.Errorf("the server does not say that it sends to phones:\n%s", said)
	}
	for _, a := range send(olga, "list_actions", `{}`)["actions"].([]any) {
		if a := a.(map[string]any); strings.HasPrefix(a["name"].(string), "notify.") && a["available"] != (a["name"] == "notify.push") {
			t.Errorf("the catalogue says of %s: available %v", a["name"], a["available"])
		}
	}

	// Ann's phone, as the people's page on it adds it.
	public := send(ann, "push_key", `{}`)["key"].(string)
	pocket, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	phone := send(ann, "add_phone", fmt.Sprintf(`{"subscription": {"endpoint": "%s/push/ann", "keys": {"p256dh": %q, "auth": "BTBZMqHH6r4Tts7J_aSIgg"}}, "label": "Ann's iPhone"}`,
		service.URL, base64.RawURLEncoding.EncodeToString(pocket.PublicKey().Bytes())))["phone"].(map[string]any)
	if phone["label"] != "Ann's iPhone" {
		t.Errorf("add_phone answers %v", phone)
	}

	send(olga, "define_class", `{"definition": {"name": "Leave",
	  "variables": {"who": {"type": "text", "default": "USER()"}},
	  "states": {"initial": "draft", "list": ["draft", "waiting"]},
	  "transitions": [{"name": "file", "from": "draft", "to": "waiting"}],
	  "rules": [{"on": "enter", "state": "waiting", "do": [{"action": "notify.push",
	    "args": {"groups": ["\"approvers\""], "title": "\"Leave of \" & who", "message": "\"It waits for you.\""}}]}],
	  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"file": "TRUE"}}}}`)
	id := send(olga, "create", `{"class": "Leave"}`)["document"].(map[string]any)["id"].(string)
	send(olga, "transition", `{"class": "Leave", "id": "`+id+`", "transition": "file"}`)
	ran()
	mu.Lock()
	got := append([]http.Header(nil), pushed...)
	mu.Unlock()
	if len(got) != 1 || !strings.HasPrefix(got[0].Get("Authorization"), "vapid t=") || !strings.HasSuffix(got[0].Get("Authorization"), ", k="+public) || got[0].Get("Content-Encoding") != "aes128gcm" {
		t.Errorf("the push service of Ann's phone was sent %v", got)
	}
	if list := send(ann, "list_phones", `{}`)["phones"].([]any); len(list) != 1 || list[0].(map[string]any)["reached_at"] == nil {
		t.Errorf("Ann's phones after the message: %v", list)
	}
	stop()

	// The settings turn it off: the pages are given no key, so they
	// offer no phone, and the action reaches nobody and says so.
	if err := os.WriteFile(settings, []byte(`{"notify": {"push": false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	addr, said, _ = serving(t, path, "--listen", "127.0.0.1:0", "--settings", settings)
	if !strings.Contains(said.String(), tellsNobody) {
		t.Errorf("the server does not say that it tells nobody:\n%s", said)
	}
	if code, body := ask(t, client, "POST", "http://"+addr+"/v1/push_key", ann, `{}`); code == 200 || !strings.Contains(body, "not_supported") {
		t.Errorf("push_key on a server whose phones are off: %d %s", code, body)
	}
	id = send(olga, "create", `{"class": "Leave"}`)["document"].(map[string]any)["id"].(string)
	send(olga, "transition", `{"class": "Leave", "id": "`+id+`", "transition": "file"}`)
	ran()
	mu.Lock()
	if len(pushed) != 1 {
		t.Errorf("with the phones off, the push service was sent %d messages", len(pushed))
	}
	mu.Unlock()
	for _, q := range send(olga, "outbox", `{}`)["actions"].([]any) {
		if q := q.(map[string]any); q["status"] != "done" {
			t.Errorf("an action of the door did not run: %v", q)
		}
	}
}
