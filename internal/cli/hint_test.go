package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// A hint that tells the user what to type next names the program that
// is running: fadodb-core's hints say fadodb-core, and fadodb's say
// fadodb (ADR-0089).
func TestAHintNamesTheProgramThatRuns(t *testing.T) {
	for _, c := range []struct {
		program string
		engine  bool
	}{{"fadodb-core", false}, {"fadodb", true}} {
		t.Run(c.program, func(t *testing.T) {
			if c.engine {
				withEngine(t, &standInEngine{})
			}
			path := filepath.Join(t.TempDir(), "acme.fado")
			// No database there yet: the hint says how to make one.
			_, _, said := tool("check", path)
			if !strings.Contains(said, "make one with: "+c.program+" init "+path) {
				t.Errorf("the hint of a missing database:\n%s", said)
			}
			// A database made: the hint says what comes next.
			code, _, said := tool("init", path)
			if code != 0 {
				t.Fatalf("init: %d\n%s", code, said)
			}
			for _, want := range []string{
				"  " + c.program + " user add olga ",
				"  " + c.program + " key new olga ",
				"  " + c.program + " serve " + path,
			} {
				if !strings.Contains(said, want) {
					t.Errorf("the hint of init has no %q:\n%s", want, said)
				}
			}
		})
	}
}
