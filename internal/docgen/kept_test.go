package docgen

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/internal/command"
	"github.com/FadoDB/fadodb/internal/mcp"
)

// TestKept holds the engine to every list a release kept (ADR-0150,
// item 9): a line of a kept list that is gone or differs fails, until
// api/kept/differences.json names it with its record. With FADODB_KEEP
// set to the name of a release, which is what
//
//	make keep VERSION=v1.0.0
//
// does, it writes the list the engine has now as the list kept at that
// release, once: a kept list is never written again.
func TestKept(t *testing.T) {
	now, err := Promise("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join("..", "..", "api", "kept")
	if release := os.Getenv("FADODB_KEEP"); release != "" {
		keep(t, dir, release, now)
		return
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]string{}
	for _, file := range files {
		release := strings.TrimSuffix(filepath.Base(file), ".txt")
		if !aRelease.MatchString(release) {
			t.Errorf("api/kept/%s is named after no release: a kept list is named as v1.0.0.txt", filepath.Base(file))
			continue
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if len(linesOf(string(data))) < 1000 {
			t.Errorf("api/kept/%s holds %d lines: it is no list a release kept", filepath.Base(file), len(linesOf(string(data))))
		}
		kept[release] = string(data)
	}
	data, err := os.ReadFile(filepath.Join(dir, "differences.json"))
	if err != nil {
		t.Fatalf("api/kept/differences.json is missing; with no difference it holds []: %v", err)
	}
	var differences []Difference
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&differences); err != nil {
		t.Fatalf("api/kept/differences.json: %v", err)
	}
	fails := Held(now, kept, differences)
	for _, fail := range fails {
		t.Error(fail)
	}
	if len(fails) > 0 {
		t.Log("The engine no longer has what a release kept (ADR-0150). If that is a mistake, put it back. " +
			"If it is meant, name each line in api/kept/differences.json with the record that made the difference; " +
			"from 1.0 on that is a fault mended, a hole closed, or what is not ours (item 7), and nothing else.")
	}
}

// keep writes the list kept at a release.
func keep(t *testing.T, dir, release, now string) {
	if !aRelease.MatchString(release) {
		t.Fatalf("a kept list is named after a release, as v1.0.0, got %q", release)
	}
	written, err := os.ReadFile(filepath.Join("..", "..", "api", "promise.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(written), "\r\n", "\n") != now {
		t.Fatal("api/promise.txt is not what the engine has now: run `make docs`, commit, and keep the list then")
	}
	file, err := os.OpenFile(filepath.Join(dir, release+".txt"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatalf("the list kept at %s is not written: a kept list is written once and never again: %v", release, err)
	}
	if _, err := file.WriteString("# Kept at " + release + ".\n" + now); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("api/kept/%s.txt is written: the engine is held to it from now on", release)
}

// The list kept at a release in these tests, and the engine's now.
const keptThen = `# Kept at v1.0.0.
# The commands
command get: reads
command get takes class: text, needed
command get takes id: text, needed
command get answers document
command usage: reads
command usage takes app: text
code forbidden
case rules/outbox script "a call: it is sent once": aaaaaaaaaaaa
marked command usage
`

func TestHeld(t *testing.T) {
	const release = "v1.0.0"
	change := func(old, new string) string {
		if !strings.Contains(keptThen, old) {
			t.Fatalf("the kept list of the test has no %q", old)
		}
		return strings.Replace(keptThen, old, new, 1)
	}
	because := func(entry string) []Difference {
		return []Difference{{Kept: release, Entry: entry, Record: "ADR-0088", Why: "Passwords went, and the command with them."}}
	}
	for _, c := range []struct {
		name        string
		now         string
		differences []Difference
		// want is a piece of each failure, in their order; none when the
		// engine is held.
		want []string
	}{
		{name: "the same list", now: keptThen},
		{name: "an addition is free", now: keptThen + "command get takes version: whole number\ncommand put: writes\ncode busy\n"},
		{name: "an entry gone", now: change("code forbidden\n", ""), want: []string{"it is gone, and the list kept at v1.0.0 has it:\n      kept: code forbidden"}},
		{name: "a member gone", now: change("command get takes id: text, needed\n", ""), want: []string{"it is gone"}},
		{name: "a member of an answer gone", now: change("command get answers document\n", ""), want: []string{"kept: command get answers document"}},
		{name: "a type changed", now: change("takes id: text, needed", "takes id: whole number, needed"),
			want: []string{"it differs from the list kept at v1.0.0:\n      kept: command get takes id: text, needed\n      now:  command get takes id: whole number, needed"}},
		{name: "a member that was needed may be left out", now: change("takes class: text, needed", "takes class: text"), want: []string{"it differs"}},
		{name: "a mark changed", now: change("command get: reads", "command get: writes"), want: []string{"now:  command get: writes"}},
		{name: "a case changed", now: change("aaaaaaaaaaaa", "bbbbbbbbbbbb"),
			want: []string{"kept: case rules/outbox script \"a call: it is sent once\": aaaaaaaaaaaa\n      now:  case rules/outbox script \"a call: it is sent once\": bbbbbbbbbbbb"}},
		{name: "a case taken out", now: change("case rules/outbox script \"a call: it is sent once\": aaaaaaaaaaaa\n", ""), want: []string{"it is gone"}},

		{name: "a difference named", now: change("code forbidden\n", ""), differences: because("code forbidden")},
		{name: "several named at once", now: strings.ReplaceAll(strings.ReplaceAll(keptThen, "command get takes class: text, needed\n", ""), "command get takes id: text, needed\n", ""),
			differences: because("command get takes *")},
		{name: "a difference that names nothing", now: keptThen, differences: because("code forbidden"), want: []string{"names nothing"}},
		{name: "a difference of a line the list never had", now: change("code forbidden\n", ""),
			differences: append(because("code forbidden"), because("code never_there")...), want: []string{"\"code never_there\" of v1.0.0, names nothing"}},
		{name: "a difference of a list that is not kept", now: keptThen,
			differences: []Difference{{Kept: "v9.9.9", Entry: "code forbidden", Record: "ADR-0088", Why: "None."}}, want: []string{"there is none of that name"}},
		{name: "a difference without its record", now: change("code forbidden\n", ""),
			differences: []Difference{{Kept: release, Entry: "code forbidden", Record: "a fix", Why: "A fix."}}, want: []string{"its record is written as ADR-0000"}},
		{name: "a difference that does not say why", now: change("code forbidden\n", ""),
			differences: []Difference{{Kept: release, Entry: "code forbidden", Record: "ADR-0088"}}, want: []string{"it does not say why"}},
		{name: "a star alone names no line", now: change("code forbidden\n", ""),
			differences: []Difference{{Kept: release, Entry: "*", Record: "ADR-0088", Why: "All of it."}}, want: []string{"names no line", "it is gone"}},

		{name: "a marked part changes", now: change("command usage takes app: text\n", "command usage takes for: text, needed\n")},
		{name: "a marked part goes", now: strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(keptThen, "command usage: reads\n", ""), "command usage takes app: text\n", ""), "marked command usage\n", "")},
		{name: "a mark goes, and the part stays", now: change("marked command usage\n", "")},
		{name: "a promised part is marked", now: keptThen + "marked command get\n", want: []string{"\"command get\" is marked as what may still change, and the list kept at v1.0.0 promised it"}},
		{name: "a promised part is marked, and named", now: keptThen + "marked command get\n", differences: because("marked command get")},
		{name: "a new part comes marked", now: keptThen + "command spend: reads\nmarked command spend\n"},
	} {
		fails := Held(c.now, map[string]string{release: keptThen}, c.differences)
		if len(fails) != len(c.want) {
			t.Errorf("%s: %d failures, want %d: %q", c.name, len(fails), len(c.want), fails)
			continue
		}
		for i, piece := range c.want {
			if !strings.Contains(fails[i], piece) {
				t.Errorf("%s: failure %d is %q, want %q in it", c.name, i+1, fails[i], piece)
			}
		}
	}
	// Nothing kept, nothing held; and a list is held to each release
	// that kept one.
	if fails := Held("code busy\n", nil, nil); len(fails) != 0 {
		t.Errorf("with no kept list: %q", fails)
	}
	two := map[string]string{"v1.0.0": "code forbidden\n", "v1.1.0": "code forbidden\ncode busy\n"}
	if fails := Held("code forbidden\n", two, nil); len(fails) != 1 || !strings.Contains(fails[0], "kept at v1.1.0") {
		t.Errorf("a line the second release added is gone: %q", fails)
	}
}

// The list has what the engine has: a line for every command, of every
// kind of thing the record names, the same on every run.
func TestThePromise(t *testing.T) {
	text, err := Promise("..")
	if err != nil {
		t.Fatal(err)
	}
	again, err := Promise("..")
	if err != nil || again != text {
		t.Fatalf("the list is not written the same twice: %v", err)
	}
	if strings.Contains(text, "\r") || !strings.HasSuffix(text, "\n") || strings.Contains(text, os.TempDir()) {
		t.Error("the list holds a line ending of Windows, no last line ending, or a path of this machine")
	}
	lines := map[string]bool{}
	for _, line := range linesOf(text) {
		lines[line] = true
	}
	// Every command, and at the door either its tool or why it is none.
	for _, c := range command.Commands() {
		found := false
		for line := range lines {
			found = found || strings.HasPrefix(line, "command "+c.Name+": ")
		}
		if !found {
			t.Errorf("the list has no line for the command %s", c.Name)
		}
		if withheld := mcp.Withheld(c.Name) != ""; lines["door tool "+c.Name] == withheld || lines["door withholds "+c.Name] != withheld {
			t.Errorf("the list does not say of %s whether the door offers it as a tool", c.Name)
		}
	}
	for _, want := range []string{
		"number addresses: v1",
		"number bytecode format: 4",
		"number package format: 1",
		"number earliest layout brought up: 13",
		"command transition: writes",
		"command transition takes class: text, needed",
		"command transition takes sandbox: text",
		"command transition answers document",
		"command subscribe: reads, answers a stream",
		"command create_user: writes, of a database that keeps its users",
		"address GET /v1/file takes hash: in the query, needed",
		"address POST /v1/in/{inlet}",
		"code forbidden",
		"code stale_version",
		"event kind action_failed",
		"event member code: text, left out when empty",
		"schema call.schema.json /type: \"object\"",
		"view of a class has state",
		"view of a class, _events has code",
		"view of a class, _history has valid_from",
		"view of the rows of a variable has idx",
		"view SystemUsers has email: text",
		"door tool guide",
		"door tool show_flow takes definition: object",
		"door withholds subscribe",
		"door withholds create_key",
		"door protocol 2026-07-28",
		"go fado type DB: struct",
		"go fado type Document: = store.Document",
		"go fado func Open: func(string, fado.Options) (*fado.DB, error)",
		"go fado type DB method Transition: on a pointer, func(context.Context, string, string, string, fado.Values, ...fado.Option) (*fado.Document, error)",
		"go internal/store type Document: struct",
		"go internal/store type Document field Version: int64",
		"c void fado_free(void *answer)",
		"c typedef uint64_t fado_db",
		"program serve takes --listen: text",
		"program user invite takes --db: text",
		"program version",
		"settings the file has outbound",
		"settings limits has command_seconds",
	} {
		if !lines[want] {
			t.Errorf("the list has no line %q", want)
		}
	}
	for _, none := range []string{"command subscribe takes sandbox: text", "door tool subscribe", "door tool create_key"} {
		if lines[none] {
			t.Errorf("the list has the line %q", none)
		}
	}
	// The functions that are built, the cases of the suites, and the
	// calls of a database in Go.
	var functions, cases, methods int
	for line := range lines {
		switch {
		case strings.HasPrefix(line, "function "):
			functions++
		case strings.HasPrefix(line, "case "):
			cases++
		case strings.HasPrefix(line, "go fado type DB method "):
			methods++
		}
	}
	if functions < 100 || cases < 3000 || methods < 100 {
		t.Errorf("the list has %d functions, %d cases and %d calls of a database", functions, cases, methods)
	}
	if len(marked) != 0 {
		t.Errorf("%d parts are marked; the record names each under \"Marked\", and this test is told of it", len(marked))
	}
}
