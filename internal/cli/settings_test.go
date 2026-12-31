package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/fado/httpdoor"
)

// The settings as ADR-0059, item 4, writes them, whole.
const settingsOfTheRecord = `{
  "outbound": {
    "hosts": ["hooks.acme.example"],
    "connections": {
      "slack": ["slack.com"],
      "books": ["books.acme.internal:8443"]
    }
  },
  "limits": {
    "request_bytes": 16777216,
    "command_seconds": 30,
    "commands": 64,
    "streams": 256
  }
}`

// The file of settings is read whole, and refused for anything it
// should not have (ADR-0059, item 4).
func TestTheSettings(t *testing.T) {
	s, err := parseSettings([]byte(settingsOfTheRecord))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(s.hosts, " ") != "hooks.acme.example" || len(s.connections) != 2 ||
		strings.Join(s.connections["slack"], " ") != "slack.com" || strings.Join(s.connections["books"], " ") != "books.acme.internal:8443" {
		t.Errorf("what may be called: %v, %v", s.hosts, s.connections)
	}
	if want := (httpdoor.Limits{RequestBytes: 16 << 20, CommandTime: 30 * time.Second, Commands: 64, Streams: 256}); s.limits != want {
		t.Errorf("the limits: %+v", s.limits)
	}
	if got := s.mayCall(); got != "its actions may call hooks.acme.example; over the connection books, books.acme.internal:8443; over the connection slack, slack.com" {
		t.Errorf("what the server says it may call: %s", got)
	}

	// A file that says nothing leaves everything as the server is when
	// it is told nothing: no host, and the limits of the door.
	for _, empty := range []string{`{}`, `{"outbound": {}, "limits": {}}`, `{"outbound": {"hosts": [], "connections": {}}}`} {
		s, err := parseSettings([]byte(empty))
		if err != nil || s.calls() || s.limits != (httpdoor.Limits{}) {
			t.Errorf("%s: %v, %+v", empty, err, s)
		}
		if err == nil && !strings.Contains(s.mayCall(), "may call no host") {
			t.Errorf("%s: the server says %s", empty, s.mayCall())
		}
	}
	// A time may have a fraction; a connection may have no host yet.
	if s, err := parseSettings([]byte(`{"limits": {"command_seconds": 0.5}, "outbound": {"connections": {"slack": []}}}`)); err != nil ||
		s.limits.CommandTime != 500*time.Millisecond || !s.calls() || !strings.Contains(s.mayCall(), "over the connection slack, no host") {
		t.Errorf("half a second, and a connection without hosts: %v, %+v", err, s)
	}
	// How long one request of an action may wait for its answer: a model
	// asked a question often needs a minute, beyond the usual ten seconds.
	if s, err := parseSettings([]byte(`{"outbound": {"connections": {"claude": ["api.anthropic.com"]}, "request_seconds": 90}}`)); err != nil ||
		s.requestTime != 90*time.Second || s.mayCall() != "its actions may call over the connection claude, api.anthropic.com; a request waits at most 90 seconds for its answer" {
		t.Errorf("a request that may wait a minute and a half: %v, %+v", err, s)
	}
	// What the operator lends and what is counted (ADR-0134, items 1 and 6).
	if s, err := parseSettings([]byte(`{"outbound": {"connections": {"claude": ["api.anthropic.com"], "slack": ["slack.com"]}, "lent": ["claude"],
 "usage": {"claude": {"what": "model", "counts": {"tokens_in": "usage.input_tokens", "tokens_out": "usage.output_tokens"}}}}}`)); err != nil ||
		fmt.Sprint(s.lent, s.usage) != "[claude] map[claude:{ model map[tokens_in:usage.input_tokens tokens_out:usage.output_tokens] [] <nil> <nil> <nil> <nil>}]" ||
		!strings.HasSuffix(s.mayCall(), "slack.com; its secrets are lent for claude; what is used is counted over claude") {
		t.Errorf("a connection lent and counted: %v, %+v", err, s)
	}
	// What a reply costs, and the first limit (ADR-0138, items 1 and 8).
	if s, err := parseSettings([]byte(`{"outbound": {"connections": {"model": ["model.example"]}, "usage": {"model": {"what": "model",
 "counts": {"read": "usage.input_tokens", "written": "usage.output_tokens"}, "total": ["written"], "limit": 0.5,
 "cost": {"name": "points", "per": 1000, "size": ["read"], "rates": [{"what": "small", "from": "2027-03-01", "over": 0, "each": {"read": 6, "written": 0}},
  {"what": "small", "each": {"read": 7, "written": 0.25}}, {"what": "*", "each": {"read": 70, "written": 110}}]}}}}}`)); err != nil {
		t.Errorf("a cost and a limit: %v", err)
	} else if u := s.usage["model"]; fmt.Sprint(*u.Cost) != "{points 1000 [read] [{small 2027-03-01 0 map[read:6 written:0]} {small  0 map[read:7 written:0.25]} {*  0 map[read:70 written:110]}]}" ||
		fmt.Sprint(u.Total, *u.Limit) != "[written] 0.5" || !strings.HasSuffix(s.mayCall(), "; what is used is counted over model, and what it costs over model") {
		t.Errorf("a cost and a limit: %+v, limit %v, %s", *u.Cost, *u.Limit, s.mayCall())
	}
	// One counted with another, which alone says how (ADR-0141, items 1
	// to 3).
	if s, err := parseSettings([]byte(`{"outbound": {"connections": {"model": ["model.example"], "chat": ["model.example"]},
 "usage": {"chat": {"with": "model"}, "model": {"counts": {"n": "usage.n"}, "cost": {"name": "points", "rates": [{"what": "*", "each": {"n": 7}}]}}}}}`)); err != nil {
		t.Errorf("one counted with another: %v", err)
	} else if s.usage["chat"].With != "model" || s.usage["chat"].Counts != nil ||
		!strings.HasSuffix(s.mayCall(), "; what is used is counted over chat, model, and what it costs over model; chat is counted with model, and they share one limit") {
		t.Errorf("one counted with another: %+v, %s", s.usage["chat"], s.mayCall())
	}
	for name, c := range map[string]struct{ chat, words string }{
		"with that is no name":          {`{"with": 5}`, "outbound.usage.chat.with is the name of the connection"},
		"with that is null":             {`{"with": null}`, "outbound.usage.chat.with is the name of the connection"},
		"with nothing":                  {`{"with": ""}`, "outbound.usage.chat.with is the name of the connection"},
		"counts beside with":            {`{"with": "model", "counts": {"n": "usage.n"}}`, "outbound.usage.chat has with and counts, and with stands alone"},
		"a limit and a cost beside it":  {`{"with": "model", "limit": 987654, "cost": {"rates": 987654}}`, "outbound.usage.chat has with and cost, limit, and with stands alone"},
		"the most beside with":          {`{"with": "model", "most": 987654, "included": 987654}`, "outbound.usage.chat has with and included, most, and with stands alone"},
		"with one that is not counted":  {`{"with": "slack"}`, `outbound.usage: with of the usage of chat is "slack", whose replies are not counted`},
		"with one that is not there":    {`{"with": "moon"}`, `outbound.usage: with of the usage of chat is "moon", whose replies are not counted`},
		"with itself":                   {`{"with": "chat"}`, "outbound.usage: with of the usage of chat is chat itself"},
		"with one with a with":          {`{"with": "mail"}`, "outbound.usage: with of the usage of chat is mail, which is counted with another itself"},
		"with and a word not known":     {`{"with": "model", "share": 1}`, `outbound.usage.chat has "share", which is no setting`},
		"neither with nor what to read": {`{}`, "outbound.usage.chat needs counts"},
	} {
		_, err := parseSettings([]byte(`{"outbound": {"connections": {"model": ["model.example"], "chat": ["model.example"], "mail": [], "slack": []},
 "usage": {"model": {"counts": {"n": "usage.n"}}, "mail": {"with": "model"}, "chat": ` + c.chat + `}}}`))
		if err == nil || !strings.Contains(err.Error(), c.words) {
			t.Errorf("%s: want %q, got %v", name, c.words, err)
		} else if strings.Contains(err.Error(), "987654") {
			t.Errorf("%s: the figure is told: %v", name, err)
		}
	}
	// A mistake in the rates is told by its place, never with a figure.
	for name, c := range map[string]struct{ usage, words string }{
		"a cost that is no object":      {`"cost": 987654`, "outbound.usage.model.cost is an object"},
		"a cost without a name":         {`"cost": {"rates": [987654]}`, "outbound.usage.model.cost.name is the name"},
		"a cost with another member":    {`"cost": {"name": "points", "price": 987654}`, `outbound.usage.model.cost has "price", which is no setting`},
		"rates for less than none":      {`"cost": {"name": "points", "per": -987654}`, "outbound.usage.model.cost.per is a number"},
		"rates for none":                {`"cost": {"name": "points", "per": 0, "rates": [987654]}`, "outbound.usage.model.cost.per is how many"},
		"a size that is no list":        {`"cost": {"name": "points", "size": 987654}`, "outbound.usage.model.cost.size is a list of names"},
		"rates that are no list":        {`"cost": {"name": "points", "rates": 987654}`, "outbound.usage.model.cost.rates is a list"},
		"no rates":                      {`"cost": {"name": "points", "rates": []}`, "outbound.usage.model.cost.rates is a list"},
		"a rate that is no object":      {`"cost": {"name": "points", "rates": [987654]}`, "outbound.usage.model.cost.rates, rate 1 is an object"},
		"a rate of nothing":             {`"cost": {"name": "points", "rates": [{"what": 987654}]}`, "outbound.usage.model.cost.rates, rate 1: what is the name"},
		"a rate from no day":            {`"cost": {"name": "points", "rates": [{"what": "*", "from": 987654}]}`, "outbound.usage.model.cost.rates, rate 1: from is the first day"},
		"a rate over a text":            {`"cost": {"name": "points", "rates": [{"what": "*", "over": "987654"}]}`, "outbound.usage.model.cost.rates, rate 1: over is a number"},
		"a rate without each":           {`"cost": {"name": "points", "rates": [{"what": "*"}]}`, "outbound.usage.model.cost.rates, rate 1: each is an object"},
		"a rate that is a text":         {`"cost": {"name": "points", "rates": [{"what": "*", "each": {"n": "987654"}}]}`, "outbound.usage.model.cost.rates, rate 1: n is a number of 0 or more"},
		"a rate that is null":           {`"cost": {"name": "points", "rates": [{"what": "*", "each": {"n": null}}]}`, "outbound.usage.model.cost.rates, rate 1: n is a number of 0 or more"},
		"a rate twice":                  {`"cost": {"name": "points", "rates": [{"what": "*", "each": {"n": 987654, "n": 1}}]}`, `outbound.usage.model.cost.rates, rate 1: each has "n" twice`},
		"no rate for any other":         {`"cost": {"name": "points", "rates": [{"what": "small", "each": {"n": 987654}}]}`, `outbound.usage: the cost of model: no rate is for "*"`},
		"a rate for what is no count":   {`"cost": {"name": "points", "rates": [{"what": "*", "each": {"n": 1, "m": 987654}}]}`, `rate 1, of "*" has "m", which is none of the counts`},
		"a limit that is a text":        {`"limit": "987654"`, "outbound.usage.model.limit is a number"},
		"a limit below 0":               {`"limit": -987654`, "outbound.usage.model.limit is a number"},
		"a most that is a text":         {`"most": "987654"`, "outbound.usage.model.most is a number"},
		"a most below 0":                {`"most": -987654`, "outbound.usage.model.most is a number"},
		"a limit above the most":        {`"limit": 987654, "most": 987653`, "outbound.usage: the limit of model is above its most"},
		"included that is null":         {`"included": null`, "outbound.usage.model.included is a number"},
		"a total that is no list":       {`"total": "n"`, "outbound.usage.model.total is a list of names"},
		"a total of what is no count":   {`"total": ["m"]`, "outbound.usage: the total of model"},
		"a cost under a count's name":   {`"cost": {"name": "N", "rates": [{"what": "*", "each": {"n": 987654}}]}`, "as one of the counts is"},
		"a second rate for larger ones": {`"cost": {"name": "points", "rates": [{"what": "*", "each": {"n": 1}}, {"what": "*", "over": 987654, "each": {"n": 1}}]}`, "size does not say"},
	} {
		_, err := parseSettings([]byte(`{"outbound": {"connections": {"model": ["model.example"]}, "usage": {"model": {"counts": {"n": "usage.n"}, ` + c.usage + `}}}}`))
		if err == nil || !strings.Contains(err.Error(), c.words) {
			t.Errorf("%s: want %q, got %v", name, c.words, err)
		} else if strings.Contains(err.Error(), "987654") {
			t.Errorf("%s: the figure is told: %v", name, err)
		}
	}
	// The proxies in front of the server (ADR-0088, item 8): addresses
	// and ranges, each kept as a range; an address written as IPv6 that
	// is IPv4 is IPv4; a range is cut to its bits.
	if s, err := parseSettings([]byte(`{"proxies": ["127.0.0.1", "::1", "10.1.2.3/8", "::ffff:192.0.2.1"]}`)); err != nil {
		t.Errorf("the proxies: %v", err)
	} else if got := fmt.Sprint(s.proxies); got != "[127.0.0.1/32 ::1/128 10.0.0.0/8 192.0.2.1/32]" {
		t.Errorf("the proxies are kept as %s", got)
	}
	if s, err := parseSettings([]byte(`{"proxies": []}`)); err != nil || len(s.proxies) != 0 {
		t.Errorf("no proxies: %v, %v", err, s.proxies)
	}

	for name, c := range map[string]struct{ file, words string }{
		"what is not JSON":                        {"{\n  \"limits\": {\n    \"commands\": 64,\n  }\n}", "it is not JSON, at line 4"},
		"what is no object":                       {`["slack.com"]`, "the file is an object, written in braces"},
		"a member that is no setting":             {`{"listen": ":8443"}`, `the file has "listen", which is no setting: it may have outbound, limits, inbound`},
		"a member in other letters":               {`{"Outbound": {}}`, `the file has "Outbound", which is no setting`},
		"a member twice":                          {`{"outbound": {"hosts": ["a.example"]}, "outbound": {}}`, `the file has "outbound" twice`},
		"something after the settings":            {`{} {}`, "it is not JSON"},
		"outbound that is no object":              {`{"outbound": ["slack.com"]}`, "outbound is an object"},
		"a member outbound does not have":         {`{"outbound": {"timeout": 5}}`, `outbound has "timeout", which is no setting: it may have hosts, connections, request_seconds`},
		"lent that is no list":                    {`{"outbound": {"connections": {"claude": []}, "lent": "claude"}}`, `outbound.lent is a list of connections, such as ["claude"], and here it is "claude"`},
		"lent that is no connection":              {`{"outbound": {"connections": {"claude": []}, "lent": ["openai"]}}`, `outbound.lent has "openai", which is none of outbound.connections`},
		"lent twice":                              {`{"outbound": {"connections": {"claude": []}, "lent": ["claude", "claude"]}}`, `outbound.lent has "claude" twice`},
		"usage of no connection":                  {`{"outbound": {"usage": {"claude": {"counts": {"n": "n"}}}}}`, `outbound.usage has "claude", which is none of outbound.connections`},
		"usage that counts nothing":               {`{"outbound": {"connections": {"claude": []}, "usage": {"claude": {"what": "model"}}}}`, "outbound.usage.claude needs counts"},
		"usage with an empty count":               {`{"outbound": {"connections": {"claude": []}, "usage": {"claude": {"counts": {}}}}}`, "counts 0 numbers"},
		"usage with a member it does not have":    {`{"outbound": {"connections": {"claude": []}, "usage": {"claude": {"model": "model"}}}}`, `outbound.usage.claude has "model", which is no setting: it may have with, what, counts`},
		"usage whose what is no text":             {`{"outbound": {"connections": {"claude": []}, "usage": {"claude": {"what": 1, "counts": {"n": "n"}}}}}`, "outbound.usage.claude.what is the path"},
		"a count that is no text":                 {`{"outbound": {"connections": {"claude": []}, "usage": {"claude": {"counts": {"n": 1}}}}}`, "outbound.usage.claude.counts.n is the path to a number"},
		"a count at no path":                      {`{"outbound": {"connections": {"claude": []}, "usage": {"claude": {"counts": {"n": "usage."}}}}}`, `"usage.", which is no path`},
		"a count twice":                           {`{"outbound": {"connections": {"claude": []}, "usage": {"claude": {"counts": {"n": "a", "n": "b"}}}}}`, `outbound.usage.claude.counts has "n" twice`},
		"a request waiting no time":               {`{"outbound": {"request_seconds": 0}}`, "outbound.request_seconds is a number of seconds above zero and at most 600"},
		"a request waiting past ten minutes":      {`{"outbound": {"request_seconds": 601}}`, "outbound.request_seconds is a number of seconds above zero and at most 600"},
		"hosts that are no list":                  {`{"outbound": {"hosts": "slack.com"}}`, "outbound.hosts is a list of hosts"},
		"a host that is no text":                  {`{"outbound": {"hosts": [443]}}`, "outbound.hosts is a list of hosts"},
		"hosts that are null":                     {`{"outbound": {"hosts": null}}`, "outbound.hosts is a list of hosts"},
		"connections that are a list":             {`{"outbound": {"connections": ["slack"]}}`, "outbound.connections is an object"},
		"a connection whose hosts are a text":     {`{"outbound": {"connections": {"slack": "slack.com"}}}`, "outbound.connections.slack is a list of hosts"},
		"a connection twice":                      {`{"outbound": {"connections": {"slack": [], "slack": []}}}`, `outbound.connections has "slack" twice`},
		"connections that differ in case":         {`{"outbound": {"connections": {"slack": ["slack.com"], "Slack": ["evil.example"]}}}`, "outbound.connections has Slack and slack, which differ in case only"},
		"a connection no definition can name":     {`{"outbound": {"connections": {"../books": []}}}`, `outbound.connections has "../books", which no definition can name`},
		"a connection named with two underscores": {`{"outbound": {"connections": {"books__eu": []}}}`, "which no definition can name"},
		"a limit the file does not have":          {`{"limits": {"users": 5}}`, `limits has "users", which is no setting: it may have request_bytes, command_seconds, commands, streams`},
		"a limit of zero":                         {`{"limits": {"commands": 0}}`, "limits.commands is a whole number above zero, and here it is 0; leave it out for the usual"},
		"a limit below zero":                      {`{"limits": {"request_bytes": -1}}`, "limits.request_bytes is a whole number above zero"},
		"a limit with a fraction":                 {`{"limits": {"commands": 6.5}}`, "limits.commands is a whole number above zero, and here it is 6.5"},
		"a limit written as a text":               {`{"limits": {"streams": "256"}}`, `limits.streams is a whole number above zero, and here it is "256"`},
		"a time of zero":                          {`{"limits": {"command_seconds": 0}}`, "limits.command_seconds is a number of seconds above zero and at most 86400"},
		"a time beyond a day":                     {`{"limits": {"command_seconds": 86401}}`, "limits.command_seconds is a number of seconds above zero and at most 86400"},
		"a time written as a text":                {`{"limits": {"command_seconds": "30s"}}`, "limits.command_seconds is a number of seconds"},
		"a time too short to keep":                {`{"limits": {"command_seconds": 0.0000001}}`, "limits.command_seconds is at least a millisecond"},
		"proxies that are no list":                {`{"proxies": "127.0.0.1"}`, `proxies is a list of the addresses of the proxies in front of the server, such as ["127.0.0.1"], and here it is "127.0.0.1"`},
		"proxies that are null":                   {`{"proxies": null}`, "proxies is a list of the addresses"},
		"a proxy that is a name":                  {`{"proxies": ["localhost"]}`, `proxies has "localhost", which is no address: write one such as 127.0.0.1 or ::1, or a range such as 10.0.0.0/8`},
		"a range wider than there are bits":       {`{"proxies": ["10.0.0.0/33"]}`, `proxies has "10.0.0.0/33", which is no address`},
		"a proxy with a zone":                     {`{"proxies": ["fe80::1%eth0"]}`, `proxies has "fe80::1%eth0", which is no address`},
		"a proxy with a port":                     {`{"proxies": ["127.0.0.1:8080"]}`, `proxies has "127.0.0.1:8080", which is no address`},
	} {
		if _, err := parseSettings([]byte(c.file)); err == nil || !strings.Contains(err.Error(), c.words) {
			t.Errorf("%s: want a refusal with %q, got %v", name, c.words, err)
		}
	}

	// The server refuses to start on settings it cannot read, before it
	// opens anything, and says which file and what is wrong with it.
	dir := t.TempDir()
	path := filepath.Join(dir, "acme.fado")
	if code, _, said := tool("init", path); code != 0 {
		t.Fatal(said)
	}
	write := func(name, text string) string {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	for name, c := range map[string]struct {
		args  []string
		words string
	}{
		"a file of settings that is not there": {[]string{"--settings", filepath.Join(dir, "none.json")}, "the file cannot be read"},
		"a setting the file should not have":   {[]string{"--settings", write("a.json", `{"listen": ":8443"}`)}, `a.json: the file has "listen", which is no setting`},
		"a host that is none":                  {[]string{"--settings", write("b.json", `{"outbound": {"hosts": ["https://slack.com/api"]}}`)}, "is not a host: write a name, .suffix, name:port or http://name:port"},
		"a host of a connection that is none":  {[]string{"--settings", write("c.json", `{"outbound": {"connections": {"slack": ["slack.com:https"]}}}`)}, "connection slack:"},
		"secrets lent with no place for own":   {[]string{"--settings", write("d.json", `{"outbound": {"connections": {"slack": ["slack.com"]}, "lent": ["slack"]}}`)}, "name one with --secrets-dir"},
		"a directory of secrets that is none":  {[]string{"--secrets-dir", filepath.Join(dir, "none")}, "there is no directory of secrets at"},
		"a file given as the directory":        {[]string{"--secrets-dir", path}, "there is no directory of secrets at"},
	} {
		code, _, said := tool(append([]string{"serve", path, "--listen", "127.0.0.1:0"}, c.args...)...)
		if code != 2 || !strings.Contains(said, c.words) {
			t.Errorf("%s: exit %d, want 2 and %q:\n%s", name, code, c.words, said)
		}
	}
	// What was refused held nothing: the database opens.
	if code, _, said := tool("user", "add", "olga", "--kind", "person", "--db", path); code != 0 {
		t.Errorf("the tool, after servers that did not start: exit %d\n%s", code, said)
	}
}

// Where a secret is (ADR-0059, item 5): a file in the directory of
// secrets, or the environment; read again each time it is asked.
func TestWhereASecretIs(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	env := map[string]string{}
	kept := &secrets{dir: dir, env: func(name string) (string, bool) { v, ok := env[name]; return v, ok }}
	put := func(file, value string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	find := func(connection, name string) string {
		t.Helper()
		value, err := kept.find(ctx, connection, name)
		if err != nil {
			return "no: " + err.Error()
		}
		return value
	}

	// Neither place has it, and the words say both, by the names the
	// operator needs and without the directory of the machine.
	got := find("slack", "token")
	if got != "no: the server's secrets directory has no file slack/token, and its environment no FADODB_SECRET_SLACK__TOKEN" || strings.Contains(got, dir) {
		t.Errorf("a secret that is nowhere: %s", got)
	}
	// The environment.
	env["FADODB_SECRET_SLACK__TOKEN"] = "from-the-environment"
	if got := find("slack", "token"); got != "from-the-environment" {
		t.Errorf("a secret of the environment: %s", got)
	}
	// The file is looked for first, and read without the end of its
	// line.
	put("slack/token", "from-the-file\n")
	if got := find("slack", "token"); got != "from-the-file" {
		t.Errorf("a secret of the directory: %q", got)
	}
	put("slack/token", "written on Windows\r\n")
	if got := find("slack", "token"); got != "written on Windows" {
		t.Errorf("a secret with the end of a line of Windows: %q", got)
	}
	// It is read again each time: a secret is changed without a restart.
	put("slack/token", "renewed")
	if got := find("slack", "token"); got != "renewed" {
		t.Errorf("a secret that was changed: %q", got)
	}
	// Names differ in case nowhere: the file and the variable are found
	// however the definition writes the names.
	if got := find("Slack", "Token"); got != "renewed" {
		t.Errorf("a secret asked for in other letters: %q", got)
	}
	env["FADODB_SECRET_BOOKS__SIGNING_KEY"] = "k"
	if got := find("Books", "signing_key"); got != "k" {
		t.Errorf("a secret of the environment asked for in other letters: %q", got)
	}
	// A file that is there and empty is no secret, and the environment
	// is not asked instead: the operator meant the file.
	put("slack/token", "\n")
	if got := find("slack", "token"); got != "no: the file slack/token of the server's secrets directory is empty" {
		t.Errorf("an empty file: %s", got)
	}
	// A file that cannot be a secret.
	put("slack/token", strings.Repeat("x", maxSecret+1))
	if got := find("slack", "token"); !strings.Contains(got, "cannot be read: it is longer than 65536 bytes") || strings.Contains(got, dir) {
		t.Errorf("a file that is too long: %s", got)
	}
	put("slack/long/x", "")
	if got := find("slack", "long"); !strings.HasPrefix(got, "no: the file slack/long of the server's secrets directory cannot be read") || strings.Contains(got, dir) {
		t.Errorf("a directory where the file should be: %s", got)
	}

	// One connection never reads the secret of another. With one
	// underscore between the names, the secret c of the connection a_b
	// and the secret b_c of the connection a would be one variable.
	env["FADODB_SECRET_A_B__C"] = "of a_b"
	if got := find("a_b", "c"); got != "of a_b" {
		t.Errorf("the secret c of a_b: %s", got)
	}
	if got := find("a", "b_c"); !strings.HasPrefix(got, "no: ") || !strings.Contains(got, "FADODB_SECRET_A__B_C") {
		t.Errorf("the secret b_c of a: %s", got)
	}
	// What is no name is never made a path.
	put("outside", "not a secret")
	for _, c := range [][2]string{{"..", "outside"}, {"slack", "../outside"}, {"", "token"}, {"slack", ""}, {"slack/x", "token"}, {"a__b", "c"}} {
		if got := find(c[0], c[1]); got != "no: it has no name a secret is kept under" {
			t.Errorf("the secret %q of %q: %s", c[1], c[0], got)
		}
	}

	// Without a directory, the environment alone.
	bare := &secrets{env: kept.env}
	if got, err := bare.find(ctx, "slack", "token"); err != nil || got != "from-the-environment" {
		t.Errorf("without a directory: %q, %v", got, err)
	}
	if _, err := bare.find(ctx, "mail", "password"); err == nil ||
		err.Error() != "the server's environment has no FADODB_SECRET_MAIL__PASSWORD, and the server was given no secrets directory, where it would be the file mail/password" {
		t.Errorf("without a directory, a secret that is nowhere: %v", err)
	}
}

// The books of a company, as a served database calls them: a receiver
// that keeps what it was sent.
type receiver struct {
	mu   sync.Mutex
	got  []string
	srv  *httptest.Server
	host string
}

func receiving(t *testing.T) *receiver {
	r := &receiver{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.got = append(r.got, req.Header.Get("Authorization")+" "+string(body))
		n := len(r.got)
		r.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"entry": "E-%d"}`, n)
	}))
	t.Cleanup(r.srv.Close)
	r.host = strings.TrimPrefix(r.srv.URL, "http://")
	return r
}

func (r *receiver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.got)
}

func (r *receiver) last() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.got) == 0 {
		return ""
	}
	return r.got[len(r.got)-1]
}

// blockOfTheChapter is a block of the chapter on serving, by the mark
// that stands before it.
func blockOfTheChapter(t *testing.T, mark string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", "docs", "manual", "serving-a-database.md"))
	if err != nil {
		t.Fatal(err)
	}
	chapter := strings.ReplaceAll(string(text), "\r\n", "\n")
	_, after, found := strings.Cut(chapter, "<!-- "+mark+" -->\n```")
	if !found {
		t.Fatalf("the chapter has no block marked %q", mark)
	}
	_, after, _ = strings.Cut(after, "\n")
	block, _, found := strings.Cut(after, "\n```")
	if !found {
		t.Fatalf("the block marked %q does not end", mark)
	}
	return block
}

// theModel answers every request with one reply.
type theModel struct{ body string }

func (theModel) Check(string, string) error { return nil }
func (m theModel) Send(context.Context, *fado.OutboundRequest) (*fado.OutboundReply, error) {
	return &fado.OutboundReply{Status: 200, Body: []byte(m.body)}, nil
}

// The rates of the chapter give the cost the chapter says, as usage
// answers it (ADR-0138, item 1).
func TestTheChapterOnWhatAReplyCosts(t *testing.T) {
	s, err := parseSettings([]byte(blockOfTheChapter(t, "what a reply costs")))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := fado.Open(filepath.Join(t.TempDir(), "acme.fado"), fado.Options{Users: true, Usage: s.usage,
		Outbound: theModel{`{"model": "small", "usage": {"input_tokens": 2000, "output_tokens": 500}}`}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}})
	if _, err := db.CreateUser(ctx, fado.User{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}}, fado.As(fado.Principal{System: []string{fado.GroupAdministrators}})); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DefineAction(ctx, []byte(`{"name": "model.ask", "connection": {"name": "model"}, "request": {"url": "\"https://model.example/ask\""}}`), olga); err != nil {
		t.Fatal(err)
	}
	if out, err := db.TryAction(ctx, "model.ask", nil, olga); err != nil || !out.OK {
		t.Fatalf("%+v %v", out, err)
	}
	rows, err := db.Usage(ctx, fado.UsageAsk{}, olga)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(rows[0])
	var want bytes.Buffer
	if err := json.Compact(&want, []byte(blockOfTheChapter(t, "what usage answers with a cost"))); err != nil || string(got) != want.String() {
		t.Errorf("usage answers %s, and the chapter says %s (%v)", got, want.String(), err)
	}
}

