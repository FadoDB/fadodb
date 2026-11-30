//go:build duckdb

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MojoHand70/fadodb/postgres"
)

// libfadodb opens a database on Postgres by its address, as fadodb does
// (ADR-0104, item 52): the database is made, written and read through
// the library, its copy is kept in the folder the options name, the
// read-only SQL command reads as the second user, and what was written
// is there when the database is opened again. It needs a Postgres
// server, named in FADODB_POSTGRES as for the module postgres/.
func TestTheLibraryOnPostgres(t *testing.T) {
	address := os.Getenv("FADODB_POSTGRES")
	switch address {
	case "":
		t.Skip("FADODB_POSTGRES names no Postgres server")
	case "must":
		t.Fatal("FADODB_POSTGRES=must, and no address of a Postgres server was given")
	}
	admin, err := postgres.Open(address, "")
	if err != nil {
		t.Fatal(err)
	}
	var mark [5]byte
	if _, err := rand.Read(mark[:]); err != nil {
		t.Fatal(err)
	}
	schema, reader := "fado_l_"+hex.EncodeToString(mark[:]), "fado_lr_"+hex.EncodeToString(mark[:])
	if _, err := admin.Exec(`CREATE ROLE "` + reader + `" LOGIN PASSWORD 'r3ader-s3cret'`); err != nil {
		t.Fatalf("make the reader: %v", err)
	}
	t.Cleanup(func() {
		for _, stmt := range []string{`DROP SCHEMA IF EXISTS "` + schema + `" CASCADE`, `DROP OWNED BY "` + reader + `"`, `DROP ROLE "` + reader + `"`} {
			if _, err := admin.Exec(stmt); err != nil {
				t.Errorf("%s: %v", stmt, err)
			}
		}
		admin.Close()
	})
	u, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	q := u.Query()
	q.Set("schema", schema)
	u.RawQuery = q.Encode()
	db := u.String()
	u.User = url.UserPassword(reader, "r3ader-s3cret")
	q.Del("schema")
	u.RawQuery = q.Encode()
	readerAddress := u.String()
	made := func() int {
		var n int
		if err := admin.QueryRow(`SELECT count(*) FROM information_schema.schemata WHERE schema_name = $1`, schema).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	options := func(folder string) string {
		o, err := json.Marshal(map[string]any{"sql_reader": readerAddress,
			"analytics": map[string]any{"memory": "512MB", "threads": 2, "folder": folder}})
		if err != nil {
			t.Fatal(err)
		}
		return string(o)
	}
	said := ""

	// A folder that is not there is found before anything is made.
	folder := t.TempDir()
	n, refusal := openDatabase(db, options(filepath.Join(folder, "none")), nil)
	if n != 0 {
		closeDatabase(n)
		t.Fatal("opened with a folder that is not there")
	}
	if e := refused(t, refusal); e["path"] != "/analytics/folder" || e["code"] != "bad_value" {
		t.Errorf("a folder that is not there: refused %v", e)
	}
	said += string(refusal)
	if made() != 0 {
		t.Error("a refused opening made the database")
	}

	// fado_open makes the database, as it makes a file.
	n, refusal = openDatabase(db, options(folder), nil)
	if n == 0 {
		t.Fatalf("not opened: %s", refusal)
	}
	define(t, n)
	for _, id := range []string{"FV/1", "FV/2", "FV/3"} {
		done(t, execCommand(n, ann, "create", `{"class": "Invoice", "id": "`+id+`", "values": {"number": "`+id+`"}}`))
	}
	done(t, execCommand(n, bob, "set", `{"class": "Invoice", "id": "FV/2", "values": {"account": "400-01"}}`))
	done(t, execCommand(n, bob, "transition", `{"class": "Invoice", "id": "FV/2", "transition": "book"}`))
	// A question that reads everything.
	flow := done(t, execCommand(n, bob, "flow", `{"class": "Invoice"}`))["flow"].(map[string]any)
	if flow["class"] != "Invoice" {
		t.Errorf("flow answered %v", flow)
	}
	// The read-only SQL command, as the second user of Postgres.
	const analyst = `{"id": "olga", "kind": "person", "system_groups": ["analysts"]}`
	counted := execCommand(n, analyst, "sql", `{"statement": "SELECT count(*) FROM \"Invoice\" WHERE state = ?", "args": ["open"]}`)
	said += string(counted)
	if rows, _ := done(t, counted)["rows"].([]any); len(rows) != 1 || len(rows[0].([]any)) != 1 || rows[0].([]any)[0] != float64(2) {
		t.Errorf("the open invoices, counted in SQL: %s", counted)
	}
	// It may read, and nothing else: Postgres refuses the rest.
	if e := refused(t, execCommand(n, analyst, "sql", `{"statement": "DELETE FROM \"Invoice\""}`)); e["code"] != "not_allowed" {
		t.Errorf("a statement that writes: refused %v, want not_allowed", e)
	}
	if r := closeDatabase(n); r != nil {
		t.Fatalf("close: %s", r)
	}
	// The copy is in the folder, since nothing stands beside a database
	// on Postgres.
	if copies, _ := filepath.Glob(filepath.Join(folder, "*.duckdb")); len(copies) != 1 {
		t.Errorf("the copy in the folder: %v", copies)
	}

	// Opened again, it is the database that was written.
	n, refusal = openDatabase(db, options(folder), nil)
	if n == 0 {
		t.Fatalf("not opened again: %s", refusal)
	}
	got := execCommand(n, bob, "get", `{"class": "Invoice", "id": "FV/2"}`)
	said += string(got)
	if doc, _ := done(t, got)["document"].(map[string]any); doc["state"] != "booked" {
		t.Errorf("the invoice that was booked: %s", got)
	}
	if r := closeDatabase(n); r != nil {
		t.Fatalf("close: %s", r)
	}
	// A password stands in an address between a colon and an @.
	for _, secret := range []string{":" + password + "@", "r3ader-s3cret"} {
		if strings.Contains(said, secret) {
			t.Errorf("the library answered a password:\n%s", said)
		}
	}
}
