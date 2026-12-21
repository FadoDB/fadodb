package agent

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
)

// Block is one command a text asks for, in a fenced block of the kind
// do (ADR-0130, item 2).
type Block struct {
	// Command is the command's name. It is empty when the block could
	// not be read.
	Command string
	// Args is the command's object. It is "{}" when the block gave none.
	Args json.RawMessage
	// Err says why the block could not be read. A block with Err set
	// is answered as a refusal and nothing of it is run.
	Err string
}

// blockKind is the word after the fence that marks a block as one that
// asks for a command.
const blockKind = "do"

// Blocks returns the blocks of the kind do in text, in the order they
// stand. A block inside a fenced block of another kind is no block: it
// is somebody's example. A block the text does not close is returned
// with Err set, because a text cut short must not run half a command.
func Blocks(text string) []Block {
	var blocks []Block
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		ticks, info, ok := opening(lines[i])
		if !ok {
			continue
		}
		end := -1
		for j := i + 1; j < len(lines); j++ {
			if closing(lines[j], ticks) {
				end = j
				break
			}
		}
		if kind, _, _ := strings.Cut(info, " "); kind != blockKind {
			if end < 0 {
				// A fence of another kind left open takes the rest of
				// the text with it.
				return blocks
			}
			i = end
			continue
		}
		if end < 0 {
			blocks = append(blocks, Block{Err: "the block is not closed: the text was cut short, or its last fence is missing"})
			return blocks
		}
		blocks = append(blocks, readBlock(strings.Join(lines[i+1:end], "\n")))
		i = end
	}
	return blocks
}

// opening reports whether line opens a fenced block, with how many
// backticks and the words after them.
func opening(line string) (ticks int, info string, ok bool) {
	s := strings.TrimRight(line, " \t\r")
	indent := len(s) - len(strings.TrimLeft(s, " "))
	if indent > 3 {
		return 0, "", false
	}
	s = s[indent:]
	n := len(s) - len(strings.TrimLeft(s, "`"))
	if n < 3 {
		return 0, "", false
	}
	info = strings.TrimSpace(s[n:])
	if strings.Contains(info, "`") {
		return 0, "", false
	}
	return n, info, true
}

// closing reports whether line closes a fenced block opened with ticks
// backticks: at least as many, and nothing else.
func closing(line string, ticks int) bool {
	s := strings.TrimSpace(line)
	return len(s) >= ticks && strings.Trim(s, "`") == ""
}

// readBlock reads the one JSON object a block holds: the command and
// its object.
func readBlock(body string) Block {
	var b struct {
		Command *string         `json:"command"`
		Args    json.RawMessage `json:"args"`
	}
	dec := json.NewDecoder(strings.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return Block{Err: "the block holds no JSON object with command and args: " + err.Error()}
	}
	if _, err := dec.Token(); err != io.EOF {
		return Block{Err: "the block holds more than one JSON object: one block asks for one command"}
	}
	if b.Command == nil || strings.TrimSpace(*b.Command) == "" {
		return Block{Err: "the block names no command: write \"command\", the name of one the door offers"}
	}
	args := bytes.TrimSpace(b.Args)
	switch {
	case len(args) == 0 || string(args) == "null":
		args = []byte("{}")
	case args[0] != '{':
		return Block{Command: *b.Command, Err: "args is not an object: write the command's object, as the manual gives it"}
	}
	return Block{Command: strings.TrimSpace(*b.Command), Args: json.RawMessage(args)}
}
