package store

import (
	"path/filepath"
	"testing"
)

// A database is made a sandbox when it is made, of one database, for
// good (ADR-0110): the metadata keeps the name from the making, every
// opening reads it, and no opening changes it, gives it to a database
// made without, or takes it away.
func TestASandboxIsOneForGood(t *testing.T) {
	dir := t.TempDir()
	manual := Options{Outbox: OutboxOptions{Manual: true}}
	opened := func(path string, o Options) (*Store, error) {
		t.Helper()
		o.Outbox.Manual = true
		return Open(path, o)
	}
	sandbox := filepath.Join(dir, "acme-sandbox.fado")
	s, err := opened(sandbox, Options{SandboxOf: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.SandboxOf(); got != "acme" {
		t.Errorf("made as a sandbox of acme, it says %q", got)
	}
	s.Close()
	for _, o := range []Options{manual, {SandboxOf: "acme"}} {
		s, err := opened(sandbox, o)
		if err != nil {
			t.Fatalf("opened again with %q: %v", o.SandboxOf, err)
		}
		if got := s.SandboxOf(); got != "acme" {
			t.Errorf("opened again with %q, it says %q", o.SandboxOf, got)
		}
		s.Close()
	}
	if _, err := opened(sandbox, Options{SandboxOf: "globex"}); codeOf(err) != CodeBadValue {
		t.Errorf("a sandbox of acme opened as one of globex: %v", err)
	}

	acme := filepath.Join(dir, "acme.fado")
	s, err = opened(acme, manual)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.SandboxOf(); got != "" {
		t.Errorf("a database made as none says it is a sandbox of %q", got)
	}
	s.Close()
	if _, err := opened(acme, Options{SandboxOf: "acme"}); codeOf(err) != CodeBadValue {
		t.Errorf("a database made as none opened as a sandbox: %v", err)
	}
	if s, err = opened(acme, manual); err != nil || s.SandboxOf() != "" {
		t.Errorf("after the refusal: %v", err)
	}
	if s != nil {
		s.Close()
	}

	for _, bad := range []string{" acme", "acme\n", string(make([]byte, 201))} {
		path := filepath.Join(dir, "bad.fado")
		if _, err := opened(path, Options{SandboxOf: bad}); codeOf(err) != CodeBadValue {
			t.Errorf("a sandbox of %q: %v", bad, err)
		}
		if there, err := Exists(path); err != nil || there {
			t.Errorf("a refused sandbox of %q left a database: %v %v", bad, there, err)
		}
	}
}
