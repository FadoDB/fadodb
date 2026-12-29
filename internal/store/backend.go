package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/query"
)

// The database under the store (ADR-0104). The store is one body of
// code for SQLite and for Postgres; what differs between the two is
// asked here, and nowhere else. SQLite answers as the store always
// wrote it.

// postgresDriver is the name the Postgres driver registers itself
// under with database/sql. It lives in the module postgres/, so that
// the core links no driver but SQLite's (ADR-0002): a program that
// opens a Postgres database imports that module.
const postgresDriver = "fadodb-postgres"

// backend says which database is under a store.
type backend struct {
	postgres bool
}

// backendOf reads the database from its address: a postgres:// or
// postgresql:// URL is Postgres, anything else the path of an SQLite
// file.
func backendOf(path string) backend {
	return backend{postgres: strings.HasPrefix(path, "postgres://") || strings.HasPrefix(path, "postgresql://")}
}

// hasPostgres reports whether the program links the Postgres driver,
// and with it the formulas' dialect for Postgres, which the module
// postgres/ hands over as it is imported.
func hasPostgres() bool {
	if formula.HandedPostgres() == nil {
		return false
	}
	for _, d := range sql.Drivers() {
		if d == postgresDriver {
			return true
		}
	}
	return false
}

// writerWait is how long a write on Postgres waits for the write of
// another program before it gives up, as a write on SQLite waits for
// the file (busy_timeout).
var writerWait = 5 * time.Second

// postgresWriter makes the tables the writers of a database on Postgres
// are kept by, the one of the documents and the one of the logs beside
// it (ADR-0139, item 5). They hold nothing: they are there to be locked.
const postgresWriter = `CREATE TABLE IF NOT EXISTS fado_writer (); CREATE TABLE IF NOT EXISTS fado_log_writer ()`

