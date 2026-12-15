package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The guide the program belongs to.
const guide = "../../docs/manual/guides/run-a-process-across-systems.md"

// unix reads a file with the line endings of every platform made one.
func unix(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// played runs the program and returns what it prints.
func played(t *testing.T) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(&out, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	return strings.TrimRight(out.String(), "\n")
}

// The guide shows every definition the program stores, and no other:
// each is checked against the file the program reads, so the guide
// cannot drift from what the engine was given. They stand in blocks of
// jsonc, which the test of every chapter (TestManualExamples in package
// fado) leaves alone: it has no sender and takes no messages, so it
// could define neither the actions nor the inlets, and this program
// defines them all.
func TestTheGuideShowsTheDefinitions(t *testing.T) {
	page := unix(t, guide)
	shown := map[string]string{}
	for _, m := range regexp.MustCompile("(?s)<!-- definitions/([a-z.]+\\.json) -->\n```jsonc\n(.*?)\n```").FindAllStringSubmatch(page, -1) {
		shown[m[1]] = m[2]
	}
	files, err := filepath.Glob("definitions/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("the definitions of the program: %v %v", files, err)
	}
	for _, file := range files {
		name := filepath.Base(file)
		block, ok := shown[name]
		if !ok {
			t.Errorf("the guide does not show %s", name)
			continue
		}
		if got := strings.TrimRight(unix(t, file), "\n"); got != block {
			t.Errorf("%s is not the definition the guide shows", name)
		}
		delete(shown, name)
	}
	for name := range shown {
		t.Errorf("the guide shows %s, which the program does not have", name)
	}
}

// The guide shows what the program prints.
func TestTheGuideShowsWhatTheProgramPrints(t *testing.T) {
	page := unix(t, guide)
	printed := regexp.MustCompile("(?s)<!-- output of examples/across -->\n```text\n(.*?)\n```").FindStringSubmatch(page)
	if printed == nil {
		t.Fatal("the guide has no block for what the program prints")
	}
	if got := played(t); got != printed[1] {
		t.Errorf("the program prints\n%s\n\nand the guide shows\n%s", got, printed[1])
	}
}

// The table of the story says when each step comes and where it leaves
// the order: each row is held against a step the program printed, in
// the order of the table.
func TestTheStoryOfTheGuide(t *testing.T) {
	page := unix(t, guide)
	table := regexp.MustCompile("(?s)<!-- the story -->\n(.*?)\n\n").FindStringSubmatch(page)
	if table == nil {
		t.Fatal("the guide has no table of the story")
	}
	type step struct{ at, state string }
	var told []step
	for _, row := range strings.Split(table[1], "\n")[2:] {
		cells := strings.Split(strings.Trim(row, "|"), "|")
		if len(cells) != 3 {
			t.Fatalf("a row of the story has %d cells: %s", len(cells), row)
		}
		when, err := time.Parse("2 January, 15:04", strings.TrimSpace(cells[0]))
		if err != nil {
			t.Fatalf("the moment of a row: %v", err)
		}
		told = append(told, step{stamp(when), strings.Trim(strings.TrimSpace(cells[2]), "`")})
	}
	// What the program printed: the moment of each step that left the
	// order somewhere, and where.
	var seen []step
	at := ""
	for _, line := range strings.Split(played(t), "\n") {
		if line == "" {
			break
		}
		if moment := line[:12]; strings.TrimSpace(moment) != "" {
			at = moment
		}
		if _, stands, ok := strings.Cut(line, "the order is "); ok && !strings.Contains(line, "sends the message again") {
			state, _, _ := strings.Cut(stands, ",")
			seen = append(seen, step{at, state})
		}
	}
	if len(told) != len(seen) {
		t.Fatalf("the story has %d steps and the program printed %d: %v, %v", len(told), len(seen), told, seen)
	}
	for i := range told {
		// The carrier answers at 14:23, three minutes after the row's moment.
		if told[i].state != seen[i].state || (told[i].at != seen[i].at && told[i].state != "made") {
			t.Errorf("step %d: the story says %v and the program printed %v", i+1, told[i], seen[i])
		}
	}
}

// No secret is printed: not in a request the program tells of, not in a
// message, not in the log.
func TestNoSecretIsPrinted(t *testing.T) {
	out := played(t)
	for name, secret := range secrets {
		if strings.Contains(out, secret) {
			t.Errorf("the program prints the secret %s", name)
		}
	}
}
