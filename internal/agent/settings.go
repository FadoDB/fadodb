package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// The words the settings take for whom the runner acts and where it
// may write.
const (
	// ForCreator: the runner acts for the person who made the document,
	// with a pass that person gave it.
	ForCreator = "creator"
	// ForNobody: the runner acts as itself, with a key.
	ForNobody = "nobody"
	// WritesSandbox: by itself the runner writes only where whoami says
	// the server is a sandbox.
	WritesSandbox = "sandbox"
	// WritesAnywhere: the operator lets the runner write on this server.
	WritesAnywhere = "anywhere"
)

// DefaultMostSteps is how many times the runner moves one document on
// for one question when the settings say nothing. It was 200 in the
// record as accepted; the owner lowered it to 50 once a long piece of
// work was measured (ADR-0130, "Measured").
const DefaultMostSteps = 50

// Settings say what a runner works (ADR-0130, item 4).
type Settings struct {
	// Server is the server it works at, such as https://fado.acme.example.
	Server string `json:"server"`
	// Client is the id an administrator added it under, with add_client.
	// It is needed when a piece of work is for the creator.
	Client string `json:"client,omitempty"`
	// Listen is the runner's own address, such as 127.0.0.1:8090, where
	// a person allows it. It is needed when a piece of work is for the
	// creator.
	Listen string `json:"listen,omitempty"`
	// Work is one entry for each state of a class it works.
	Work []Work `json:"work"`
}

// Work is one state of one class the runner works.
type Work struct {
	// Class and State say where documents wait for it.
	Class string `json:"class"`
	State string `json:"state"`
	// Reads is the text variable that holds the model's words.
	Reads string `json:"reads"`
	// Turns is the rows variable it writes to: who and words.
	Turns string `json:"turns"`
	// Claim is the transition that takes a document.
	Claim string `json:"claim"`
	// On is the transition it takes when it ran commands.
	On string `json:"on"`
	// Rest is the transition it takes when the words asked for none.
	Rest string `json:"rest"`
	// For is ForCreator or ForNobody; ForCreator when left out.
	For string `json:"for,omitempty"`
	// Writes is WritesSandbox or WritesAnywhere; WritesSandbox when
	// left out.
	Writes string `json:"writes,omitempty"`
	// MostSteps is the most times it moves one document on for one
	// question; DefaultMostSteps when left out.
	MostSteps int `json:"most_steps,omitempty"`
	// Commands are the commands it runs, when it is to run fewer than
	// the door offers.
	Commands []string `json:"commands,omitempty"`
	// About is the pointer variable of the class that names the document
	// a piece of work is about (ADR-0143, item 8). With it the runner
	// makes its own work: one document of the class for each document
	// that waits for it in a state with an instruction. It is taken with
	// ForNobody alone, and by one entry.
	About string `json:"about,omitempty"`
}

// ReadSettings reads the settings, one JSON object, and says what is
// wrong with them in the words of the one who wrote them.
func ReadSettings(text []byte) (Settings, error) {
	var s Settings
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Settings{}, fmt.Errorf("the settings are no JSON object the runner takes: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return Settings{}, fmt.Errorf("the settings hold more than one JSON object")
	}
	if err := s.check(); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// check holds the settings to what the runner can work, and fills in
// what was left out.
func (s *Settings) check() error {
	u, err := url.Parse(s.Server)
	if s.Server == "" || err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("server: write the address of the server, such as https://fado.acme.example")
	}
	if u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return fmt.Errorf("server: write the address alone, with no path after it")
	}
	s.Server = u.Scheme + "://" + u.Host
	if len(s.Work) == 0 {
		return fmt.Errorf("work: the settings name no work; write one entry for each state of a class")
	}
	seen := map[string]bool{}
	about := -1
	for i := range s.Work {
		w := &s.Work[i]
		at := fmt.Sprintf("work[%d]", i)
		for _, m := range []struct{ name, value string }{
			{"class", w.Class}, {"state", w.State}, {"reads", w.Reads}, {"turns", w.Turns},
			{"claim", w.Claim}, {"on", w.On}, {"rest", w.Rest},
		} {
			if strings.TrimSpace(m.value) == "" {
				return fmt.Errorf("%s.%s: it is needed", at, m.name)
			}
		}
		switch w.For {
		case "":
			w.For = ForCreator
		case ForCreator, ForNobody:
		default:
			return fmt.Errorf("%s.for: %q is neither %q nor %q", at, w.For, ForCreator, ForNobody)
		}
		switch w.Writes {
		case "":
			w.Writes = WritesSandbox
		case WritesSandbox, WritesAnywhere:
		default:
			return fmt.Errorf("%s.writes: %q is neither %q nor %q", at, w.Writes, WritesSandbox, WritesAnywhere)
		}
		switch {
		case w.MostSteps == 0:
			w.MostSteps = DefaultMostSteps
		case w.MostSteps < 0:
			return fmt.Errorf("%s.most_steps: it is a number above 0", at)
		}
		w.About = strings.TrimSpace(w.About)
		if w.About != "" {
			if w.For != ForNobody {
				return fmt.Errorf("%s.about: work about a document is the runner's own, done as itself: write \"for\": %q", at, ForNobody)
			}
			if about >= 0 {
				return fmt.Errorf("%s.about: work[%d] is about a document already, and the runner takes one such piece of work", at, about)
			}
			about = i
		}
		place := w.Class + "\x00" + w.State + "\x00" + w.For
		if seen[place] {
			return fmt.Errorf("%s: the state %s of %s is named twice", at, w.State, w.Class)
		}
		seen[place] = true
	}
	if s.works(ForCreator) {
		if strings.TrimSpace(s.Client) == "" {
			return fmt.Errorf("client: work for the creator needs the id an administrator added the runner under, with add_client")
		}
		if strings.TrimSpace(s.Listen) == "" {
			return fmt.Errorf("listen: work for the creator needs the runner's own address, such as 127.0.0.1:8090, where a person allows it")
		}
	}
	return nil
}

// works reports whether any piece of work is for whom.
func (s Settings) works(whom string) bool {
	for _, w := range s.Work {
		if w.For == whom {
			return true
		}
	}
	return false
}

// workOf returns the pieces of work that are for whom.
func (s Settings) workOf(whom string) []Work {
	var out []Work
	for _, w := range s.Work {
		if w.For == whom {
			out = append(out, w)
		}
	}
	return out
}

// runs reports whether the work lets the runner run a command.
func (w Work) runs(command string) bool {
	if len(w.Commands) == 0 {
		return true
	}
	for _, c := range w.Commands {
		if c == command {
			return true
		}
	}
	return false
}
