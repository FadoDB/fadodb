package docgen

import (
	"testing"

	"github.com/FadoDB/fadodb/internal/leak"
)

// The list of what 1.0 promises reads the views from a database of its
// own. A test that leaves a database open fails on Windows; this fails
// it here too.
func TestMain(m *testing.M) { leak.Main(m) }
