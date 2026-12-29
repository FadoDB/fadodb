package cli

import (
	"os"
	"testing"

	"github.com/FadoDB/fadodb/internal/leak"
)

// A test that leaves a database open fails on Windows; this fails it
// here too. A server a test runs starts this very program for each of
// its sandboxes (ADR-0137), which then serves one and runs no test.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == sandboxProgram {
		os.Exit(runSandboxProgram(os.Stdin, os.Stdout, os.Stderr))
	}
	leak.Main(m)
}
