package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// libfadodb-core opens files only (ADR-0104, item 52): the address of
// a database on Postgres is refused with not_supported, and the
// refusal names the library that takes it. Nothing is asked of the
// server the address names.
func TestTheSmallLibraryOpensNoPostgres(t *testing.T) {
	if engine != nil {
		t.Skip("this build is libfadodb, which opens a database on Postgres")
	}
	n, refusal := openDatabase("postgres://fado@db.example:5432/acme?schema=orders", "", nil)
	if n != 0 {
		closeDatabase(n)
		t.Fatal("libfadodb-core opened a database on Postgres")
	}
	e := refused(t, refusal)
	if e["code"] != "not_supported" || !strings.Contains(e["hint"].(string), "libfadodb, the library that has it") {
		t.Errorf("refused %v, want not_supported and the name of the library that has it", e)
	}
}

// The address of the user the SQL command reads as is an option of a
// database on Postgres: a text, and refused for a file, which needs
// none.
func TestTheReaderIsOfPostgres(t *testing.T) {
	for _, c := range []struct{ options, path, code string }{
		{`{"sql_reader": 5}`, "/sql_reader", "bad_json"},
		{`{"sql_reader": "postgres://reader@db.example:5432/acme"}`, "/sql_reader", "bad_value"},
	} {
		n, refusal := openDatabase(filepath.Join(t.TempDir(), "books.fado"), c.options, nil)
		if n != 0 {
			closeDatabase(n)
			t.Errorf("%s opened a database", c.options)
			continue
		}
		if e := refused(t, refusal); e["path"] != c.path || e["code"] != c.code {
			t.Errorf("%s: refused %v, want %s at %s", c.options, e, c.code, c.path)
		}
	}
}
