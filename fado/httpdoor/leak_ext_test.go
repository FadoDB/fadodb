package httpdoor_test

import (
	"testing"

	"github.com/FadoDB/fadodb/internal/leak"
)

// A test that leaves a database open fails on Windows; this fails it
// here too.
func TestMain(m *testing.M) { leak.Main(m) }
