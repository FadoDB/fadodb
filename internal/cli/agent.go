package cli

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"github.com/FadoDB/fadodb/internal/agent"
)

// "fadodb agent" is the agent runner (ADR-0130): the program that runs
// the commands a document asks for. It is a caller of a server as
// fadodb exec is, through the door for agents.

const agentUsage = `fadodb agent - run the commands a document asks for, beside a server

Usage:
  fadodb agent --settings FILE [flags]

A class whose documents an agent works asks a model in a rule and gives
the answer a state to wait in. This program hears of a document that
entered that state, claims it by a transition, runs the commands the
answer asks for in blocks of the kind do, writes what each answered
into the document and moves it on, so that the rule asks the model
again. It reaches the server only through the door for agents, /mcp. It
holds no key of a model and calls no model.

  --settings FILE  what it works, one JSON object: the server, and one
                   entry for each state of a class, with the variable it
                   reads, the rows it writes, the three transitions, for
                   whom it acts and where it may write
  --passes DIR     where it keeps the pass each person gave it, closed
                   to every other user of the machine; left out, the
                   directory passes beside the settings
  --key-file FILE  the file with its own key, for work it does as
                   itself; left out, FADODB_KEY
  --callback URL   where the server sends a person's browser back, when
                   that is not the address it listens at: a runner behind
                   a proxy is reached under the proxy's name. It is one
                   of the addresses the runner was added with
  --ca FILE        a certificate, in PEM, to know the server by, when the
                   machine does not know who signed the server's
  --plain-http     let a pass or a key travel over plain http beyond this
                   machine, because something between encrypts

For a person it acts as that person's agent and never as more. An
administrator adds it once, with the command add_client, for the
address /mcp, and each person allows it once: their browser is sent to
the runner's address, /agent/allow, which sends it on to the server's
own page. By itself it writes only where the server is a sandbox, unless
the settings say "writes": "anywhere" for a piece of work.

It writes one line of JSON for each claim and each command to standard
output: when, the document, the command, whether it was taken and how
long. Never an argument or an answer. It runs until it is stopped, and
ends with 0; with 2 when the line or the settings could not be read.
`

// runAgent is "fadodb agent".
func runAgent(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	const name = "fadodb agent"
	fs := flags(name)
	settingsFile := fs.String("settings", "", "")
	passesDir := fs.String("passes", "", "")
	keyFile := fs.String("key-file", "", "")
	callback := fs.String("callback", "", "")
	ca := fs.String("ca", "", "")
	plain := fs.Bool("plain-http", false, "")
	rest, err := parse(fs, args)
	if err == nil && len(rest) > 0 {
		err = fmt.Errorf("%q is no flag of it", rest[0])
	}
	if err == nil && *settingsFile == "" {
		err = fmt.Errorf("say what it works: give --settings FILE")
	}
	if err != nil {
		return asked(name, agentUsage, err, stderr)
	}
	text, err := os.ReadFile(*settingsFile)
	if err != nil {
		fmt.Fprintf(stderr, "%s: reading the settings: %v\n", name, err)
		return exitUsage
	}
	set, err := agent.ReadSettings(text)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %s: %v\n", name, *settingsFile, err)
		return exitUsage
	}
	at, _ := url.Parse(set.Server)
	if at.Scheme == "http" && !*plain && !onThisMachine(at.Hostname()) {
		fmt.Fprintf(stderr, "%s: %s is beyond this machine and not https, so a pass or a key would travel in the clear\n  give an https address, or --plain-http when something between encrypts\n", name, set.Server)
		return exitUsage
	}
	o := agent.Options{Settings: set, Callback: *callback, Log: stdout, Agent: "fadodb/" + version, Passes: *passesDir}
	for _, w := range set.Work {
		switch w.For {
		case agent.ForNobody:
			if o.Key == "" {
				if o.Key, err = keyOf(*keyFile); err != nil {
					fmt.Fprintf(stderr, "%s: work for nobody is done with the runner's own key\n  %v\n", name, err)
					return exitUsage
				}
			}
		case agent.ForCreator:
			if o.Passes == "" {
				o.Passes = filepath.Join(filepath.Dir(*settingsFile), "passes")
			}
		}
	}
	if o.Client, err = clientOf(*ca); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return exitUsage
	}
	o.Ready = func(address string) {
		if address != "" {
			fmt.Fprintf(stderr, "%s: a person allows it at http://%s/agent/allow\n", name, address)
		}
		fmt.Fprintf(stderr, "%s: working at %s\n", name, set.Server)
	}
	if err := agent.Run(ctx, o); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return exitNoAnswer
	}
	fmt.Fprintf(stderr, "%s: stopped\n", name)
	return exitDone
}
