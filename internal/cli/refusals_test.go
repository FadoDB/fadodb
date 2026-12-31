package cli

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What a server keeps and says of what it refuses (ADR-0136), over its
// own doors: a batch, a tool withheld from agents, a key that was
// revoked, and an agent that signs in with a wrong one.
func TestAServerKeepsWhatItRefuses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme.fado")
	for _, args := range [][]string{
		{"init", path},
		{"user", "add", "olga", "--kind", "person", "--system", "administrators", "--system", "designers", "--db", path},
		{"user", "add", "payer", "--kind", "agent", "--group", "payables", "--db", path},
	} {
		if code, _, said := tool(args...); code != 0 {
			t.Fatalf("%v: %s", args, said)
		}
	}
	key := func(user string) string {
		_, out, _ := tool("key", "new", user, "--db", path)
		return strings.TrimSpace(out)
	}
	olga, payer, lost := key("olga"), key("payer"), key("payer")
	addr, said, stop := serving(t, "--listen", "127.0.0.1:0", path)
	base := "http://" + addr
	web := &http.Client{Timeout: 10 * time.Second}
	must := func(as, command, object string) string {
		t.Helper()
		code, body := ask(t, web, "POST", base+"/v1/"+command, as, object)
		if code != 200 {
			t.Fatalf("%s %s: %d %s", command, object, code, body)
		}
		return body
	}
	must(olga, "define_class", `{"definition": {"name": "Payment", "variables": {"amount": {"type": "number"}},
		"states": {"initial": "matched", "list": ["matched", "paid"]}, "transitions": [{"name": "pay", "from": "matched", "to": "paid", "guard": "amount > 0"}],
		"access": {"read": "TRUE", "create": "INGROUP(\"payables\")", "update": "INGROUP(\"payables\")"}}}`)
	for _, id := range []string{"P-1", "P-2", "P-3"} {
		must(payer, "create", `{"class": "Payment", "id": "`+id+`", "values": {"amount": `+map[string]string{"P-1": "0", "P-2": "10", "P-3": "0"}[id]+`}}`)
	}
	must(payer, "transition_many", `{"class": "Payment", "ids": ["P-1", "P-2", "P-3"], "transition": "pay"}`)

	// The door for agents offers no set_secret.
	req, _ := http.NewRequest("POST", base+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"set_secret","arguments":{"connection":"bank","secret":"token","value":"hunter2"}}}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+payer)
	req.Header.Set("MCP-Protocol-Version", "2025-11-25")
	resp, err := web.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// A key that was revoked names its user in the log, and tells its
	// caller what a key nobody knows tells.
	var keys struct {
		Keys []struct{ ID string }
	}
	if err := json.Unmarshal([]byte(must(payer, "list_keys", `{}`)), &keys); err != nil {
		t.Fatal(err)
	}
	var id string
	for _, k := range keys.Keys {
		if strings.Contains(lost, k.ID) {
			id = k.ID
		}
	}
	must(olga, "revoke_key", `{"key": "`+id+`"}`)
	unknown := strings.Replace(lost, id, "0000000000", 1)
	_, words := ask(t, web, "POST", base+"/v1/get", unknown, `{"class": "Payment", "id": "P-1"}`)
	if code, body := ask(t, web, "POST", base+"/v1/get", lost, `{"class": "Payment", "id": "P-1"}`); code != 401 || body != words {
		t.Errorf("a revoked key is answered %d %s, and one nobody knows %s", code, body, words)
	}
	// Signing in as itself with the key of another, and with the one that
	// was revoked.
	for _, secret := range []string{olga, lost} {
		form := strings.NewReader("grant_type=client_credentials&client_id=payer&client_secret=" + secret)
		if resp, err = web.Post(base+"/auth/token", "application/x-www-form-urlencoded", form); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Errorf("a wrong key signs in: %d", resp.StatusCode)
		}
	}

	var log struct {
		Refusals []struct {
			By, Kind, Command, Name, Class, ID, Code, Path, Key string
		}
	}
	if err := json.Unmarshal([]byte(must(olga, "refusals", `{}`)), &log); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range log.Refusals {
		lines = append(lines, strings.Join([]string{r.By, r.Kind, r.Command, r.Name, r.ID, r.Code, r.Path, r.Key}, "|"))
	}
	want := []string{
		"payer|agent|transition_many|pay|P-1|guard_false|/transitions/pay/guard|",
		"payer|agent|transition_many|pay|P-3|guard_false|/transitions/pay/guard|",
		"payer|agent|set_secret|bank/token||not_allowed||",
		"payer|agent|get|||unauthenticated||" + id,
		"payer|agent|auth/token|||unauthenticated||" + id,
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("the log of refusals is\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if body := must(olga, "sign_ins", `{"user": "payer"}`); !strings.Contains(body, `"way":"key","address":"127.0.0.1","ok":false}`) {
		t.Errorf("the log of sign-ins: %s", body)
	}

	if code := stop(); code != 0 {
		t.Fatalf("the server ended with %d", code)
	}
	for _, line := range []string{
		`"command":"transition_many","user":"payer","status":200,"ms":`, `"refused":2}`,
		`"command":"set_secret","door":"mcp","user":"payer","status":200,"code":"not_allowed"`,
	} {
		if !strings.Contains(said.String(), line) {
			t.Errorf("the server's lines do not say %s:\n%s", line, said)
		}
	}
	for _, never := range []string{"hunter2", lost, "entry_missing"} {
		if strings.Contains(said.String(), never) {
			t.Errorf("the server's lines say %s", never)
		}
	}
	// The check at a terminal counts the refusals and their seals.
	if code, out, _ := tool("check", path); code != 0 || !strings.Contains(out, " refusals, every seal matches") {
		t.Errorf("fadodb check: %d %s", code, out)
	}
}
