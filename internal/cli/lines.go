package cli

import (
	"flag"
	"io"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
)

// What the program takes in a terminal, as the program itself has it:
// its commands with their flags, and the names a settings file may hold.
// The list of what 1.0 promises is written from these (ADR-0150, item
// 9), so that it names what the program takes and nothing typed by hand.

// Line is one command of the program in a terminal: the words after the
// program's name, and the flags it takes.
type Line struct {
	Words string
	Flags []LineFlag
}

// LineFlag is one flag of a command: its name without the dashes, and
// what is written after it.
type LineFlag struct {
	Name string
	Kind string
}

// made collects the flag sets the commands make while Lines asks each
// for its help; nil at every other time, when a command's flags are
// nobody's business but its own.
var made *[]*flag.FlagSet

// noted tells Lines of a flag set a command made.
func noted(fs *flag.FlagSet) *flag.FlagSet {
	if made != nil {
		*made = append(*made, fs)
	}
	return fs
}

// aLine finds, in the program's own help, a line that shows how a
// command is written: the program's name, the words of the command, and
// then an argument in capitals, a bracket, or what the command does.
var aLine = regexp.MustCompile(`(?m)^  fadodb ((?:[a-z]+ )*[a-z]+)(?:\s{2,}\S|\s+[A-Z\[])`)

// aMention finds the program's name with the words after it, wherever a
// text the program prints has them: a command, perhaps, and perhaps a
// sentence.
var aMention = regexp.MustCompile(`fadodb ((?:[a-z]+ ){0,2}[a-z]+)`)

// Lines answers the commands of the program with their flags. Each
// command the program's own help names is asked for its help, and the
// flags it declared on the way are read. The other texts the program
// prints, given here, name commands the help leaves to a command of
// its own, as "fadodb user" does "fadodb user invite": whatever is
// mentioned in them is asked for its help too, and a set of flags made
// under a name no command of the help covers is a command of that name.
// No command does anything when it is asked for help.
func Lines(texts []string) []Line {
	asked := func(words string) []*flag.FlagSet {
		var sets []*flag.FlagSet
		made = &sets
		run(append(strings.Fields(words), "--help"), io.Discard, io.Discard)
		made = nil
		return sets
	}
	lines := map[string]*Line{}
	take := func(line *Line, fs *flag.FlagSet) {
		fs.VisitAll(func(f *flag.Flag) {
			for _, has := range line.Flags {
				if has.Name == f.Name {
					return
				}
			}
			line.Flags = append(line.Flags, LineFlag{Name: f.Name, Kind: kindOf(f.Value)})
		})
	}
	for _, m := range aLine.FindAllStringSubmatch(usage, -1) {
		words := m[1]
		if lines[words] != nil {
			continue
		}
		line := &Line{Words: words}
		lines[words] = line
		for _, fs := range asked(words) {
			// A set of flags is the command's when it is named as the
			// command is, or as the words it begins with: "fadodb file"
			// makes the flags of "fadodb file put" and "fadodb file get".
			if name := strings.TrimPrefix(fs.Name(), "fadodb "); name == words || strings.HasPrefix(words, name+" ") {
				take(line, fs)
			}
		}
	}
	covered := func(name string) bool {
		for words := range lines {
			if words == name || strings.HasPrefix(words, name+" ") {
				return true
			}
		}
		return false
	}
	tried := map[string]bool{}
	for _, text := range texts {
		for _, m := range aMention.FindAllStringSubmatch(text, -1) {
			// Every beginning of what is mentioned: one word, two, three.
			words := strings.Fields(m[1])
			for n := 1; n <= len(words); n++ {
				mention := strings.Join(words[:n], " ")
				if tried[mention] {
					continue
				}
				tried[mention] = true
				for _, fs := range asked(mention) {
					name, is := strings.CutPrefix(fs.Name(), "fadodb ")
					if !is || name != mention || covered(name) {
						continue
					}
					if lines[name] == nil {
						lines[name] = &Line{Words: name}
					}
					take(lines[name], fs)
				}
			}
		}
	}
	out := make([]Line, 0, len(lines))
	for _, line := range lines {
		sort.Slice(line.Flags, func(i, j int) bool { return line.Flags[i].Name < line.Flags[j].Name })
		out = append(out, *line)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Words < out[j].Words })
	return out
}

// kindOf says what is written after a flag.
func kindOf(v flag.Value) string {
	if b, ok := v.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
		return "true or false"
	}
	if g, ok := v.(flag.Getter); ok {
		switch g.Get().(type) {
		case int, int64, uint, uint64:
			return "whole number"
		case time.Duration:
			return "time"
		case string:
			return "text"
		}
	}
	// A flag of the program's own: one that may be given again holds a
	// list.
	if t := reflect.TypeOf(v); t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.Slice {
		return "text, once or more"
	}
	return "text"
}

// SettingsMembers are the names a settings file may hold, at each place
// of it: "" is the file itself, and a star stands where the file gives
// a name of its own, as that of a connection.
func SettingsMembers() map[string][]string {
	return map[string][]string{
		"":                              settingsMembers,
		"analytics":                     engineMembers,
		"grants":                        grantMembers,
		"inbound":                       inboundMembers,
		"limits":                        limitMembers,
		"logs":                          logsMembers,
		"notify":                        notifyMembers,
		"notify.mail":                   mailMembers,
		"outbound":                      outboundMembers,
		"outbound.usage.*":              usageMembers,
		"outbound.usage.*.cost":         costMembers,
		"outbound.usage.*.cost.rates.*": rateMembers,
		"sandboxes":                     sandboxMembers,
		"sessions":                      sessionMembers,
		"signon.*":                      signonMembers,
	}
}
