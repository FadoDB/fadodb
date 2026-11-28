// Package storetests holds the store's own tests to Postgres (ADR-0104,
// item 8). It has no code of its own: run.sh builds the test program of
// internal/store from this module, with driver.go.txt laid over the
// store's package so that the program links the Postgres driver, runs
// every test against the server FADODB_POSTGRES names, and holds the
// outcome to not-yet.txt.
//
// The import below keeps what that program is built from, the store and
// SQLite's driver with it, in this module's go.sum.
package storetests

import _ "github.com/MojoHand70/fadodb/internal/store"
