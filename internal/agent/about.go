package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Work about a document (ADR-0143, items 8 to 12). A class says what an
// agent is asked to do in a state, and waiting answers it. For a
// document that waits in such a state for the user the runner is, the
// runner makes a piece of work of its own: a document of the class its
// settings name, which points at the document and whose first turn is
// the instruction. It then works that piece of work as any other
// (ADR-0130), and the agent releases the document by a command.

// whoInstruction is who the first turn of a piece of work about a
// document is written by: the class, in its instruction.
const whoInstruction = "instruction"

// codeLeft is the code of the row that ends a piece of work about a
// document that is no longer in the state the work was made for.
const codeLeft = "left_the_state"

// The most pages of waiting one look reads, each of mostWaiting
// documents: what waits past them is met when what is before is worked.
const (
	mostWaiting      = 1000
	mostWaitingPages = 10
)

// aboutWork answers the piece of work that is about a document, when the
// caller has one.
func (a *attendant) aboutWork() (Work, bool) {
	for _, w := range a.works {
		if w.About != "" {
			return w, true
		}
	}
	return Work{}, false
}

// made keeps, for one session, the pieces of work the runner made and
// the ones the database refused, each by the key of the stay it is for,
// so that a document met again is not asked about again.
type made struct {
	done    map[string]bool
	refused map[string]bool
}

func newMade() *made { return &made{done: map[string]bool{}, refused: map[string]bool{}} }

// waits is what waiting answers, as far as the runner needs it.
type waits struct {
	Waiting struct {
		Classes []struct {
			Class string `json:"class"`
			Agent map[string]struct {
				Instruction string `json:"instruction"`
			} `json:"agent"`
		} `json:"classes"`
		Documents []struct {
			Class string `json:"class"`
			ID    string `json:"id"`
			State string `json:"state"`
			Since int64  `json:"since"`
		} `json:"documents"`
		More bool `json:"more"`
	} `json:"waiting"`
}

// look asks what waits for the caller, in one class or in every class
// when class is empty, and makes a piece of work for each document that
// waits in a state with an instruction and has none yet. A look at
// every class also forgets what waits no more, and tries again what the
// database refused before: a class that was mended is found by it.
func (r *runner) look(ctx context.Context, a *attendant, w Work, class string, m *made) error {
	seen := map[string]bool{}
	if class == "" {
		m.refused = map[string]bool{}
	}
	offset := 0
	for page := 0; page < mostWaitingPages; page++ {
		args := map[string]any{"limit": mostWaiting, "offset": offset}
		if class != "" {
			args["class"] = class
		}
		var got waits
		if err := r.read(ctx, a.door, "waiting", args, &got); err != nil {
			// A class that is gone, or an offset past what the database
			// skips, ends the look and not the session.
			return r.unlessRefused(err)
		}
		asked := map[string]map[string]string{}
		for _, c := range got.Waiting.Classes {
			for state, says := range c.Agent {
				if asked[c.Class] == nil {
					asked[c.Class] = map[string]string{}
				}
				asked[c.Class][state] = says.Instruction
			}
		}
		for _, d := range got.Waiting.Documents {
			instruction, ok := asked[d.Class][d.State]
			if !ok || d.Class == w.Class {
				// No state an agent works; or a piece of work itself, which
				// the runner makes no work about.
				continue
			}
			key := workKey(d.Class, d.ID, d.State, d.Since)
			seen[key] = true
			if m.done[key] || m.refused[key] {
				continue
			}
			if err := r.makeWork(ctx, a, w, d.Class, d.ID, d.State, instruction, key, m); err != nil {
				return err
			}
		}
		if !got.Waiting.More || len(got.Waiting.Documents) == 0 {
			break
		}
		offset += len(got.Waiting.Documents)
	}
	if class == "" {
		for key := range m.done {
			if !seen[key] {
				delete(m.done, key)
			}
		}
	}
	return nil
}