// Exists says whether there is a database at the path: the file of one
// on SQLite, or on Postgres a schema that holds the engine's tables.
// A database is made by init and by nothing else (ADR-0059, item 1),
// so a program asks before it opens one, and asking makes nothing. For
// a database on Postgres that cannot be asked, the error says why.
func Exists(path string) (bool, error) {
	be := backendOf(path)
	if !be.postgres {
		info, err := os.Stat(path)
		return err == nil && !info.IsDir(), nil
	}
	if !hasPostgres() {
		return false, noPostgres()
	}
	u, err := url.Parse(path)
	if err != nil {
		return false, errf(CodeBadValue, "", "the address of the database is no URL")
	}
	q := u.Query()
	q.Set("fadodb_look", "1")
	u.RawQuery = q.Encode()
	db, err := sql.Open(postgresDriver, u.String())
	if err != nil {
		return false, storageErr("open "+be.shown(path), err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var there bool
	if err := db.QueryRowContext(ctx, "SELECT to_regclass('metadata') IS NOT NULL").Scan(&there); err != nil {
		return false, storageErr("ask "+be.shown(path), err)
	}
	return there, nil
}

// Shown is the path of a database as it may be shown: the path of a
// file, or the address of a database on Postgres without its password.
func Shown(path string) string { return backendOf(path).shown(path) }

// OnPostgres says whether the path is the address of a database on
// Postgres, and not the path of a file.
func OnPostgres(path string) bool { return backendOf(path).postgres }

// noPostgres is the refusal of a Postgres address by a program that
// links no Postgres driver.
func noPostgres() *Error {
	return hintf(CodeNotSupported, "", "this program has no Postgres store", "use fadodb, the program that has it, or libfadodb, the library that has it; fadodb-core and libfadodb-core open SQLite files only. A program in Go imports github.com/FadoDB/fadodb/postgres")
}

// begin spells the start of a write.
//
// SQLite lets one program write to a file at a time, and IMMEDIATE
// takes that turn as the transaction begins. Postgres lets any number
// write at once. The store reads a document and then writes it, and
// counts on nobody writing between the two, so on Postgres a write
// begins by taking a lock that two transactions cannot have at once
// (ADR-0104, item 45): on a table of the engine's own, fado_writer,
// which the reader of the SQL endpoint has no right to lock. It goes
// with the transaction, however that ends, and costs no trip of its
// own: it travels with the BEGIN. A write that does not get it within
// writerWait is refused, as SQLite refuses one that waited that long
// for the file.
func (b backend) begin(stmt string) string {
	if !b.postgres {
		return stmt
	}
	return lockTable("BEGIN; ", "fado_writer")
}

// beginLog spells the start of a save of the log's writer on Postgres,
// which takes a lock of its own and not the one of the documents
// (ADR-0139, item 5).
func (b backend) beginLog() string { return lockTable("BEGIN; ", "fado_log_writer") }

// lockLog takes the lock of the log's writer inside a transaction.
func (b backend) lockLog() string { return lockTable("", "fado_log_writer") }

// lockTable takes a lock that two transactions cannot have at once, and
// waits for it as long as writerWait. What comes before it is joined
// here and not by the caller, so that a write makes one text.
func lockTable(before, name string) string {
	return before + "SET LOCAL lock_timeout = " + strconv.FormatInt(writerWait.Milliseconds(), 10) +
		"; LOCK TABLE " + name + " IN EXCLUSIVE MODE; SET LOCAL lock_timeout TO DEFAULT"
}

// sqlType is the type of a column that holds values of the kind.
// SQLite: a date as INTEGER days and a datetime as INTEGER seconds
// (ADR-0023), an exact value as its INTEGER mantissa (ADR-0022), a bool
// as 0 or 1. Postgres: the types its formulas compute with
// (formula.Postgres), so that a filter reads a column as it is and an
// index serves it.
func (b backend) sqlType(k formula.Kind) string {
	if !b.postgres {
		return sqlType(k)
	}
	switch k {
	case formula.KindNumber, formula.KindDate, formula.KindDateTime:
		return "DOUBLE PRECISION"
	case formula.KindDecimal, formula.KindMoney:
		return "BIGINT"
	case formula.KindBool:
		return "BOOLEAN"
	}
	return postgresText
}

// postgresText is a text column on Postgres: ordered by its code
// points, as SQLite orders a text and as the VM compares one, whatever
// the database was created with (ADR-0104, item 14). An index on it is
// in that order too, and serves a comparison that says so.
const postgresText = `TEXT COLLATE "C"`

// ddl spells a statement that makes one of the engine's own tables or
// indexes, written for SQLite, for the database under the store.
func (b backend) ddl(stmt string) string {
	if !b.postgres {
		return stmt
	}
	var out strings.Builder
	// SQLite numbers the rows of every table, and the store reads some
	// tables in that order, the log first of all. On Postgres those
	// tables count their rows themselves, in a column of that name.
	const create = "CREATE TABLE IF NOT EXISTS "
	if strings.HasPrefix(stmt, create) {
		rest := stmt[len(create):]
		if open := strings.IndexByte(rest, '('); open > 0 && rowidTables[strings.TrimSpace(rest[:open])] {
			name := strings.TrimSpace(rest[:open])
			out.WriteString(create + name + " (rowid BIGINT GENERATED ALWAYS AS IDENTITY, ")
			stmt = rest[open+1:]
		}
	}
	for i := 0; i < len(stmt); {
		c := stmt[i]
		if c == '\'' || c == '"' {
			j := i + 1
			for j < len(stmt) && stmt[j] != c {
				j++
			}
			out.WriteString(stmt[i:min(j+1, len(stmt))])
			i = j + 1
			continue
		}
		if !isWordByte(c) {
			out.WriteByte(c)
			i++
			continue
		}
		j := i
		for j < len(stmt) && isWordByte(stmt[j]) {
			j++
		}
		word := stmt[i:j]
		switch word {
		case "INTEGER":
			// SQLite's key that counts by itself.
			// SQLite's key that counts by itself: an INTEGER PRIMARY KEY
			// is the number of the row, given when the statement gives
			// none.
			switch rest := stmt[j:]; {
			case strings.HasPrefix(rest, " PRIMARY KEY AUTOINCREMENT"):
				out.WriteString("BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY")
				j += len(" PRIMARY KEY AUTOINCREMENT")
			case strings.HasPrefix(rest, " PRIMARY KEY"):
				out.WriteString("BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY")
				j += len(" PRIMARY KEY")
			default:
				out.WriteString("BIGINT")
			}
		case "TEXT":
			// A text is ordered by its code points, unless the column
			// says how itself.
			if own := stmt[j:]; strings.Contains(own[:columnEnd(own)], "COLLATE") {
				out.WriteString(word)
			} else {
				out.WriteString(postgresText)
			}
		case "REAL":
			out.WriteString("DOUBLE PRECISION")
		case "BLOB":
			out.WriteString("BYTEA")
		case "NOCASE":
			out.WriteString(`"fado_nocase"`)
		default:
			out.WriteString(word)
		}
		i = j
	}
	return out.String()
}

// columnEnd is where the declaration of a column ends in what follows
// its type: at the comma or the bracket that closes it.
func columnEnd(rest string) int {
	depth := 0
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return i
			}
			depth--
		case ',':
			if depth == 0 {
				return i
			}
		}
	}
	return len(rest)
}

func isWordByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// postgresSetup is what a Postgres schema needs before the engine's
// tables: the collation of names, which compares without regard to
// case as SQLite's NOCASE does.
var postgresSetup = []string{
	`CREATE COLLATION IF NOT EXISTS "fado_nocase" (provider = icu, locale = 'und-u-ks-level2', deterministic = false)`,
	postgresObjects,
	// The columns of a table, by the name the store asks SQLite for
	// them; the column that counts the rows is not one of them, as
	// SQLite's number of a row is not.
	`CREATE OR REPLACE FUNCTION pragma_table_info(tbl text) RETURNS TABLE(name text) LANGUAGE sql STABLE AS $fado$ ` +
		`SELECT column_name::text FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = tbl AND column_name <> 'rowid' ORDER BY ordinal_position $fado$`,
}

// postgresEngineTriggers are the triggers of the engine's own tables as
// Postgres wants them: a function, and the trigger that calls it.
var postgresEngineTriggers = []string{
	// The token of a table's rows is the change (ADR-0094).
	`CREATE OR REPLACE FUNCTION fado_table_changes_token() RETURNS trigger LANGUAGE plpgsql AS $fado$ BEGIN ` +
		`INSERT INTO metadata (key, value) VALUES ('` + rowsKey + `' || NEW.table_key, NEW.event_id) ON CONFLICT (key) DO UPDATE SET value = excluded.value; RETURN NULL; END $fado$`,
	`CREATE OR REPLACE TRIGGER fado_table_changes_token AFTER INSERT ON fado_table_changes FOR EACH ROW EXECUTE FUNCTION fado_table_changes_token()`,
}

// rowidTables are the engine's tables the store reads in the order
// their rows were written.
var rowidTables = map[string]bool{
	"events": true, "classes": true, "schemas": true, "tables_registry": true, "actions": true,
	"inlets": true, "words": true, "apps": true, "fado_passkeys": true,
}

// postgresEngineIndexes are the indexes Postgres needs where SQLite
// reads a table by the numbers of its rows, which cost it nothing.
var postgresEngineIndexes = []string{
	`CREATE UNIQUE INDEX IF NOT EXISTS events_rowid ON events (rowid)`,
}

// jsonText reads the text at a key of a JSON object kept as text.
func (b backend) jsonText(expr, key string) string {
	if b.postgres {
		return "(" + expr + "::jsonb ->> " + lit(key) + ")"
	}
	return "json_extract(" + expr + ", " + lit("$."+key) + ")"
}

