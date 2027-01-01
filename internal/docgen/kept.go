package docgen

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// The kept lists (ADR-0150, item 9). A release keeps a copy of the list
// of what the engine has, api/promise.txt, under api/kept, by the name
// of the release: api/kept/v1.0.0.txt. A copy is written once, with
//
//	make keep VERSION=v1.0.0
//
// and never again. From then on the engine is held to it: every line of
// a kept list is a line of the engine's list today. A line more is what
// a release added, and is free.
//
// A line of a kept list that is gone or differs fails, until the file
// api/kept/differences.json names it with the record that made the
// difference: before 1.0 any record, and from 1.0 on one of the three
// exceptions of item 7. A difference that names nothing fails too, so
// the file holds what is so and no more.

// Difference is one deliberate difference between a kept list and the
// engine, as api/kept/differences.json holds it.
type Difference struct {
	// Kept is the kept list the engine differs from, by the name of its
	// release: "v0.12.0".
	Kept string `json:"kept"`
	// Entry is the line of the kept list that is gone or differs, whole;
	// or the beginning of several such lines, ending in a star, as
	// "command clear_second_step*".
	Entry string `json:"entry"`
	// Record is the record that made the difference: "ADR-0088".
	Record string `json:"record"`
	// Why says in a sentence what changed, and for whom.
	Why string `json:"why"`
}

// aRecord is how a difference names its record.
var aRecord = regexp.MustCompile(`^ADR-[0-9]{4}$`)

// aRelease is how a kept list is named.
var aRelease = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)

// linesOf are the lines of a list: what is no comment and not empty.
func linesOf(text string) []string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

// keyOf is what a line is the line of: the line without its form. The
// name of a case may hold a colon, and its form, a digest, holds none.
func keyOf(line string) string {
	at := strings.Index(line, ": ")
	if strings.HasPrefix(line, "case ") || strings.HasPrefix(line, "suite ") {
		at = strings.LastIndex(line, ": ")
	}
	if at < 0 {
		return line
	}
	return line[:at]
}

// under says whether a key is the part a mark names, or a part of it:
// the mark "command usage" covers "command usage takes app".
func under(key, mark string) bool {
	return key == mark || strings.HasPrefix(key, mark+" ")
}

// Held holds the engine's list, now, to the kept lists, each by the
// name of its release, and answers what fails, in words; nothing when
// the engine has all that every kept list has.
func Held(now string, kept map[string]string, differences []Difference) []string {
	has, form, nowMarked := map[string]bool{}, map[string]string{}, []string{}
	for _, line := range linesOf(now) {
		has[line] = true
		form[keyOf(line)] = line
		if mark, is := strings.CutPrefix(line, markedPrefix); is {
			nowMarked = append(nowMarked, mark)
		}
	}
	releases := make([]string, 0, len(kept))
	for release := range kept {
		releases = append(releases, release)
	}
	sort.Strings(releases)

	var fails []string
	used := make([]bool, len(differences))
	for i, d := range differences {
		switch _, known := kept[d.Kept]; {
		case !known:
			fails = append(fails, fmt.Sprintf("difference %d names the kept list %q, and there is none of that name", i+1, d.Kept))
			used[i] = true
		case strings.TrimSuffix(d.Entry, "*") == "":
			fails = append(fails, fmt.Sprintf("difference %d names no line of %s", i+1, d.Kept))
			used[i] = true
		case !aRecord.MatchString(d.Record):
			fails = append(fails, fmt.Sprintf("difference %d, %q: its record is written as ADR-0000, got %q", i+1, d.Entry, d.Record))
		case strings.TrimSpace(d.Why) == "":
			fails = append(fails, fmt.Sprintf("difference %d, %q: it does not say why", i+1, d.Entry))
		}
	}
	named := func(release, line string) bool {
		found := false
		for i, d := range differences {
			if d.Kept != release {
				continue
			}
			if begins, several := strings.CutSuffix(d.Entry, "*"); d.Entry == line || several && begins != "" && strings.HasPrefix(line, begins) {
				used[i], found = true, true
			}
		}
		return found
	}
	for _, release := range releases {
		lines := linesOf(kept[release])
		// What the release marked "may still change" it did not promise.
		var marks []string
		promised := map[string]bool{}
		for _, line := range lines {
			if mark, is := strings.CutPrefix(line, markedPrefix); is {
				marks = append(marks, mark)
			}
		}
		was := func(key string) bool {
			for _, mark := range marks {
				if under(key, mark) {
					return true
				}
			}
			return false
		}
		for _, line := range lines {
			if strings.HasPrefix(line, markedPrefix) {
				continue // a mark may go: the part is then promised
			}
			key := keyOf(line)
			if !was(key) {
				promised[key] = true
			}
			if has[line] || was(key) || named(release, line) {
				continue
			}
			if other, still := form[key]; still {
				fails = append(fails, fmt.Sprintf("it differs from the list kept at %s:\n      kept: %s\n      now:  %s", release, line, other))
			} else {
				fails = append(fails, fmt.Sprintf("it is gone, and the list kept at %s has it:\n      kept: %s", release, line))
			}
		}
		// A part the release promised gets no mark later (item 10).
		for _, mark := range nowMarked {
			if was(mark) {
				continue
			}
			for key := range promised {
				if under(key, mark) && !named(release, markedPrefix+mark) {
					fails = append(fails, fmt.Sprintf("%q is marked as what may still change, and the list kept at %s promised it", mark, release))
					break
				}
			}
		}
	}
	for i, d := range differences {
		if !used[i] {
			fails = append(fails, fmt.Sprintf("difference %d, %q of %s, names nothing: the engine has that line, or the kept list never had it", i+1, d.Entry, d.Kept))
		}
	}
	return fails
}
