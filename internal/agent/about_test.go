package agent

import (
	"strings"
	"testing"
)

// Work about a document in the settings (ADR-0143, item 8): the member
// about is taken with work for nobody, and by one entry.
func TestReadSettings_About(t *testing.T) {
	work := `{"class": "Errand", "state": "answered", "reads": "reply", "turns": "turns", "claim": "claim", "on": "go_on", "rest": "rest"`
	set, err := ReadSettings([]byte(`{"server": "https://fado.acme.example", "work": [` + work + `, "for": "nobody", "about": " about "}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if w := set.Work[0]; w.About != "about" || w.Writes != WritesSandbox {
		t.Errorf("the entry is kept as about %q, writes %q", w.About, w.Writes)
	}
	a := &attendant{works: set.workOf(ForNobody)}
	if w, ok := a.aboutWork(); !ok || w.Class != "Errand" {
		t.Errorf("the work about a document: %+v, %v", w, ok)
	}
	plain, err := ReadSettings([]byte(`{"server": "https://fado.acme.example", "work": [` + work + `, "for": "nobody"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := (&attendant{works: plain.workOf(ForNobody)}).aboutWork(); ok {
		t.Error("settings without about make work about a document")
	}
	other := strings.Replace(work, `"Errand"`, `"Chore"`, 1)
	for _, c := range []struct{ name, text, says string }{
		{"for the creator", `{"server": "https://a.example", "client": "agent", "listen": ":1", "work": [` + work + `, "about": "about"}]}`, "work[0].about"},
		{"for the creator, said", `{"server": "https://a.example", "client": "agent", "listen": ":1", "work": [` + work + `, "for": "creator", "about": "about"}]}`, `"for": "nobody"`},
		{"by two entries", `{"server": "https://a.example", "work": [` + work + `, "for": "nobody", "about": "about"}, ` + other + `, "for": "nobody", "about": "about"}]}`, "work[1].about"},
		{"no text", `{"server": "https://a.example", "work": [` + work + `, "for": "nobody", "about": 5}]}`, "no JSON object"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ReadSettings([]byte(c.text)); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("it says %v, not something of %q", err, c.says)
			}
		})
	}
}

// The first turn of a piece of work about a document says the state it
// was made for, and the runner reads it back (ADR-0143, items 9 and 11);
// turns the runner did not begin say none.
func TestTheFirstTurnSaysTheState(t *testing.T) {
	for _, c := range []struct{ instruction, class, id, state string }{
		{"Choose the cost centre.", "Invoice", "FV-1", "coding"},
		{"  Choose it.\n\nThe document is Other X, in the state elsewhere.  ", "Invoice", "FV/2026/11/0042", "to_code"},
		{"One line.\nAnother, in the state of things.", "Order", "an id, in the state it has", "coding_2"},
	} {
		words := firstTurn(c.instruction, c.class, c.id, c.state)
		if !strings.HasPrefix(words, strings.TrimSpace(c.instruction)) || !strings.HasSuffix(words, "The document is "+c.class+" "+c.id+", in the state "+c.state+".") {
			t.Errorf("the first turn: %q", words)
		}
		state, ok := madeFor([]row{{Who: whoInstruction, Words: words}, {Who: whoAgent, Words: "I will."}})
		if !ok || state != c.state {
			t.Errorf("read back from %q: %q, %v; want %q", words, state, ok, c.state)
		}
	}
	for name, turns := range map[string][]row{
		"no turns":                  nil,
		"a person asked":            {{Who: "person", Words: firstTurn("Do it.", "Invoice", "FV-1", "coding")}},
		"no last line":              {{Who: whoInstruction, Words: "Do it."}},
		"a last line with no stop":  {{Who: whoInstruction, Words: "Do it.\n\nThe document is Invoice FV-1, in the state coding"}},
		"a last line with no state": {{Who: whoInstruction, Words: "Do it.\n\nThe document is Invoice FV-1."}},
		"a state of two words":      {{Who: whoInstruction, Words: "Do it.\n\nThe document is Invoice FV-1, in the state coding now."}},
	} {
		if state, ok := madeFor(turns); ok {
			t.Errorf("%s: read a state, %q", name, state)
		}
	}
}

// The key of a piece of work is the stay's: the document, the state and
// the moment it entered it. It fits the key of a command, and the keys
// of the commands the runner sends for a model are others.
func TestTheKeyOfAPieceOfWork(t *testing.T) {
	key := workKey("Invoice", "FV-1", "coding", 1798624800)
	if key != workKey("Invoice", "FV-1", "coding", 1798624800) {
		t.Error("the same stay has two keys")
	}
	if len(key) > 128 || !strings.HasPrefix(key, "agent-work-") {
		t.Errorf("the key %q", key)
	}
	for name, other := range map[string]string{
		"another document": workKey("Invoice", "FV-2", "coding", 1798624800),
		"another class":    workKey("Order", "FV-1", "coding", 1798624800),
		"another state":    workKey("Invoice", "FV-1", "matching", 1798624800),
		"a later stay":     workKey("Invoice", "FV-1", "coding", 1798624801),
		"a moved boundary": workKey("Invoice", "FV-1\x00coding", "", 1798624800),
		"a command's key":  keyOf("Invoice", "FV-1", 1798624800, 0),
	} {
		if other == key {
			t.Errorf("%s has the key of the stay", name)
		}
	}
	long := workKey(strings.Repeat("C", 200), strings.Repeat("i", 500), strings.Repeat("s", 200), 1)
	if len(long) > 128 {
		t.Errorf("the key of long names has %d signs", len(long))
	}
	if got := Codes(); got[len(got)-1] != codeLeft {
		t.Errorf("the runner's own codes end with %q, not the code of a document that left its state", got[len(got)-1])
	}
}
