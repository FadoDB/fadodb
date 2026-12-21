package cli

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/agent"
)

// A long piece of work, measured (ADR-0130, "to be tried before it is
// claimed"): the turns are written whole at each step, so what one
// errand costs in the size of the database grows with its length. The
// test runs one errand of FADODB_AGENT_LONG steps and says how long a
// step takes beside the model's own time, and how large the database's
// file is once the server has stopped and written everything into it.
// With FADODB_AGENT_LONG_READS set, each step reads the class, an
// answer of a few thousand signs, in place of a count of a few. It is
// no gate: it runs only when the variable is set, and FADODB_BENCH_DIR
// names a directory on a disk to keep the database in.
func TestALongPieceOfWorkMeasured(t *testing.T) {
	steps, _ := strconv.Atoi(os.Getenv("FADODB_AGENT_LONG"))
	if steps <= 0 {
		t.Skip("set FADODB_AGENT_LONG to the number of steps to measure")
	}
	chapter := runnerChapter(t)
	asks := longBlockOf(t, chapter, "the model asks for a command")
	if os.Getenv("FADODB_AGENT_LONG_READS") != "" {
		asks = "I read the class.\n\n```do\n{\"command\": \"get_class\", \"args\": {\"name\": \"Errand\"}}\n```"
	}
	script := make([]string, steps)
	for i := range script {
		script[i] = asks
	}
	c := errandsAt(t, modelSaying(t, 100, 20, script...), nil)
	at, _, halt := c.running(agent.Options{Settings: c.settings(func(text string) string {
		return strings.Replace(text, `"rest": "rest"`, `"rest": "rest", "most_steps": 100000`, 1)
	})})
	c.allows(at)
	began := time.Now()
	c.asks()
	got := c.until("E-1", "open, at the end of the long work", func(e errandRead) bool { return e.State == "open" && len(e.Values.Turns) == 2+2*steps })
	took := time.Since(began)
	signs := 0
	for _, turn := range got.Values.Turns {
		signs += len(turn["words"])
	}
	halt()
	if code := c.stopServing(); code != 0 {
		t.Fatalf("the server ended with %d", code)
	}
	info, err := os.Stat(c.database)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d steps: the turns hold %d bytes of words at the end; the database's file is %d bytes; %.1f ms a step beside the model",
		steps, signs, info.Size(), float64(took.Milliseconds())/float64(steps))
}