// jsonEach is the table of the values of a JSON array kept as text,
// each as text in the column value, under the alias.
func (b backend) jsonEach(expr, alias string) string {
	if b.postgres {
		return "jsonb_array_elements_text(" + expr + "::jsonb) AS " + alias + "(value)"
	}
	return "json_each(" + expr + ") AS " + alias
}

// objects is the table that lists what the database holds, tables,
// indexes, views and triggers, each with the statement that made it.
// SQLite keeps it itself. On Postgres the engine keeps one of its own,
// fado_objects, written by makes with every statement that makes or
// removes a thing, in the same transaction: Postgres gives back a
// statement in other words than it was given, and the store asks
// whether a thing is as it should be by comparing the two.
func (b backend) objects() string {
	if b.postgres {
		return "fado_objects"
	}
	return "sqlite_master"
}

// postgresObjects makes fado_objects.
const postgresObjects = `CREATE TABLE IF NOT EXISTS fado_objects (type TEXT COLLATE "C" NOT NULL, name TEXT COLLATE "C" NOT NULL, tbl_name TEXT COLLATE "C" NOT NULL, sql TEXT COLLATE "C", PRIMARY KEY (type, name))`

// makes runs a statement that makes, changes or removes a table, an
// index, a view or a trigger. Every such statement of the store goes
// through here. For SQLite it is run as it is written.
func (s *Store) makes(ctx context.Context, on execer, stmt string) error {
	if !s.be.postgres {
		_, err := on.ExecContext(ctx, stmt)
		return err
	}
	for _, text := range s.be.made(stmt) {
		if _, err := on.ExecContext(ctx, text.sql, text.args...); err != nil {
			return err
		}
	}
	// A view is the reader's to read from the moment it is there.
	return s.letRead(ctx, on, stmt)
}

// madeStatement is one statement with its values.
type madeStatement struct {
	sql  string
	args []any
}

// made spells a statement of SQLite that makes or removes a thing for
// Postgres, with the row of fado_objects that goes with it.
func (b backend) made(stmt string) []madeStatement {
	if !b.postgres {
		return []madeStatement{{sql: stmt}}
	}
	words := strings.Fields(stmt)
	if len(words) < 3 {
		return []madeStatement{{sql: b.ddl(stmt)}}
	}
	verb, what := strings.ToUpper(words[0]), strings.ToUpper(words[1])
	if what == "UNIQUE" || what == "TEMP" {
		what = strings.ToUpper(words[2])
		words = append(words[:1], words[2:]...)
	}
	rest := words[2:]
	for len(rest) > 0 && (strings.EqualFold(rest[0], "IF") || strings.EqualFold(rest[0], "NOT") || strings.EqualFold(rest[0], "EXISTS")) {
		rest = rest[1:]
	}
	if len(rest) == 0 {
		return []madeStatement{{sql: b.ddl(stmt)}}
	}
	name := objectName(rest[0])
	kind := strings.ToLower(what)
	if kind == "function" || kind == "or" {
		// The function of a trigger: its trigger is what is listed.
		return []madeStatement{{sql: stmt}}
	}
	if verb == "DROP" && kind == "trigger" {
		// A trigger goes with its function, which has its name.
		return []madeStatement{
			{sql: "DROP FUNCTION IF EXISTS " + quote(name) + "() CASCADE"},
			{sql: "DELETE FROM fado_objects WHERE type = ? AND name = ?", args: []any{kind, name}},
		}
	}
	if verb == "CREATE" && kind == "trigger" {
		// Written for Postgres by its maker; nothing to spell again.
		on := name
		for i, w := range rest {
			if strings.EqualFold(w, "ON") && i+1 < len(rest) {
				on = objectName(rest[i+1])
				break
			}
		}
		return []madeStatement{
			{sql: stmt},
			{sql: "INSERT INTO fado_objects (type, name, tbl_name, sql) VALUES (?, ?, ?, ?) ON CONFLICT (type, name) DO UPDATE SET tbl_name = excluded.tbl_name, sql = excluded.sql", args: []any{kind, name, on, stmt}},
		}
	}
	switch verb {
	case "CREATE":
		on := name
		if kind == "index" || kind == "trigger" {
			for i, w := range rest {
				if strings.EqualFold(w, "ON") && i+1 < len(rest) {
					on = objectName(rest[i+1])
					break
				}
			}
		}
		return []madeStatement{
			{sql: b.ddl(stmt)},
			{sql: "INSERT INTO fado_objects (type, name, tbl_name, sql) VALUES (?, ?, ?, ?) ON CONFLICT (type, name) DO UPDATE SET tbl_name = excluded.tbl_name, sql = excluded.sql", args: []any{kind, name, on, stmt}},
		}
	case "DROP":
		drop := b.ddl(stmt)
		switch kind {
		case "table":
			// What stood on the table goes with it, its indexes and its
			// triggers, as SQLite takes them off its own list.
			return []madeStatement{
				{sql: drop},
				{sql: "DELETE FROM fado_objects WHERE (type = ? AND name = ?) OR (tbl_name = ? AND type IN ('index', 'trigger'))", args: []any{kind, name, name}},
			}
		case "index":
			// Postgres removes an index with the column it is on; SQLite
			// wants it removed first. So one that is gone already is no
			// fault here.
			if !strings.Contains(strings.ToUpper(drop), "IF EXISTS") {
				drop = "DROP INDEX IF EXISTS " + quote(name)
			}
		}
		return []madeStatement{
			{sql: drop},
			{sql: "DELETE FROM fado_objects WHERE type = ? AND name = ?", args: []any{kind, name}},
		}
	}
	return []madeStatement{{sql: b.ddl(stmt)}}
}

