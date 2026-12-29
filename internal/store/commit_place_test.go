package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every commit of the store ends in one place, endTransaction, which
// tells the streams of changes that the log grew (ADR-0058, item 9). A
// commit written beside it would leave the streams asleep until the
// next one. So the statement stands once in the package, in changes.go,
// where endQuietly shares it for the logs that add no event (ADR-0067).
// It stands once more in logwriter.go, where the log's writer commits on
// a connection of its own on Postgres: it writes no event either, which
// TestLog_ItsWriterWritesTheFiveLogsAlone holds it to (ADR-0139).
func TestEveryCommitEndsInOnePlace(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var places []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(text), "\n") {
			if strings.Contains(line, `"COMMIT"`) {
				places = append(places, file+":"+itoa(i+1))
			}
		}
	}
	if len(places) != 2 || !strings.HasPrefix(places[0], "changes.go:") || !strings.HasPrefix(places[1], "logwriter.go:") {
		t.Errorf("a transaction is committed at %v; it is committed in endTransaction, in changes.go, by the log's writer, in logwriter.go, and nowhere else", places)
	}
}