// The settings of the chapter count two connections together, and the
// limit set over the one holds over both (ADR-0141).
func TestTheChapterOnOneLimitForSeveral(t *testing.T) {
	s, err := parseSettings([]byte(blockOfTheChapter(t, "one limit for two connections")))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := fado.Open(filepath.Join(t.TempDir(), "acme.fado"), fado.Options{Users: true, Usage: s.usage})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators}})
	if _, err := db.CreateUser(ctx, fado.User{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators}}, fado.As(fado.Principal{System: []string{fado.GroupAdministrators}})); err != nil {
		t.Fatal(err)
	}
	limit := 500.0
	if _, err := db.SetConnection(ctx, "chat", fado.ConnectionChange{Limits: map[string]*float64{fado.SecretsServer: &limit}}, olga); err != nil {
		t.Fatal(err)
	}
	list, err := db.Connections(ctx, olga)
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	for i, with := range []string{"model", ""} {
		if c := list[i]; c.With != with || c.Limits[fado.SecretsServer] == nil || c.Limits[fado.SecretsServer].Amount != 500 {
			t.Errorf("the connection %s is with %q and has the limits %+v", c.Name, c.With, c.Limits)
		}
	}
}

// The host of the books in the chapter, and the address the chapter's
// action calls.
const (
	booksOfTheChapter   = "books.acme.internal:8443"
	addressOfTheChapter = "https://" + booksOfTheChapter + "/entries"
)