// objectName is the name a statement gives a thing: without its quotes,
// and without what follows it.
func objectName(word string) string {
	if strings.HasPrefix(word, `"`) {
		if end := strings.Index(word[1:], `"`); end >= 0 {
			return word[1 : 1+end]
		}
	}
	if cut := strings.IndexAny(word, "(;"); cut >= 0 {
		word = word[:cut]
	}
	return word
}

// columnDDL declares the columns of the variables or of the columns of
// a table, each with the type of its kind.
func (b backend) columnDDL(cols []model.Column) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		parts[i] = quote(c.Name) + " " + b.sqlType(c.Type.Kind)
	}
	return strings.Join(parts, ", ")
}

// rowidDDL declares, last in a table the store reads in the order its
// rows were written, the column that counts them on Postgres; SQLite
// numbers the rows of every table itself.
func (b backend) rowidDDL() string {
	if b.postgres {
		return ", rowid BIGINT GENERATED ALWAYS AS IDENTITY"
	}
	return ""
}

// own names a column of the row a statement that inserts or updates
// finds in the table, where the statement also has the row it brings.
func (b backend) own(table, column string) string {
	if b.postgres {
		return quote(table) + "." + quote(column)
	}
	return quote(column)
}

// dialect is how a formula is spelled for the database (ADR-0019,
// ADR-0104).
func (b backend) dialect() formula.Dialect {
	if b.postgres {
		return formula.HandedPostgres()
	}
	return formula.NewSQLite()
}

// dialectUnder is the dialect under the limits of a database. It is
// asked for in one step: a dialect made and then put under limits is
// put into an interface twice, an allocation the benchmark gate counts.
func (b backend) dialectUnder(l formula.Limits) formula.Dialect {
	if b.postgres {
		return formula.HandedPostgres().WithLimits(l)
	}
	return formula.NewSQLite().WithLimits(l)
}

// trueSQL is a condition that always holds, as the database spells it.
func (b backend) trueSQL() string {
	if b.postgres {
		return "TRUE"
	}
	return "1"
}

