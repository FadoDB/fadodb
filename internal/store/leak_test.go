package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/MojoHand70/fadodb/internal/leak"
)

// A test that leaves a database open fails on Windows; this fails it
// here too. And every database a test of this package made has its log
// checked as it closes (ADR-0103): a fault is a write the seal missed,
// or a value the check reads back otherwise than the writer sealed it.
func TestMain(m *testing.M) {
	atClose = checkSealAtClose
	code := leak.Check(m.Run())
	if faults := sealFaultsFound(); len(faults) > 0 && code == 0 {
		fmt.Fprintf(os.Stderr, "FAIL: the log of a database does not match its seal as the database closes:\n  %s\n", strings.Join(faults, "\n  "))
		code = 1
	}
	if afterTests != nil {
		afterTests()
	}
	os.Exit(code)
}

// afterTests, when set, runs once the tests have ended: the tests on
// Postgres drop the schemas they made there (ADR-0104, item 8).
var afterTests func()

// maxCheckedAtClose bounds the log a test's database is checked with as
// it closes: a benchmark's is left alone.
const maxCheckedAtClose = 20000

var sealAtClose struct {
	sync.Mutex
	faults  []string
	altered map[string]bool
}

// alteredOnPurpose says that a test changes the file behind the
// engine's back, and that the check at its close finds faults.
func alteredOnPurpose(path string) {
	sealAtClose.Lock()
	defer sealAtClose.Unlock()
	if sealAtClose.altered == nil {
		sealAtClose.altered = map[string]bool{}
	}
	sealAtClose.altered[opensAs(path)] = true
}

func checkSealAtClose(s *Store) {
	sealAtClose.Lock()
	skip := sealAtClose.altered[s.path]
	sealAtClose.Unlock()
	if skip {
		return
	}
	ctx := context.Background()
	var events int
	if err := s.db.QueryRowContext(ctx, "SELECT count(*) FROM events").Scan(&events); err != nil || events > maxCheckedAtClose {
		return
	}
	check, err := s.checkLog(ctx)
	sealAtClose.Lock()
	defer sealAtClose.Unlock()
	if err != nil {
		sealAtClose.faults = append(sealAtClose.faults, s.path+": "+err.Error())
		return
	}
	for _, f := range check.Faults {
		sealAtClose.faults = append(sealAtClose.faults, fmt.Sprintf("%s: %s %s %s %s v%d (%s %s): %s", s.path, f.What, f.Event, f.Class, f.ID, f.Version, f.Kind, f.Name, f.Message))
	}
}

func sealFaultsFound() []string {
	sealAtClose.Lock()
	defer sealAtClose.Unlock()
	return sealAtClose.faults
}

// onSQLite skips a test of what only SQLite has, its file, its log or
// its settings, when the store's tests run on Postgres (ADR-0104).
func onSQLite(t testing.TB) {
	t.Helper()
	if testPath != nil {
		t.Skip("a test of SQLite's own: its file, its log or its settings")
	}
}

// columnTypes are the columns of a table with the type each was made
// with, in the database's own words: SQLite's TEXT, INTEGER and REAL,
// or Postgres's text, bigint, double precision and boolean.
func columnTypes(t testing.TB, db *sql.DB, table string) []string {
	t.Helper()
	text := "SELECT name, type FROM pragma_table_info(?)"
	if testPath != nil {
		text = "SELECT column_name::text, data_type::text FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name <> 'rowid' ORDER BY ordinal_position"
	}
	rows, err := db.Query(text, table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name, typ string
		if err := rows.Scan(&name, &typ); err != nil {
			t.Fatal(err)
		}
		out = append(out, name+" "+typ)
	}
	return out
}

// viewsLike are the statements that made the views whose names begin
// as given, in the order of the names, in one text.
func viewsLike(t testing.TB, db *sql.DB, begins string) string {
	t.Helper()
	rows, err := db.Query("SELECT sql FROM "+catalogue()+" WHERE type = 'view' AND name LIKE ? ORDER BY name", begins+"%")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var all []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			t.Fatal(err)
		}
		all = append(all, text)
	}
	return strings.Join(all, ";")
}

// catalogue is the table that lists what the database of a test holds:
// SQLite's own, or the engine's on Postgres (ADR-0104, item 21).
func catalogue() string {
	if testPath != nil {
		return backend{postgres: true}.objects()
	}
	return backend{}.objects()
}

// behind opens the database of a test from outside the engine, as a
// tool of the database would, to change it behind the engine's back:
// the file with SQLite's driver, or on Postgres the schema the test's
// path stands for.
func behind(t testing.TB, path string) *sql.DB {
	t.Helper()
	name, address := "sqlite", path
	if testPath != nil {
		name, address = postgresDriver, testPath(path)
	}
	db, err := sql.Open(name, address)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

// opensAs is what a store opened at the path of a test says its path
// is: the path, or on Postgres the address without its password.
func opensAs(path string) string {
	if testPath != nil {
		return backend{postgres: true}.shown(testPath(path))
	}
	return path
}

// layoutMark is a number that changes when a database's layout is written
// to, a table, an index, a view or a trigger made, changed or removed:
// SQLite's own count of that, or on Postgres the marks Postgres keeps
// on what its schema holds.
func layoutMark(t testing.TB, db *sql.DB) int64 {
	t.Helper()
	text := "PRAGMA schema_version"
	if testPath != nil {
		text = "SELECT count(*) + coalesce(sum(c.xmin::text::bigint), 0) FROM pg_class c WHERE c.relnamespace = current_schema()::regnamespace"
	}
	var n int64
	if err := db.QueryRow(text).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