// A served database calls the hosts its settings list, with the secrets
// the operator keeps beside it, and nothing else (ADR-0059, items 2, 4,
// 5 and 6).
func TestWhatAServedDatabaseCalls(t *testing.T) {
	books := receiving(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "acme.fado")
	if code, _, said := tool("init", path); code != 0 {
		t.Fatal(said)
	}
	if code, _, said := tool("user", "add", "olga", "--kind", "person", "--system", "administrators", "--system", "designers", "--db", path); code != 0 {
		t.Fatal(said)
	}
	_, key, _ := tool("key", "new", "olga", "--db", path)
	key = strings.TrimSpace(key)
	client := &http.Client{Timeout: 10 * time.Second}
	// The action, the class and the settings are the chapter's own, with
	// the books of the test where the chapter has Acme's.
	definition := blockOfTheChapter(t, "the action")
	if !strings.Contains(definition, addressOfTheChapter) {
		t.Fatalf("the action of the chapter does not call %s:\n%s", addressOfTheChapter, definition)
	}
	definition = strings.Replace(definition, addressOfTheChapter, "http://"+books.host+"/entries", 1)
	orderOfTheBooks := blockOfTheChapter(t, "the class")
	settingsOfTheCase := blockOfTheChapter(t, "the settings of the case")
	if !strings.Contains(settingsOfTheCase, `"`+booksOfTheChapter+`"`) {
		t.Fatalf("the settings of the chapter do not list %s:\n%s", booksOfTheChapter, settingsOfTheCase)
	}
	settingsOfTheCase = strings.Replace(settingsOfTheCase, `"`+booksOfTheChapter+`"`, `"http://`+books.host+`"`, 1)
	// A request may be 4 KiB, beside what the chapter's settings say.
	settingsOfTheCase = strings.Replace(settingsOfTheCase, `"outbound":`, `"limits": {"request_bytes": 4096}, "outbound":`, 1)
	define := func(base, definition string) (int, string) {
		t.Helper()
		return ask(t, client, "POST", base+"/v1/define_action", key, `{"definition": `+definition+`}`)
	}

	// Told nothing, the server calls no host: an action that sends a
	// request cannot be defined (item 2), and the refusal says where the
	// hosts are listed.
	addr, log, stop := serving(t, path, "--listen", "127.0.0.1:0")
	if !strings.Contains(log.String(), "its actions may call no host") {
		t.Errorf("a server told nothing says:\n%s", log)
	}
	if status, body := define("http://"+addr, definition); status != 422 || !strings.Contains(body, `"code":"not_supported"`) || !strings.Contains(body, "its settings list the hosts it may call") {
		t.Errorf("a request defined on a server that calls no host: %d %s", status, body)
	}
	stop()

	// The operator lists the host of the books for the connection books,
	// keeps its token in a file, and lets a request be 4 KiB.
	settingsFile := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settingsFile, []byte(settingsOfTheCase), 0o600); err != nil {
		t.Fatal(err)
	}
	secretsDir := filepath.Join(dir, "secrets")
	token := filepath.Join(secretsDir, "books", "token")
	if err := os.MkdirAll(filepath.Dir(token), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte("tok-one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	addr, log, stop = serving(t, path, "--listen", "127.0.0.1:0", "--settings", settingsFile, "--secrets-dir", secretsDir)
	base := "http://" + addr
	if !strings.Contains(log.String(), "its actions may call over the connection books, http://"+books.host) {
		t.Errorf("the server says:\n%s", log)
	}

	// The action is defined, and the server can run it.
	if status, body := define(base, definition); status != 200 || !strings.Contains(body, `"name":"books.post","version":1`) {
		t.Fatalf("define_action: %d %s", status, body)
	}
	_, catalogue := ask(t, client, "POST", base+"/v1/list_actions", key, "{}")
	if at := strings.Index(catalogue, `"name":"books.post","kind":"declared"`); at < 0 || !strings.Contains(catalogue[at:], `"available":true`) {
		t.Errorf("the action in the catalogue of the server: %s", catalogue)
	}
	// What the settings do not list is refused when it is defined.
	for name, c := range map[string]struct{ definition, words string }{
		"a host the connection does not have": {strings.Replace(definition, books.host, "evil.example", 1), `"code":"not_allowed","path":"/request/url"`},
		"a connection the settings do not have": {strings.Replace(strings.Replace(definition, `"name": "books", "secrets"`, `"name": "slack", "secrets"`, 1), "books.post", "slack.post", 1),
			`"code":"unknown_connection","path":"/connection/name"`},
		"a request without a connection, to a host on no list": {`{"name": "hook.send", "request": {"url": "\"http://` + books.host + `/in\""}}`, `"code":"not_allowed","path":"/request/url"`},
	} {
		if status, body := define(base, c.definition); status != 422 || !strings.Contains(body, c.words) {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	// An action that a Go function runs is refused when it is defined,
	// with the code its rows would wait with, and told the way that
	// works on a server (item 6).
	status, body := define(base, `{"name": "mail.send", "params": {"to": "text"}}`)
	if status != 422 || !strings.Contains(body, `"code":"not_registered","path":"/name"`) || !strings.Contains(body, "give the definition a request") || !strings.Contains(body, "fadodb serve takes none") {
		t.Errorf("an action of a Go function, defined on a server: %d %s", status, body)
	}

	// Run once, the action reaches the books with the token of the file.
	try := func() string {
		t.Helper()
		_, body := ask(t, client, "POST", base+"/v1/try_action", key, `{"action": "books.post", "args": {"amount": 120}}`)
		return body
	}
	if body := try(); !strings.Contains(body, `"ok":true`) || !strings.Contains(body, `"entry":"E-1"`) || books.last() != `Bearer tok-one {"amount":120}` {
		t.Fatalf("the action, tried: %s\nthe books got: %s", body, books.last())
	}
	// The operator changes the token; the next request carries the new
	// one, and the server was not restarted (item 5).
	if err := os.WriteFile(token, []byte("tok-two"), 0o600); err != nil {
		t.Fatal(err)
	}
	if body := try(); !strings.Contains(body, `"ok":true`) || books.last() != `Bearer tok-two {"amount":120}` {
		t.Errorf("after the token was changed: %s\nthe books got: %s", body, books.last())
	}
	// Without the file, the environment.
	if err := os.Remove(token); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FADODB_SECRET_BOOKS__TOKEN", "tok-three")
	if body := try(); !strings.Contains(body, `"ok":true`) || books.last() != `Bearer tok-three {"amount":120}` {
		t.Errorf("with the token in the environment: %s\nthe books got: %s", body, books.last())
	}
	// In neither place: no answer, said by the names the operator needs.
	// Nothing was sent, and the words hold no directory of the machine.
	t.Setenv("FADODB_SECRET_BOOKS__TOKEN", "")
	sent := books.count()
	if body := try(); !strings.Contains(body, `"code":"secret_unavailable"`) || !strings.Contains(body, "no file books/token") || !strings.Contains(body, "FADODB_SECRET_BOOKS__TOKEN") ||
		strings.Contains(body, dir) || books.count() != sent {
		t.Errorf("without the token: %s", body)
	}

	// A commit queues the action, the server's worker sends it, and what
	// the books answer is written into the order.
	if err := os.WriteFile(token, []byte("tok-four"), 0o600); err != nil {
		t.Fatal(err)
	}
	if status, body := ask(t, client, "POST", base+"/v1/define_class", key, `{"definition": `+orderOfTheBooks+`}`); status != 200 {
		t.Fatalf("define_class: %d %s", status, body)
	}
	// The agent of sales, made by Olga, makes the order and sends it.
	if status, body := ask(t, client, "POST", base+"/v1/create_user", key, `{"id": "sales-agent", "kind": "agent", "groups": ["sales"]}`); status != 200 {
		t.Fatalf("create_user: %d %s", status, body)
	}
	_, body = ask(t, client, "POST", base+"/v1/create_key", key, `{"user": "sales-agent"}`)
	_, agent, found := strings.Cut(body, `"secret":"`)
	agent, _, _ = strings.Cut(agent, `"`)
	if !found || !strings.HasPrefix(agent, "fado_") {
		t.Fatalf("create_key: %s", body)
	}
	if status, body := ask(t, client, "POST", base+"/v1/create", agent, `{"class": "Order", "id": "o-1", "values": {"amount": 250}}`); status != 200 {
		t.Fatalf("create: %d %s", status, body)
	}
	if status, body := ask(t, client, "POST", base+"/v1/transition", agent, `{"class": "Order", "id": "o-1", "transition": "send"}`); status != 200 {
		t.Fatalf("transition: %d %s", status, body)
	}
	entry := fmt.Sprintf(`"entry":"E-%d"`, sent+1)
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		_, body := ask(t, client, "POST", base+"/v1/get", agent, `{"class": "Order", "id": "o-1"}`)
		if strings.Contains(body, entry) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the order did not get its entry: %s\nthe books got: %s\n%s", body, books.last(), log)
		}
	}
	if books.last() != `Bearer tok-four {"amount":250}` {
		t.Errorf("the books got: %s", books.last())
	}

	// The limits of the settings are the door's: a request over 4 KiB is
	// refused.
	if status, body := ask(t, client, "POST", base+"/v1/create", agent, `{"class": "Order", "values": {"amount": 1}, "id": "`+strings.Repeat("x", 5000)+`"}`); status != 413 || !strings.Contains(body, "too_large") {
		t.Errorf("a request beyond the limit of the settings: %d %s", status, body)
	}
	if code := stop(); code != 0 {
		t.Errorf("the server ended with %d:\n%s", code, log)
	}
	// No secret is in what the server wrote.
	for _, secret := range []string{"tok-one", "tok-two", "tok-three", "tok-four", agent} {
		if strings.Contains(log.String(), secret) {
			t.Errorf("the server wrote the secret %q:\n%s", secret, log)
		}
	}

	// Served again without the settings, the action is still defined and
	// cannot run: the server says so when it starts.
	_, log, stop = serving(t, path, "--listen", "127.0.0.1:0")
	if !strings.Contains(log.String(), "the action books.post sends its request over the connection books, which the settings do not have: it does not run") {
		t.Errorf("a server without the settings of its actions says:\n%s", log)
	}
	stop()
	// And with the settings and no token, which secret is missing.
	_, log, stop = serving(t, path, "--listen", "127.0.0.1:0", "--settings", settingsFile)
	if !strings.Contains(log.String(), "the action books.post reads the secret token of the connection books, and the server's environment has no FADODB_SECRET_BOOKS__TOKEN") {
		t.Errorf("a server without the secret of its action says:\n%s", log)
	}
	stop()
}

// The time a request of an action may wait for its answer is the
// operator's: a receiver that answers after 300 milliseconds is no answer
// to a server that lets a request wait 50 of them, and is an answer to one
// that lets it wait five seconds.
func TestHowLongARequestWaits(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		time.Sleep(300 * time.Millisecond)
		_, _ = w.Write([]byte(`{"entry": "E-1"}`))
	}))
	defer slow.Close()
	host := strings.TrimPrefix(slow.URL, "http://")
	dir := t.TempDir()
	path := filepath.Join(dir, "acme.fado")
	if code, _, said := tool("init", path); code != 0 {
		t.Fatal(said)
	}
	if code, _, said := tool("user", "add", "olga", "--kind", "person", "--system", "administrators", "--system", "designers", "--db", path); code != 0 {
		t.Fatal(said)
	}
	_, key, _ := tool("key", "new", "olga", "--db", path)
	key = strings.TrimSpace(key)
	client := &http.Client{Timeout: 10 * time.Second}
	t.Setenv("FADODB_SECRET_BOOKS__TOKEN", "tok")
	definition := `{"name": "books.post", "params": {"amount": "number"}, "returns": {"entry": "text"},
 "connection": {"name": "books", "secrets": ["token"]},
 "request": {"url": "\"` + slow.URL + `/entries\"", "headers": {"Authorization": "\"Bearer \" & SECRET(\"token\")"}, "body": {"amount": "amount"}},
 "result": {"entry": "JSONVALUE(BODY, \"entry\")"}}`
	for i, c := range []struct{ seconds, says, answer string }{
		{"0.05", "a request waits at most 0.05 seconds for its answer", `"code":"no_reply"`},
		{"5", "a request waits at most 5 seconds for its answer", `"entry":"E-1"`},
	} {
		settingsFile := filepath.Join(dir, "settings.json")
		if err := os.WriteFile(settingsFile, []byte(`{"outbound": {"connections": {"books": ["http://`+host+`"]}, "request_seconds": `+c.seconds+`}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		addr, log, stop := serving(t, path, "--listen", "127.0.0.1:0", "--settings", settingsFile)
		base := "http://" + addr
		if !strings.Contains(log.String(), c.says) {
			t.Errorf("%s seconds: the server says:\n%s", c.seconds, log)
		}
		if i == 0 {
			if status, body := ask(t, client, "POST", base+"/v1/define_action", key, `{"definition": `+definition+`}`); status != 200 {
				t.Fatalf("define_action: %d %s", status, body)
			}
		}
		if _, body := ask(t, client, "POST", base+"/v1/try_action", key, `{"action": "books.post", "args": {"amount": 120}}`); !strings.Contains(body, c.answer) {
			t.Errorf("%s seconds: the action, tried: %s", c.seconds, body)
		}
		if code := stop(); code != 0 {
			t.Errorf("the server ended with %d:\n%s", code, log)
		}
	}
}

// A database that a program of the company's own kept may hold actions
// that Go functions run. The server runs none (ADR-0059, item 6): it
// says which they are when it starts, and they do not run on it.
func TestAServedDatabaseWithActionsOfGoFunctions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "acme.fado")
	if code, _, said := tool("init", path); code != 0 {
		t.Fatal(said)
	}
	db, err := fado.Open(path, fado.Options{Users: true, Actions: map[string]fado.ActionFunc{
		"mail.send": func(context.Context, *fado.ActionCall) (fado.Values, error) { return nil, nil },
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.DefineAction(context.Background(), []byte(`{"name": "mail.send", "params": {"to": "text"}}`), fado.As(fado.Principal{System: []string{fado.GroupDesigners}})); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if code, _, said := tool("user", "add", "olga", "--kind", "person", "--system", "administrators", "--db", path); code != 0 {
		t.Fatal(said)
	}
	_, key, _ := tool("key", "new", "olga", "--db", path)

	addr, log, stop := serving(t, path, "--listen", "127.0.0.1:0")
	defer stop()
	if !strings.Contains(log.String(), "the database has actions that a Go function runs, and this server runs none: mail.send") {
		t.Errorf("the server says:\n%s", log)
	}
	client := &http.Client{Timeout: 10 * time.Second}
	// The catalogue says the same to a caller.
	status, body := ask(t, client, "POST", "http://"+addr+"/v1/list_actions", strings.TrimSpace(key), "{}")
	if status != 200 || !strings.Contains(body, `"name":"mail.send","kind":"registered"`) {
		t.Fatalf("list_actions: %d %s", status, body)
	}
	if at := strings.Index(body, `"name":"mail.send"`); !strings.Contains(body[at:], `"available":false`) {
		t.Errorf("the action of a Go function, in the catalogue of a server: %s", body[at:])
	}
	status, body = ask(t, client, "POST", "http://"+addr+"/v1/try_action", strings.TrimSpace(key), `{"action": "mail.send", "args": {"to": "olga"}}`)
	if status != 422 || !strings.Contains(body, `"code":"not_registered"`) {
		t.Errorf("the action of a Go function, tried on a server: %d %s", status, body)
	}
}

// The settings of telling people (ADR-0118, item 12): Send to the phone
// is on unless they turn it off, and a phone names one of the usual
// push services unless they list others.
func TestSettings_Notify(t *testing.T) {
	if s, err := parseSettings([]byte(`{}`)); err != nil || s.noPush || s.pushServices != nil {
		t.Errorf("told nothing: %+v, %v", s, err)
	}
	if s, err := parseSettings([]byte(`{"notify": {"push": false}}`)); err != nil || !s.noPush {
		t.Errorf("the phones turned off: %+v, %v", s, err)
	}
	if s, err := parseSettings([]byte(`{"notify": {"push": true, "push_services": ["push.acme.example"]}}`)); err != nil || s.noPush || len(s.pushServices) != 1 {
		t.Errorf("push services of the operator's own: %+v, %v", s, err)
	}
	for _, bad := range []string{`{"notify": {"push": "yes"}}`, `{"notify": {"mail": true}}`, `{"notify": {"push_services": []}}`, `{"notify": true}`} {
		if _, err := parseSettings([]byte(bad)); err == nil {
			t.Errorf("the settings %s were taken", bad)
		}
	}
}

// How long a log is kept (ADR-0146): the logs that take a time, each a
// whole number of months.
func TestSettings_Logs(t *testing.T) {
	if s, err := parseSettings([]byte(`{}`)); err != nil || s.keepLogs != nil {
		t.Errorf("told nothing: %+v, %v", s, err)
	}
	s, err := parseSettings([]byte(`{"logs": {"keep_months": {"reads": 24, "sign_ins": 1, "usage": 120}}}`))
	if err != nil || !maps.Equal(s.keepLogs, map[string]int{"reads": 24, "sign_ins": 1, "usage": 120}) {
		t.Errorf("three logs: %+v, %v", s, err)
	}
	for _, bad := range []string{
		`{"logs": 12}`, `{"logs": {"keep_days": 30}}`, `{"logs": {"keep_months": 24}}`, `{"logs": {"keep_months": {"events": 24}}}`,
		`{"logs": {"keep_months": {"inlet_messages": 24}}}`, `{"logs": {"keep_months": {"reads": 0}}}`, `{"logs": {"keep_months": {"reads": 1.5}}}`,
		`{"logs": {"keep_months": {"reads": 121}}}`, `{"logs": {"keep_months": {"reads": "24"}}}`, `{"logs": {"keep_months": {"reads": 1, "reads": 2}}}`,
	} {
		if _, err := parseSettings([]byte(bad)); err == nil {
			t.Errorf("the settings %s were taken", bad)
		}
	}
}

// How mail goes out is the server's to say (ADR-0118, item 12): who the
// mails are from, and one way out, the sending service or a mail server
// of the client's own.
func TestSettings_Mail(t *testing.T) {
	s, err := parseSettings([]byte(`{"notify": {"mail": {"from": "FadoDB at Acme <fado@acme.example>", "service": "mailersend"}}}`))
	if err != nil || s.mail == nil || s.mail.from.Name != "FadoDB at Acme" || s.mail.from.Email != "fado@acme.example" || s.mail.service != "mailersend" || s.mail.secret() != "key" || s.noPush {
		t.Errorf("mail through the sending service: %+v, %v", s.mail, err)
	}
	s, err = parseSettings([]byte(`{"notify": {"mail": {"from": "fado@acme.example", "smtp": "smtp.acme.example:587", "user": "fado"}}}`))
	if err != nil || s.mail == nil || s.mail.from.Email != "fado@acme.example" || s.mail.smtp != "smtp.acme.example:587" || s.mail.user != "fado" || s.mail.secret() != "password" {
		t.Errorf("mail through the client's mail server: %+v, %v", s.mail, err)
	}
	// A relay that asks for no sign-in reads no secret.
	if s, err := parseSettings([]byte(`{"notify": {"mail": {"from": "fado@acme.example", "smtp": "127.0.0.1:25"}}}`)); err != nil || s.mail.secret() != "" {
		t.Errorf("mail through a relay with no sign-in: %+v, %v", s.mail, err)
	}
	if s, err := parseSettings([]byte(`{}`)); err != nil || s.mail != nil {
		t.Errorf("told nothing, the settings send mail: %+v, %v", s.mail, err)
	}
	for bad, want := range map[string]string{
		`{"notify": {"mail": {"service": "mailersend"}}}`:                                               "notify.mail needs from",
		`{"notify": {"mail": {"from": "nobody", "service": "mailersend"}}}`:                             "it is no address of mail",
		`{"notify": {"mail": {"from": "fado@acme.example"}}}`:                                           "notify.mail needs the way the mails go out",
		`{"notify": {"mail": {"from": "fado@acme.example", "service": "mailersend", "smtp": "a:25"}}}`:  "mail goes one way",
		`{"notify": {"mail": {"from": "fado@acme.example", "service": "sendgrid"}}}`:                    "the sending service the server knows is mailersend",
		`{"notify": {"mail": {"from": "fado@acme.example", "service": "mailersend", "user": "fado"}}}`:  "leave user out",
		`{"notify": {"mail": {"from": "fado@acme.example", "smtp": "smtp.acme.example"}}}`:              "the mail server and its port",
		`{"notify": {"mail": {"from": "fado@acme.example", "smtp": "smtp.acme.example:mail"}}}`:         "the mail server and its port",
		`{"notify": {"mail": {"from": "fado@acme.example", "smtp": "a:25", "password": "x"}}}`:          `"password", which is no setting`,
		`{"notify": {"mail": {"from": "fado@acme.example", "service": "mailersend", "key": "mlsn.x"}}}`: `"key", which is no setting`,
		// One name finds one secret.
		`{"outbound": {"connections": {"Mail": ["mail.acme.example"]}}, "notify": {"mail": {"from": "fado@acme.example", "service": "mailersend"}}}`: "one name finds one secret",
	} {
		if _, err := parseSettings([]byte(bad)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the settings %s: %v, want a refusal that says %q", bad, err, want)
		}
	}
}