// joinedInOrder is the texts of the rows of a group as one text, with
// the separator between them, in the order given.
func (b backend) joinedInOrder(text, separator, order string) string {
	if b.postgres {
		return "string_agg(" + text + ", " + lit(separator) + " ORDER BY " + order + ")"
	}
	return "group_concat(" + text + ", " + lit(separator) + " ORDER BY " + order + ")"
}

// falseSQL is a condition that never holds, as the database spells it.
func (b backend) falseSQL() string {
	if b.postgres {
		return "FALSE"
	}
	return "0"
}

// contextArgs binds what the context functions of a statement read.
func (b backend) contextArgs(ctx *formula.Context) []any {
	if b.postgres {
		return formula.HandedPostgres().ContextArgs(ownContext(ctx))
	}
	return formula.NewSQLite().ContextArgs(ctx)
}

// ownContext is a copy of a context for Postgres's dialect, which is
// reached through an interface: handed the caller's own, the caller's
// would have to live on the heap on SQLite too, an allocation in a
// lookup inside a commit that the benchmark gate counts.
func ownContext(ctx *formula.Context) *formula.Context {
	if ctx == nil {
		return nil
	}
	c := *ctx
	return &c
}

// contextArgsFor binds, of what the context functions read, what a
// statement uses, by name. SQLite is given no more than that, which
// keeps a lookup inside a commit free of the cost of the rest; the
// driver of Postgres leaves out what a statement does not use.
func (b backend) contextArgsFor(ctx *formula.Context, names []string, dst []any) []any {
	if b.postgres {
		return append(dst, formula.HandedPostgres().ContextArgs(ownContext(ctx))...)
	}
	return formula.NewSQLite().ContextArgsFor(ctx, names, dst)
}

// compile, compileOn and compileTable compile a filter for the database
// under the store.
func (b backend) compile(f query.Filter, cls *model.Class, sources formula.Sources, p query.Principal) (*query.Plan, error) {
	return b.compileOn(f, nil, cls, sources, p)
}

func (b backend) compileOn(f query.Filter, on *query.On, cls *model.Class, sources formula.Sources, p query.Principal) (*query.Plan, error) {
	if b.postgres {
		return query.CompileFor(formula.HandedPostgres(), f, on, cls, sources, p)
	}
	return query.CompileOn(f, on, cls, sources, p)
}

func (b backend) compileTable(f query.TableFilter, on *query.On, src *formula.Source, sources formula.Sources) (*query.Plan, error) {
	if b.postgres {
		return query.CompileTableFor(formula.HandedPostgres(), f, on, src, sources)
	}
	return query.CompileTable(f, on, src, sources)
}

func (s *Store) compile(f query.Filter, cls *model.Class, sources formula.Sources, p query.Principal) (*query.Plan, error) {
	return s.be.compile(f, cls, sources, p)
}

func (s *Store) compileOn(f query.Filter, on *query.On, cls *model.Class, sources formula.Sources, p query.Principal) (*query.Plan, error) {
	return s.be.compileOn(f, on, cls, sources, p)
}

func (s *Store) compileTable(f query.TableFilter, on *query.On, src *formula.Source, sources formula.Sources) (*query.Plan, error) {
	return s.be.compileTable(f, on, src, sources)
}

// shown is the address of a database as the engine says it, in a
// message, in a page or to a caller who asks: a Postgres address
// without its password.
func (b backend) shown(path string) string {
	if !b.postgres {
		return path
	}
	u, err := url.Parse(path)
	if err != nil {
		return "postgres://"
	}
	if u.User != nil {
		u.User = url.User(u.User.Username())
	}
	return u.String()
}

// functionsKey, in metadata, says which functions of the engine the
// schema holds: a mark of the statements that made them.
const functionsKey = "postgres_functions"