// makeWork makes the piece of work for one stay of a document in a state
// (ADR-0143, item 9). The key is the stay's, so the same asked again, by
// this runner or another, makes no second one.
func (r *runner) makeWork(ctx context.Context, a *attendant, w Work, class, id, state, instruction, key string, m *made) error {
	began := r.now()
	args := map[string]any{
		"class": w.Class,
		"values": map[string]any{
			w.About: class + ":" + id,
			w.Turns: []row{{Who: whoInstruction, Words: firstTurn(instruction, class, id, state)}},
		},
		"key": key,
	}
	err := r.read(ctx, a.door, "create", args, nil)
	var refused *refusedError
	switch {
	case errors.As(err, &refused):
		m.refused[key] = true
		r.log.line(entry{For: a.person, Document: class + "/" + id, Step: "make", Code: refused.code, Ms: r.since(began)})
		return nil
	case err != nil:
		return err
	}
	m.done[key] = true
	r.log.line(entry{For: a.person, Document: class + "/" + id, Step: "make", OK: true, Ms: r.since(began)})
	return nil
}

// workKey is the key of the piece of work for one stay of a document in
// a state: its class, its id, the state and the moment it entered it.
func workKey(class, id, state string, since int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%s\x00%d", class, id, state, since)))
	return "agent-work-" + hex.EncodeToString(sum[:16])
}

// The last line of the first turn says which document the work is about
// and in which state; the runner reads the state back from it.
const (
	turnAbout = "\n\nThe document is "
	turnState = ", in the state "
)

// firstTurn is the first turn of a piece of work about a document: the
// instruction of the state, then the document and the state.
func firstTurn(instruction, class, id, state string) string {
	return strings.TrimSpace(instruction) + turnAbout + class + " " + id + turnState + state + "."
}

// madeFor reads from the turns of a piece of work the state it was made
// for, as firstTurn wrote it. It answers false for turns the runner did
// not begin: a piece of work somebody made by hand is worked as any
// other, and never ended by where its document is.
func madeFor(turns []row) (string, bool) {
	if len(turns) == 0 || turns[0].Who != whoInstruction {
		return "", false
	}
	words := turns[0].Words
	at := strings.LastIndex(words, turnAbout)
	if at < 0 || !strings.HasSuffix(words, ".") {
		return "", false
	}
	line := words[at+len(turnAbout) : len(words)-1]
	in := strings.LastIndex(line, turnState)
	if in < 0 {
		return "", false
	}
	state := line[in+len(turnState):]
	if state == "" || strings.ContainsAny(state, " \n") {
		return "", false
	}
	return state, true
}

// left reports whether the document a piece of work is about is no
// longer in the state the work was made for (ADR-0143, item 11), and
// where it is. A document the runner may read no more has left too.
func (r *runner) left(ctx context.Context, a *attendant, w Work, work document, turns []row) (bool, string, error) {
	if w.About == "" {
		return false, "", nil
	}
	state, ok := madeFor(turns)
	if !ok {
		return false, "", nil
	}
	var pointer string
	if text, has := work.Values[w.About]; !has || json.Unmarshal(text, &pointer) != nil {
		return false, "", nil
	}
	class, id, found := strings.Cut(pointer, ":")
	if !found || class == "" || id == "" {
		return false, "", nil
	}
	var read struct {
		Document document `json:"document"`
	}
	err := r.read(ctx, a.door, "get", map[string]any{"class": class, "id": id}, &read)
	var refused *refusedError
	switch {
	case errors.As(err, &refused):
		return true, "the document " + class + " " + id + " is not the agent's to read any more: the work on it ends here", nil
	case err != nil:
		return false, "", err
	}
	if read.Document.State == state {
		return false, "", nil
	}
	return true, "the document " + class + " " + id + " left the state " + state + " and is in " + read.Document.State + ": the work on it ends here", nil
}
