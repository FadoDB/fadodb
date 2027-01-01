package fado_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/store"
)

// The chapter on versions says what a release may change and what it
// may not (ADR-0150). TestVersions holds what it shows of the engine as
// it is today: the two refusals of a database the engine does not bring
// up, word for word, the numbers of the layout and of the formats, and
// what the chapter says is marked.
func TestVersions(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "versions.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(page), "\r\n", "\n")
	dir := t.TempDir()

	// A database this engine makes, and the layout it has.
	made := func(name string) string {
		path := filepath.Join(dir, name)
		db, err := fado.Open(path, fado.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		return path
	}
	laidOut := func(path, set string, args ...any) int {
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()
		if set != "" {
			if _, err := raw.Exec(set, args...); err != nil {
				t.Fatal(err)
			}
		}
		var layout int
		if err := raw.QueryRow("SELECT version FROM schema_version").Scan(&layout); err != nil {
			t.Fatal(err)
		}
		return layout
	}
	layout := laidOut(made("now.fado"), "")

	// The numbers of the layout, as the chapter's table has them.
	numbers := map[string]string{}
	for _, row := range rows(marked(t, page, "the numbers of the layout")) {
		numbers[row[0]] = row[1]
	}
	for what, want := range map[string]int{
		"The layout this engine writes":                       layout,
		"The earliest layout it brings up, the one of v0.7.0": store.OldestUpgraded,
	} {
		if numbers[what] != strconv.Itoa(want) {
			t.Errorf("the chapter says %q is %q, and the engine has %d", what, numbers[what], want)
		}
	}
	// And the numbers things carry on their own.
	today := map[string]string{}
	for _, row := range rows(marked(t, page, "the numbers")) {
		today[row[0]] = row[1]
	}
	for what, want := range map[string]string{
		"The bytecode's format":    strconv.Itoa(formula.FormatVersion),
		"The package's format":     strconv.Itoa(store.PackageFormat),
		"The layout of a database": strconv.Itoa(layout),
		"The addresses":            "/v1",
	} {
		if today[what] != want {
			t.Errorf("the chapter says %q is %q today, and the engine has %s", what, today[what], want)
		}
	}

	// A database a later release has opened is refused, in the words
	// the chapter shows.
	newer := made("newer.fado")
	laidOut(newer, "UPDATE schema_version SET version = ?", layout+1)
	_, err = fado.Open(newer, fado.Options{})
	if fado.ErrorCode(err) != "not_supported" || !strings.Contains(text, "\n"+err.Error()+"\n") {
		t.Errorf("a database of a newer engine is refused with %q, which the chapter does not show", err)
	}
	// So is a file of a release before v0.7.0.
	earlier := made("earlier.fado")
	laidOut(earlier, "UPDATE schema_version SET version = ?", store.OldestUpgraded-1)
	_, err = fado.Open(earlier, fado.Options{})
	if fado.ErrorCode(err) != "not_supported" || !strings.Contains(text, "\n"+err.Error()+"\n") {
		t.Errorf("a database of a release before v0.7.0 is refused with %q, which the chapter does not show", err)
	}
	// What the chapter says is marked "may still change" is what the
	// list of what the engine has marks.
	list, err := os.ReadFile(filepath.Join("..", "api", "promise.txt"))
	if err != nil {
		t.Fatal(err)
	}
	none := true
	for _, line := range strings.Split(strings.ReplaceAll(string(list), "\r\n", "\n"), "\n") {
		if part, is := strings.CutPrefix(line, "marked "); is {
			none = false
			if words := strings.Fields(part); !strings.Contains(text, "`"+words[len(words)-1]+"`") {
				t.Errorf("the list marks %q, and the chapter does not name it", part)
			}
		}
	}
	if none != strings.Contains(text, "\nNothing is marked today.\n") {
		t.Errorf("the chapter and the list do not agree on whether anything is marked (none: %v)", none)
	}

	// Every thing the chapter promises is a row with its three parts.
	things := rows(marked(t, page, "what 1.0 promises"))
	if len(things) != 15 {
		t.Errorf("the chapter lists %d things 1.0 promises; ADR-0150, item 2, lists 15", len(things))
	}
	for _, row := range things {
		if len(row) != 3 || row[1] == "" || row[2] == "" {
			t.Errorf("the row of %q does not say what is promised and where it is written down", row[0])
		}
	}
}
