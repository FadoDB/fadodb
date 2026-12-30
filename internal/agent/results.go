package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// The two who the runner writes into the turns (ADR-0130, item 7).
const (
	whoAgent   = "agent"
	whoResults = "results"
)

// The codes of the results the runner writes itself. A refusal of the
// database keeps the code the database gave it.
const (
	codeBadBlock    = "bad_block"
	codeNotOffered  = "not_offered"
	codeNotASandbox = "not_a_sandbox"
	codeNotRun      = "not_run"
	codeNoAnswer    = "no_answer"
	codeNoMore      = "no_more_steps"
)

// Codes are the codes of the results the runner writes itself, in the
// order the manual lists them.
func Codes() []string {
	return []string{codeBadBlock, codeNotOffered, codeNotASandbox, codeNotRun, codeNoAnswer, codeNoMore, codeLeft}
}

// row is one row of the turns: who spoke, and the words.
type row struct {
	Who   string `json:"who"`
	Words string `json:"words"`
}

// result is what one block came to.
type result struct {
	Command string `json:"command,omitempty"`
	OK      bool   `json:"ok"`
	// Answer is the command's answer as the server wrote it, or the
	// first of it when it was cut.
	Answer json.RawMessage `json:"answer,omitempty"`
	// Error is the refusal: the database's own, or the runner's.
	Error json.RawMessage `json:"error,omitempty"`
	// Cut says the answer was too long to keep whole, and Length how
	// many signs it had.
	Cut    bool `json:"cut,omitempty"`
	Length int  `json:"length,omitempty"`
}

// refusal makes the error of a result the runner itself refuses.
func refusal(code, message string) json.RawMessage {
	text, _ := json.Marshal(map[string]string{"code": code, "message": message})
	return text
}

// answered makes the result of a command the server answered. A
// refusal of the database comes as {"error": {...}}: its inside is
// kept, with the code, the place and the hint.
func answered(command, text string, refused bool) result {
	if refused {
		var r struct {
			Error json.RawMessage `json:"error"`
		}
		if json.Unmarshal([]byte(text), &r) == nil && len(r.Error) > 0 {
			return result{Command: command, Error: r.Error}
		}
		return result{Command: command, Error: refusal("refused", text)}
	}
	if json.Valid([]byte(text)) {
		return result{Command: command, OK: true, Answer: json.RawMessage(text)}
	}
	quoted, _ := json.Marshal(text)
	return result{Command: command, OK: true, Answer: quoted}
}

// wordsOf writes the results as the words of one row, no longer than
// most signs. An answer that does not fit is cut to its share, and its
// result says so and how long it was.
func wordsOf(results []result, most int) string {
	text, _ := json.Marshal(results)
	if utf8.RuneCount(text) <= most {
		return string(text)
	}
	share := most/len(results) - 200
	if share < 0 {
		share = 0
	}
	cut := make([]result, len(results))
	for i, r := range results {
		cut[i] = r
		body := r.Answer
		if len(body) == 0 {
			body = r.Error
		}
		n := utf8.RuneCount(body)
		if n <= share {
			continue
		}
		first, _ := json.Marshal(firstSigns(string(body), share))
		cut[i].Cut, cut[i].Length = true, n
		if len(r.Answer) > 0 {
			cut[i].Answer = first
		} else {
			cut[i].Error = refusal("cut", firstSigns(string(body), share))
		}
	}
	text, _ = json.Marshal(cut)
	return string(text)
}

// firstSigns answers the first n signs of s.
func firstSigns(s string, n int) string {
	if n <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}
	return s
}

// stepsSince counts how many times the runner already moved a document
// on for the question in front: the rows of results after the last row
// that neither the model nor the runner wrote.
func stepsSince(turns []row) int {
	steps := 0
	for i := len(turns) - 1; i >= 0; i-- {
		switch turns[i].Who {
		case whoResults:
			steps++
		case whoAgent:
		default:
			return steps
		}
	}
	return steps
}

// keyOf makes the key a command that takes one is sent with: the
// document, its version and the block's place, so that the same
// command sent again makes no second commit (ADR-0130, item 8).
func keyOf(class, id string, version int64, place int) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%d", class, id, version, place)))
	return "agent-" + hex.EncodeToString(sum[:16])
}

// withKey puts the key into the command's object, unless the block
// gave one of its own.
func withKey(args json.RawMessage, key string) json.RawMessage {
	var members map[string]json.RawMessage
	if json.Unmarshal(args, &members) != nil {
		return args
	}
	if _, has := members["key"]; has {
		return args
	}
	quoted, _ := json.Marshal(key)
	members["key"] = quoted
	out, err := json.Marshal(members)
	if err != nil {
		return args
	}
	return out
}

// sandboxOf is the sandbox of the server a command's object says it is
// meant for, "" when it names none.
func sandboxOf(args json.RawMessage) string {
	var members map[string]json.RawMessage
	var name string
	if json.Unmarshal(args, &members) != nil || json.Unmarshal(members[memberSandbox], &name) != nil {
		return ""
	}
	return name
}
