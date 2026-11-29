// Package postgres is FadoDB's way to Postgres (ADR-0035, Phase 10): the
// driver the engine's statements reach a Postgres database through. It
// is a module of its own, so that the driver, pgx, and what it brings
// stay out of the core, which is the standard library and SQLite
// (ADR-0002).
//
// The engine writes a parameter as ? or as @name, as it does for its
// other databases. Postgres takes $1, $2 and so on, and wants every
// one it is given used. Open gives a database/sql handle whose
// statements are spelled Postgres's way on their way out: each ? and
// each @name becomes the next $n, a name written twice is one
// parameter, the arguments are put in that order, and a named argument
// the statement does not use is left out.
//
// The store reaches Postgres through the same handle. Its statements
// are written as SQLite reads them, so three words are spelled for
// Postgres too, a ?3 and a :name are parameters, a whole number is
// handed over as whatever its column is, and a truth comes back as 1
// or 0 (ADR-0104, items 25 and 26). The driver is registered with
// database/sql as DriverName; the engine opens a database whose
// address is a postgres:// URL through it, in a program that imports
// this package. The address's parameter schema names the schema of the
// Postgres database that the FadoDB database is.
//
// The read-only SQL endpoint has a driver of its own, ReaderDriverName
// (ADR-0104, items 33 to 40). It connects as a second user of
// Postgres, the reader, that may read the views and nothing else, and
// its connections can only ask: one statement that answers rows, in a
// transaction that reads only and is rolled back. A caller's statement
// is Postgres's SQL as it stands; only its ? are spelled. A reader
// that may do more than read is refused when it connects.
//
// The formulas' dialect for Postgres is formula.Postgres, in the core,
// which imports no driver. This module runs the conformance suite and
// the property test of the formula language, and the store's own tests
// (storetests), against a server of Postgres 17 or later. They need
// one: FADODB_POSTGRES gives its address, as
// postgres://user:password@host:port/database. Without it the tests
// that need a server are skipped; with the value "must" they fail,
// which is how GitHub's checks make sure they ran.
package postgres
