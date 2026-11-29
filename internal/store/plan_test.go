package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

// asker is a database or one connection of it, as a test asks it how a
// statement is run.
type asker interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

// planOf says how the database runs a statement, one step to a line, in
// the words SQLite has for it:
//
//	SEARCH doc_Invoice USING INDEX doc_Invoice_order (order=?)
//	SCAN doc_Invoice
//	SCAN doc_Invoice USING INDEX doc_Invoice_state
//	USE TEMP B-TREE FOR ORDER BY
//
// A SEARCH finds its rows through an index, a SCAN reads every row,
// through an index or not, and a TEMP B-TREE is a sort. On SQLite the
// lines are those of EXPLAIN QUERY PLAN. On Postgres they are made from
// Postgres's own plan (ADR-0104, item 31).
//
// Postgres chooses by what a way costs, and the table of a test has a
// handful of rows: reading all of them is then the cheapest way,
// whatever index there is. So Postgres is asked with reading every row
// made dear. What a test holds on Postgres is therefore that an index
// can serve the statement, which is what decides it at the size where
// it matters; SQLite's lines say what it does.
func planOf(t testing.TB, db asker, text string, args ...any) string {
	t.Helper()
	return planWith(t, db, "SET LOCAL enable_seqscan = off", text, args...)
}

// planInOrderOf is planOf for a test that holds that nothing is sorted:
// an index gives the rows in the order asked for. A handful of rows
// Postgres would rather sort, so sorting is made dear too, and the way
// that reads an index for its marks and then sorts.
func planInOrderOf(t testing.TB, db asker, text string, args ...any) string {
	t.Helper()
	return planWith(t, db, "SET LOCAL enable_seqscan = off; SET LOCAL enable_sort = off; SET LOCAL enable_bitmapscan = off", text, args...)
}

func planWith(t testing.TB, db asker, dear, text string, args ...any) string {
	t.Helper()
	ctx := context.Background()
	if testPath == nil {
		rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+text, args...)
		if err != nil {
			t.Fatalf("how SQLite runs %s: %v", text, err)
		}
		defer rows.Close()
		var how strings.Builder
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			how.WriteString(detail + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return how.String()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, dear); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := tx.QueryRowContext(ctx, "EXPLAIN (FORMAT JSON) "+text, args...).Scan(&raw); err != nil {
		t.Fatalf("how Postgres runs %s: %v", text, err)
	}
	var plans []struct {
		Plan postgresStep `json:"Plan"`
	}
	if err := json.Unmarshal([]byte(raw), &plans); err != nil {
		t.Fatalf("Postgres's plan: %v\n%s", err, raw)
	}
	var how strings.Builder
	for _, p := range plans {
		p.Plan.say(&how, "")
	}
	return how.String()
}

// postgresStep is one step of a plan as Postgres says it.
type postgresStep struct {
	Kind     string         `json:"Node Type"`
	Table    string         `json:"Relation Name"`
	Index    string         `json:"Index Name"`
	Cond     string         `json:"Index Cond"`
	Children []postgresStep `json:"Plans"`
}

// compared finds what an index is asked by: a column and how it is
// compared.
var compared = regexp.MustCompile(`\(?"?([A-Za-z_][A-Za-z0-9_]*)"?(?:\)::[a-z ]+)? (=|<>|<=|>=|<|>) `)

// say writes the step and those under it in SQLite's words. A step
// that reads rows marked by an index under it has that index's table.
func (p postgresStep) say(how *strings.Builder, table string) {
	if p.Table != "" {
		table = p.Table
	}
	switch p.Kind {
	case "Seq Scan":
		how.WriteString("SCAN " + table + "\n")
	case "Index Scan", "Index Only Scan", "Bitmap Index Scan":
		if p.Cond == "" {
			how.WriteString("SCAN " + table + " USING INDEX " + p.Index + "\n")
			break
		}
		var by []string
		for _, m := range compared.FindAllStringSubmatch(p.Cond, -1) {
			by = append(by, m[1]+m[2]+"?")
		}
		how.WriteString("SEARCH " + table + " USING INDEX " + p.Index + " (" + strings.Join(by, " AND ") + ")\n")
	case "Sort", "Incremental Sort":
		how.WriteString("USE TEMP B-TREE FOR ORDER BY\n")
	}
	for _, c := range p.Children {
		c.say(how, table)
	}
}
