//go:build duckdb

package main

import (
	"github.com/MojoHand70/fadodb/analytics"
	"github.com/MojoHand70/fadodb/fado"

	// The Postgres store: the full library opens a database on
	// Postgres too, by its address, as the full program does
	// (ADR-0104, item 52). libfadodb-core does not link it.
	_ "github.com/MojoHand70/fadodb/postgres"
)

// libfadodb: the library with DuckDB, which keeps a copy of a
// database's documents beside its file and answers the questions that
// read everything from it, as fadodb serve does (ADR-0089, ADR-0102).
// It is linked to DuckDB's own shared library, which travels beside it,
// with the tag duckdb_use_lib of the Go driver. The copy of a database
// on Postgres, which has nothing beside it, is kept in the folder the
// options name.
func init() {
	engine = func(memory string, threads int, folder string) fado.Analytics {
		return analytics.Engine{Memory: memory, Threads: threads, Folder: folder}
	}
}