// keepFunctions makes the engine's functions in the schema of a
// Postgres database (ADR-0104): what SQLite has from the program
// itself, the functions a formula's SQL calls, Postgres has as
// functions of the schema. They are made when the schema has none, or
// those of another engine, in one trip; a database that has this
// engine's is not written to.
func (b backend) keepFunctions(ctx context.Context, w *sql.Conn) error {
	text := strings.Join(formula.HandedPostgres().Setup(), ";\n")
	sum := sha256.Sum256([]byte(text))
	want := hex.EncodeToString(sum[:12])
	var have string
	switch err := w.QueryRowContext(ctx, "SELECT value FROM metadata WHERE key = ?", functionsKey).Scan(&have); {
	case err == nil && have == want:
		return nil
	case err != nil && err != sql.ErrNoRows:
		return storageErr("read the metadata", err)
	}
	if _, err := w.ExecContext(ctx, text); err != nil {
		return storageErr("make the engine's functions", err)
	}
	if _, err := w.ExecContext(ctx, "INSERT INTO metadata (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", functionsKey, want); err != nil {
		return storageErr("write the metadata", err)
	}
	return nil
}

// given is a row of the values a statement is handed, each under a
// name, for the statement to read: pairs of a type and a name. SQLite
// takes a value as it comes; Postgres is told the type of each, since
// a value handed over by itself has none.
func (b backend) given(typesAndNames ...string) string {
	var cols []string
	for i := 0; i+1 < len(typesAndNames); i += 2 {
		if b.postgres {
			cols = append(cols, "CAST(? AS "+typesAndNames[i]+") AS "+typesAndNames[i+1])
		} else {
			cols = append(cols, "? AS "+typesAndNames[i+1])
		}
	}
	if b.postgres {
		return "(SELECT " + strings.Join(cols, ", ") + ") AS given"
	}
	return "(SELECT " + strings.Join(cols, ", ") + ")"
}

// unindexed tells SQLite to read a table from end to end and by no
// index, where the store pages through it by the numbers of its rows.
// Postgres chooses by the numbers it keeps of the data, and has the
// index on the row numbers for it.
func (b backend) unindexed() string {
	if b.postgres {
		return ""
	}
	return " NOT INDEXED"
}

// unordered names a column in an ORDER BY so that SQLite's planner
// does not walk the column's index to save the sort, where the filter
// is what should choose the index: a plus before the name. Postgres
// chooses by the numbers it keeps of the data.
func (b backend) unordered(column string) string {
	if b.postgres {
		return column
	}
	return "+" + column
}

// replaceInto spells a statement that writes a row, in place of the
// row of the same key when there is one: the table, the columns of
// its key, then every column in the order of the values.
func (b backend) replaceInto(table string, key []string, cols ...string) string {
	if !b.postgres {
		return "INSERT OR REPLACE INTO " + table + " (" + strings.Join(cols, ", ") + ") VALUES (" + marks(len(cols)) + ")"
	}
	isKey := map[string]bool{}
	for _, k := range key {
		isKey[k] = true
	}
	var sets []string
	for _, c := range cols {
		if !isKey[c] {
			sets = append(sets, c+" = excluded."+c)
		}
	}
	then := " DO NOTHING"
	if len(sets) > 0 {
		then = " DO UPDATE SET " + strings.Join(sets, ", ")
	}
	return "INSERT INTO " + table + " (" + strings.Join(cols, ", ") + ") VALUES (" + marks(len(cols)) + ") ON CONFLICT (" + strings.Join(key, ", ") + ")" + then
}

// temp is the schema of the tables a connection makes for itself and
// that go with it.
func (b backend) temp() string {
	if b.postgres {
		return "pg_temp"
	}
	return "temp"
}

// joinFirst joins a table to what stands before it, which the
// statement reads first. SQLite is held to that order by CROSS JOIN;
// Postgres has no ON after CROSS JOIN, and orders its joins itself.
func (b backend) joinFirst() string {
	if b.postgres {
		return " JOIN "
	}
	return " CROSS JOIN "
}
