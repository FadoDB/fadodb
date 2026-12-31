package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/fado/httpdoor"
	"github.com/FadoDB/fadodb/fado/notify"
	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/server"
	"github.com/FadoDB/fadodb/internal/signon"
	"github.com/FadoDB/fadodb/internal/store"
)

// settings are what the operator tells the server in one JSON file,
// given with --settings (ADR-0059, item 4): the hosts the actions of the
// database may call, and how much the server takes on. They are the
// operator's: none is kept in the database, and no command changes one
// (item 11). A secret is never among them (item 5).
//
//	{
//	  "outbound": {
//	    "hosts": ["hooks.acme.example"],
//	    "connections": {
//	      "slack": ["slack.com"],
//	      "books": ["books.acme.internal:8443"],
//	      "claude": ["api.anthropic.com"]
//	    },
//	    "request_seconds": 60,
//	    "lent": ["claude"],
//	    "usage": {
//	      "claude": {
//	        "what": "model",
//	        "counts": {
//	          "tokens_in": "usage.input_tokens",
//	          "tokens_out": "usage.output_tokens"
//	        }
//	      }
//	    }
//	  },
//	  "limits": {
//	    "request_bytes": 16777216,
//	    "command_seconds": 30,
//	    "commands": 64,
//	    "streams": 256
//	  },
//	  "inbound": {
//	    "message_bytes": 1048576,
//	    "messages": 16
//	  },
//	  "url": "https://fado.acme.example",
//	  "proxies": ["127.0.0.1"],
//	  "sessions": {
//	    "idle_hours": 8,
//	    "days": 30
//	  },
//	  "grants": {
//	    "idle_days": 30
//	  },
//	  "signon": {
//	    "microsoft": {
//	      "label": "Sign in with Microsoft",
//	      "issuer": "https://login.microsoftonline.com/7d1e…/v2.0",
//	      "client_id": "3f2a…",
//	      "company_emails": true
//	    }
//	  },
//	  "analytics": {
//	    "memory": "2GB",
//	    "threads": 8,
//	    "folder": "/var/lib/fadodb/copies"
//	  },
//	  "timezone": "Europe/Warsaw",
//	  "notify": {
//	    "push": true,
//	    "mail": {
//	      "from": "FadoDB at Acme <fado@acme.example>",
//	      "service": "mailersend"
//	    }
//	  },
//	  "sandboxes": {
//	    "most": 3,
//	    "folder": "/srv/fado/acme/sandboxes",
//	    "url": "https://{name}-acme.fado.example"
//	  }
//	}
type settings struct {
	// hosts and connections are the lists of package fado/outbound: the
	// hosts a request without a connection may go to, and for each
	// connection the hosts its requests, and so its secrets, may go to.
	hosts       []string
	connections map[string][]string
	// requestTime is how long one request of an action may take, its
	// reply included; zero is the usual of package fado/outbound, ten
	// seconds. A model asked a question often needs a minute.
	requestTime time.Duration
	// lent are the connections the operator lends its secrets for, and
	// usage what is counted in the replies on a connection, each a
	// connection of connections (ADR-0134, items 1 and 6).
	lent  []string
	usage map[string]store.UsageOf
	// limits are the limits of the door; a limit the file does not give
	// is zero, which is the door's own.
	limits httpdoor.Limits
	// inbound says that the server takes messages from outside at the
	// inlets of its database (ADR-0065, item 8): the file has the
	// member inbound, whatever is in it. The limits of the messages are
	// among the limits of the door.
	inbound bool
	// keepDays is how many days the messages of the inlets are kept
	// (ADR-0126, item 3); 0 is the engine's 30.
	keepDays int
	// keepLogs is how many months a log is kept, by its name; one that is
	// not there is kept for good.
	keepLogs map[string]int
	// mailDomains are the domains the server takes mail at for its
	// inlets: a test email goes only to them (ADR-0126, item 5).
	mailDomains []string
	// url is the address people and clients reach the server at, from
	// which its pages, its sessions and their cookie are named (ADR-0071,
	// item 12); empty, the pages answer this machine alone. sessions is
	// how long a session holds, the usual 8 hours unused and 30 days at
	// most, which the file may shorten.
	url      string
	sessions store.SessionLengths
	// proxies are the addresses of the proxies in front of the server,
	// each a range (ADR-0088, item 8): from a request of one of them,
	// the pages read the caller's address in X-Forwarded-For.
	proxies []netip.Prefix
	// grants is how long a client a person allowed holds with no pass
	// renewed, the usual 30 days, which the file may shorten (ADR-0071,
	// item 6).
	grants time.Duration
	// signon are the company sign-ons people may sign in with (ADR-0071,
	// item 4), in the order of their names; the secret of each is found
	// as a connection's is.
	signon []signon.Provider
	// analytics says the file names the analytical engine (ADR-0089):
	// engineMemory is the most memory it may take, as DuckDB writes one,
	// such as "4GB", and engineThreads how many threads it uses; each is
	// empty or zero when the file does not say. A program built without
	// the engine refuses a file that names it.
	analytics     bool
	engineMemory  string
	engineThreads int
	// engineFolder is where the copy of a database on Postgres is kept:
	// such a database is no file, and nothing stands beside it.
	engineFolder string
	// timezone is the time zone of the database, by which the schedules
	// of its classes go (ADR-0093), as the database of time zones names
	// it; empty when the file does not say, and the database then keeps
	// the one it has.
	timezone string
	// noPush says the file turns Send to the phone off (ADR-0118, item
	// 12): the server then sends nothing to the push services, and its
	// pages offer no phone. pushServices are the push services a phone
	// may name, when the file names them in place of the usual four.
	noPush       bool
	pushServices []string
	// mail says how Send mail goes out (ADR-0118, item 12); nil when the
	// file does not say, and the server then sends no mail.
	mail *mailSetting
	// sandboxes says how many sandboxes the server may make of its
	// database, and where they stand (ADR-0137); nil when the file does
	// not say, and the server then makes none.
	sandboxes *sandboxSetting
	// written is the file as it was read.
	written []byte
}

// sandboxSetting is what the operator says of the sandboxes of a server.
type sandboxSetting struct {
	// most is how many there may be, the default one among them.
	most int
	// folder is where their files are; empty, beside the database.
	folder string
	// url is the address of each, with {name} in the name of its host;
	// empty, at this machine alone.
	url string
}

// mailSetting is how the server sends mail: through a sending service,
// by its key, or through a mail server of the client's own.
type mailSetting struct {
	// from is who the mails are from.
	from notify.Sender
	// service is the sending service, mailersend, and smtp the client's
	// mail server with its port; the file gives exactly one of the two.
	service, smtp string
	// user signs in to the mail server; empty, the server is not signed
	// in to.
	user string
}

// mailSecrets is the name the secrets of the mail are found under, as a
// connection's are: key for the sending service, password for the mail
// server. No connection and no sign-on has the name, since one name
// finds one secret.
const mailSecrets = "mail"

// mailService is the sending service the server knows.
const mailService = "mailersend"

// secret is the name of the secret this way of sending reads, "" when
// it reads none.
func (m *mailSetting) secret() string {
	switch {
	case m.service != "":
		return "key"
	case m.user != "":
		return "password"
	}
	return ""
}

// defaultEngineMemory is the most memory the analytical engine of a
// server takes when its settings do not say: DuckDB's own limit is
// four fifths of the machine, which a server shares with its database.
const defaultEngineMemory = "2GB"

// engineMemory is how the memory of the analytical engine is written.
var engineMemoryForm = regexp.MustCompile(`^[1-9][0-9]{0,5}(MB|GB)$`)

// The names a settings file may hold, at each place.
var (
	settingsMembers = []string{"outbound", "limits", "inbound", "url", "proxies", "sessions", "grants", "signon", "analytics", "timezone", "notify", "sandboxes", "logs"}
	notifyMembers   = []string{"push", "push_services", "mail"}
	mailMembers     = []string{"from", "service", "smtp", "user"}
	engineMembers   = []string{"memory", "threads", "folder"}
	sessionMembers  = []string{"idle_hours", "days"}
	grantMembers    = []string{"idle_days"}
	signonMembers   = []string{"label", "issuer", "client_id", "company_emails"}
	outboundMembers = []string{"hosts", "connections", "request_seconds", "lent", "usage"}
	usageMembers    = []string{"with", "what", "counts", "total", "cost", "limit", "most", "included"}
	costMembers     = []string{"name", "per", "size", "rates"}
	rateMembers     = []string{"what", "from", "over", "each"}
	limitMembers    = []string{"request_bytes", "command_seconds", "commands", "streams"}
	sandboxMembers  = []string{"most", "folder", "url"}
	logsMembers     = []string{"keep_months"}
	inboundMembers  = []string{"message_bytes", "messages", "keep_days", "mail_domains"}
)

// longestCommand is the longest a command may be given to run.
const longestCommand = 24 * time.Hour

// longestRequest is the longest one request of an action may be given
// to take: the ten minutes Anthropic's own clients wait for an answer.
// An action takes one of the outbox's workers for as long as it waits.
const longestRequest = 10 * time.Minute

// calls reports whether the settings let an action call anything.
func (s *settings) calls() bool { return len(s.hosts) > 0 || len(s.connections) > 0 }

// keepMonths reads how many months each log is kept.
func keepMonths(raw json.RawMessage) (map[string]int, error) {
	const at = "logs.keep_months"
	given, err := members(raw, at, fado.KeptLogs())
	if err != nil {
		return nil, err
	}
	months := map[string]int{}
	for log, raw := range given {
		n, err := countOf(raw, at+"."+log)
		if err != nil || n > fado.MaxKeepMonths {
			return nil, fmt.Errorf("%s.%s is a whole number of months from 1 to %d, and here it is %s; leave it out to keep the log for good", at, log, fado.MaxKeepMonths, shown(raw))
		}
		months[log] = int(n)
	}
	return months, nil
}

// readSettings reads the file of settings at the path.
func readSettings(path string) (*settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return nil, fmt.Errorf("the file cannot be read: %v", err)
	}
	return parseSettings(data)
}

// parseSettings reads settings as written. Like a command, the file is
// refused for a member it should not have (ADR-0059, item 4), and for a
// member written twice, of which one would be dropped unseen.
func parseSettings(data []byte) (*settings, error) {
	var whole any
	if err := json.Unmarshal(data, &whole); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return nil, fmt.Errorf("it is not JSON, at line %d: %v", 1+bytes.Count(data[:min(int(syntax.Offset), len(data))], []byte("\n")), err)
		}
		return nil, fmt.Errorf("it is not JSON: %v", err)
	}
	top, err := members(data, "the file", settingsMembers)
	if err != nil {
		return nil, err
	}
	s := &settings{written: data}
	if raw, given := top["outbound"]; given {
		out, err := members(raw, "outbound", outboundMembers)
		if err != nil {
			return nil, err
		}
		if raw, given := out["hosts"]; given {
			if s.hosts, err = hostList(raw, "outbound.hosts"); err != nil {
				return nil, err
			}
		}
		if raw, given := out["connections"]; given {
			if s.connections, err = connections(raw); err != nil {
				return nil, err
			}
		}
		if raw, given := out["request_seconds"]; given {
			if s.requestTime, err = secondsUpTo(raw, "outbound.request_seconds", longestRequest); err != nil {
				return nil, err
			}
		}
		if raw, given := out["lent"]; given {
			if s.lent, err = lentList(raw, s.connections); err != nil {
				return nil, err
			}
		}
		if raw, given := out["usage"]; given {
			if s.usage, err = usageOf(raw, s.connections); err != nil {
				return nil, err
			}
		}
	}
	if raw, given := top["limits"]; given {
		lim, err := members(raw, "limits", limitMembers)
		if err != nil {
			return nil, err
		}
		if raw, given := lim["request_bytes"]; given {
			if s.limits.RequestBytes, err = countOf(raw, "limits.request_bytes"); err != nil {
				return nil, err
			}
		}
		if raw, given := lim["command_seconds"]; given {
			if s.limits.CommandTime, err = secondsOf(raw, "limits.command_seconds"); err != nil {
				return nil, err
			}
		}
		if raw, given := lim["commands"]; given {
			n, err := countOf(raw, "limits.commands")
			if err != nil {
				return nil, err
			}
			s.limits.Commands = int(n)
		}
		if raw, given := lim["streams"]; given {
			n, err := countOf(raw, "limits.streams")
			if err != nil {
				return nil, err
			}
			s.limits.Streams = int(n)
		}
	}
	// The member alone turns the messages on: an empty object takes
	// them with the usual limits.
	if raw, given := top["inbound"]; given {
		in, err := members(raw, "inbound", inboundMembers)
		if err != nil {
			return nil, err
		}
		s.inbound = true
		if raw, given := in["message_bytes"]; given {
			if s.limits.MessageBytes, err = countOf(raw, "inbound.message_bytes"); err != nil {
				return nil, err
			}
		}
		if raw, given := in["messages"]; given {
			n, err := countOf(raw, "inbound.messages")
			if err != nil {
				return nil, err
			}
			s.limits.Messages = int(n)
		}
		if raw, given := in["keep_days"]; given {
			n, err := countOf(raw, "inbound.keep_days")
			if err != nil {
				return nil, err
			}
			s.keepDays = int(n)
		}
		if raw, given := in["mail_domains"]; given {
			if s.mailDomains, err = hostList(raw, "inbound.mail_domains"); err != nil {
				return nil, err
			}
		}
	}
	if raw, given := top["logs"]; given {
		logs, err := members(raw, "logs", logsMembers)
		if err != nil {
			return nil, err
		}
		if raw, given := logs["keep_months"]; given {
			if s.keepLogs, err = keepMonths(raw); err != nil {
				return nil, err
			}
		}
	}
	if raw, given := top["url"]; given {
		if err := json.Unmarshal(raw, &s.url); err != nil || s.url == "" {
			return nil, fmt.Errorf("url is the address people reach the server at, as text such as \"https://fado.acme.example\", and here it is %s", shown(raw))
		}
		if _, err := server.NewPages(nil, server.PagesOptions{URL: s.url}); err != nil {
			return nil, fmt.Errorf("url is %s: %v", shown(raw), err)
		}
	}
	if raw, given := top["proxies"]; given {
		if s.proxies, err = proxyList(raw); err != nil {
			return nil, err
		}
	}
	if raw, given := top["sessions"]; given {
		ses, err := members(raw, "sessions", sessionMembers)
		if err != nil {
			return nil, err
		}
		if raw, given := ses["idle_hours"]; given {
			n, err := countOf(raw, "sessions.idle_hours")
			if err != nil || n > 8 {
				return nil, fmt.Errorf("sessions.idle_hours is a whole number of hours from 1 to 8, and here it is %s", shown(raw))
			}
			s.sessions.Idle = time.Duration(n) * time.Hour
		}
		if raw, given := ses["days"]; given {
			n, err := countOf(raw, "sessions.days")
			if err != nil || n > 30 {
				return nil, fmt.Errorf("sessions.days is a whole number of days from 1 to 30, and here it is %s", shown(raw))
			}
			s.sessions.Max = time.Duration(n) * 24 * time.Hour
		}
	}
	if raw, given := top["grants"]; given {
		gr, err := members(raw, "grants", grantMembers)
		if err != nil {
			return nil, err
		}
		if raw, given := gr["idle_days"]; given {
			n, err := countOf(raw, "grants.idle_days")
			if err != nil || n > 30 {
				return nil, fmt.Errorf("grants.idle_days is a whole number of days from 1 to 30, and here it is %s", shown(raw))
			}
			s.grants = time.Duration(n) * 24 * time.Hour
		}
	}
	if raw, given := top["signon"]; given {
		if s.signon, err = signOns(raw, s.connections); err != nil {
			return nil, err
		}
	}
	if raw, given := top["timezone"]; given {
		// A zone this machine knows, by its name: the database is given
		// it when it is opened. "Local" is the zone of whatever machine
		// the server stands on, and no zone of a database.
		if err := json.Unmarshal(raw, &s.timezone); err != nil || s.timezone == "" || s.timezone == "Local" {
			return nil, fmt.Errorf("timezone is the time zone of the database, as text such as \"Europe/Warsaw\", and here it is %s", shown(raw))
		}
		if _, err := time.LoadLocation(s.timezone); err != nil {
			return nil, fmt.Errorf("timezone is the time zone of the database, as the database of time zones names it, such as \"Europe/Warsaw\", and %s is not known", shown(raw))
		}
	}
	if raw, given := top["notify"]; given {
		tell, err := members(raw, "notify", notifyMembers)
		if err != nil {
			return nil, err
		}
		if raw, given := tell["push"]; given {
			var on bool
			if json.Unmarshal(raw, &on) != nil {
				return nil, fmt.Errorf("notify.push is true or false, and here it is %s", shown(raw))
			}
			s.noPush = !on
		}
		if raw, given := tell["push_services"]; given {
			if s.pushServices, err = hostList(raw, "notify.push_services"); err != nil {
				return nil, err
			}
			if len(s.pushServices) == 0 {
				return nil, fmt.Errorf("notify.push_services lists no host; leave it out for the usual four, or turn the phones off with \"push\": false")
			}
		}
		if raw, given := tell["mail"]; given {
			if s.mail, err = mailOf(raw); err != nil {
				return nil, err
			}
		}
	}
	if raw, given := top["analytics"]; given {
		an, err := members(raw, "analytics", engineMembers)
		if err != nil {
			return nil, err
		}
		s.analytics = true
		if raw, given := an["memory"]; given {
			if err := json.Unmarshal(raw, &s.engineMemory); err != nil || !engineMemoryForm.MatchString(s.engineMemory) {
				return nil, fmt.Errorf("analytics.memory is the most memory the analytical engine may take, as text such as \"4GB\" or \"512MB\", and here it is %s", shown(raw))
			}
		}
		if raw, given := an["threads"]; given {
			n, err := countOf(raw, "analytics.threads")
			if err != nil || n > 1024 {
				return nil, fmt.Errorf("analytics.threads is a whole number of threads from 1 to 1024, and here it is %s", shown(raw))
			}
			s.engineThreads = int(n)
		}
		if raw, given := an["folder"]; given {
			if err := json.Unmarshal(raw, &s.engineFolder); err != nil || s.engineFolder == "" {
				return nil, fmt.Errorf("analytics.folder is the folder the copy of a database on Postgres is kept in, as text, and here it is %s", shown(raw))
			}
		}
	}
	if raw, given := top["sandboxes"]; given {
		if s.sandboxes, err = sandboxesOf(raw); err != nil {
			return nil, err
		}
	}
	if s.mail != nil {
		// The secrets of the mail are found under one name, as a
		// connection's and a sign-on's are, and one name finds one secret.
		for name := range s.connections {
			if strings.EqualFold(name, mailSecrets) {
				return nil, fmt.Errorf("outbound.connections has %s, and notify.mail keeps its secrets under that name: one name finds one secret, so name the connection otherwise", name)
			}
		}
		for _, p := range s.signon {
			if strings.EqualFold(p.Name, mailSecrets) {
				return nil, fmt.Errorf("signon has %s, and notify.mail keeps its secrets under that name: one name finds one secret, so name the sign-on otherwise", p.Name)
			}
		}
	}
	return s, nil
}

// sandboxesOf reads how many sandboxes the server may make and where
// they stand (ADR-0137).
func sandboxesOf(raw []byte) (*sandboxSetting, error) {
	box, err := members(raw, "sandboxes", sandboxMembers)
	if err != nil {
		return nil, err
	}
	s := &sandboxSetting{}
	most, given := box["most"]
	if !given {
		return nil, errors.New(`sandboxes needs most, how many the server may have, such as {"most": 3}`)
	}
	n, err := countOf(most, "sandboxes.most")
	if err != nil || n > mostSandboxes {
		return nil, fmt.Errorf("sandboxes.most is a whole number of sandboxes from 1 to %d, and here it is %s", mostSandboxes, shown(most))
	}
	s.most = int(n)
	if raw, given := box["folder"]; given {
		if err := json.Unmarshal(raw, &s.folder); err != nil || strings.TrimSpace(s.folder) == "" {
			return nil, fmt.Errorf("sandboxes.folder is the folder the sandboxes are kept in, as text, and here it is %s", shown(raw))
		}
	}
	if raw, given := box["url"]; given {
		if err := json.Unmarshal(raw, &s.url); err != nil {
			s.url = ""
		}
		if _, err := newSandboxHosts(s.url, ""); err != nil {
			return nil, fmt.Errorf("sandboxes.url is the address of each sandbox, as text such as \"https://{name}-acme.fado.example\", and here it is %s: %v", shown(raw), err)
		}
	}
	return s, nil
}

// mostSandboxes is the most sandboxes a server may be given.
const mostSandboxes = 100

// mailOf reads how the server sends mail: who the mails are from, and
// either a sending service or a mail server of the client's own.
func mailOf(raw []byte) (*mailSetting, error) {
	one, err := members(raw, "notify.mail", mailMembers)
	if err != nil {
		return nil, err
	}
	m := &mailSetting{}
	text := func(member string) (string, bool, error) {
		raw, given := one[member]
		if !given {
			return "", false, nil
		}
		var v string
		if json.Unmarshal(raw, &v) != nil || strings.TrimSpace(v) == "" {
			return "", true, fmt.Errorf("notify.mail.%s is text, and here it is %s", member, shown(raw))
		}
		return strings.TrimSpace(v), true, nil
	}
	from, given, err := text("from")
	if err != nil {
		return nil, err
	}
	if !given {
		return nil, errors.New(`notify.mail needs from, who the mails are from, such as "FadoDB at Acme <fado@acme.example>"`)
	}
	if m.from, err = notify.ParseSender(from); err != nil {
		return nil, fmt.Errorf("notify.mail.from is %q: %v", from, err)
	}
	if m.service, _, err = text("service"); err != nil {
		return nil, err
	}
	if m.smtp, _, err = text("smtp"); err != nil {
		return nil, err
	}
	if m.user, _, err = text("user"); err != nil {
		return nil, err
	}
	switch {
	case m.service != "" && m.smtp != "":
		return nil, errors.New("notify.mail has service and smtp, and mail goes one way: give the sending service or the mail server, not both")
	case m.service == "" && m.smtp == "":
		return nil, errors.New(`notify.mail needs the way the mails go out: "service": "mailersend" for the sending service, or "smtp": "smtp.acme.example:587" for a mail server of your own`)
	case m.service != "" && m.service != mailService:
		return nil, fmt.Errorf("notify.mail.service is %q, and the sending service the server knows is %s", m.service, mailService)
	case m.service != "" && m.user != "":
		return nil, errors.New("notify.mail.user signs in to a mail server, and the sending service takes a key: leave user out")
	}
	if m.smtp != "" {
		host, port, err := net.SplitHostPort(m.smtp)
		n, perr := strconv.Atoi(port)
		if err != nil || host == "" || perr != nil || n < 1 || n > 65535 {
			return nil, fmt.Errorf(`notify.mail.smtp is the mail server and its port, such as "smtp.acme.example:587", and here it is %q`, m.smtp)
		}
	}
	return m, nil
}

// members reads a JSON object into its members. It refuses what is no
// object, a member written twice and, when known is given, a member that
// is not one of them.
func members(raw []byte, where string, known []string) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("%s is an object, written in braces, and here it is %s", where, shown(raw))
	}
	out := map[string]json.RawMessage{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%s does not read: %v", where, err)
		}
		name, _ := tok.(string)
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("%s does not read: %v", where, err)
		}
		if _, twice := out[name]; twice {
			return nil, fmt.Errorf("%s has %q twice", where, name)
		}
		if known != nil && !contains(known, name) {
			return nil, fmt.Errorf("%s has %q, which is no setting: it may have %s", where, name, strings.Join(known, ", "))
		}
		out[name] = value
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("%s does not read: %v", where, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("something follows %s", where)
	}
	return out, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// shown is a value of the file as a refusal shows it: its beginning.
func shown(raw []byte) string {
	text := strings.Join(strings.Fields(string(raw)), " ")
	if len(text) > 40 {
		text = text[:40] + "…"
	}
	return text
}

// hostList reads a list of hosts, each as package fado/outbound writes
// one. What a host may look like is that package's to say.
func hostList(raw []byte, where string) ([]string, error) {
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil || list == nil {
		return nil, fmt.Errorf(`%s is a list of hosts, such as ["hooks.acme.example"], and here it is %s`, where, shown(raw))
	}
	return list, nil
}

// proxyList reads the proxies in front of the server (ADR-0088, item
// 8): each an address, such as 127.0.0.1, or a range of them, such as
// 10.0.0.0/8.
func proxyList(raw []byte) ([]netip.Prefix, error) {
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil || list == nil {
		return nil, fmt.Errorf(`proxies is a list of the addresses of the proxies in front of the server, such as ["127.0.0.1"], and here it is %s`, shown(raw))
	}
	out := make([]netip.Prefix, 0, len(list))
	for _, text := range list {
		if p, err := netip.ParsePrefix(text); err == nil {
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(text)
		if err != nil || a.Zone() != "" {
			return nil, fmt.Errorf("proxies has %q, which is no address: write one such as 127.0.0.1 or ::1, or a range such as 10.0.0.0/8", text)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}

// connections reads the connections, each with its hosts. A connection
// has a name a definition can give it, and no two differ in case only:
// the secrets of a connection are kept under its name without regard to
// case, so two such connections would share them.
func connections(raw []byte) (map[string][]string, error) {
	named, err := members(raw, "outbound.connections", nil)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(named))
	for name := range named {
		names = append(names, name)
	}
	sort.Strings(names)
	out, seen := make(map[string][]string, len(named)), map[string]string{}
	for _, name := range names {
		if reason := model.NameReason(name); reason != "" {
			return nil, fmt.Errorf("outbound.connections has %q, which no definition can name: %s", name, reason)
		}
		if other, twice := seen[strings.ToUpper(name)]; twice {
			return nil, fmt.Errorf("outbound.connections has %s and %s, which differ in case only", other, name)
		}
		seen[strings.ToUpper(name)] = name
		if out[name], err = hostList(named[name], "outbound.connections."+name); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// lentList reads the connections the operator lends its secrets for
// (ADR-0134, item 1): each one of the connections, none twice.
func lentList(raw []byte, connections map[string][]string) ([]string, error) {
	var list []string
	if err := json.Unmarshal(raw, &list); err != nil || list == nil {
		return nil, fmt.Errorf(`outbound.lent is a list of connections, such as ["claude"], and here it is %s`, shown(raw))
	}
	for i, name := range list {
		if _, known := connections[name]; !known {
			return nil, fmt.Errorf("outbound.lent has %q, which is none of outbound.connections", name)
		}
		if contains(list[:i], name) {
			return nil, fmt.Errorf("outbound.lent has %q twice", name)
		}
	}
	return list, nil
}

// usageOf reads what is counted in the replies on a connection (ADR-0134,
// item 6): by connection, the path to the name of what was used and the
// path to each number; or the connection it is counted with, and nothing
// else (ADR-0141, items 1 to 3). What a path is, the store says.
func usageOf(raw []byte, connections map[string][]string) (map[string]store.UsageOf, error) {
	named, err := members(raw, "outbound.usage", nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]store.UsageOf, len(named))
	for name, raw := range named {
		where := "outbound.usage." + name
		if _, known := connections[name]; !known {
			return nil, fmt.Errorf("outbound.usage has %q, which is none of outbound.connections", name)
		}
		given, err := members(raw, where, usageMembers)
		if err != nil {
			return nil, err
		}
		var u store.UsageOf
		if raw, has := given["with"]; has {
			if err := json.Unmarshal(raw, &u.With); err != nil || u.With == "" {
				return nil, fmt.Errorf(`%s.with is the name of the connection this one is counted with, such as "model", and here it is %s`, where, shown(raw))
			}
			delete(given, "with")
			if len(given) > 0 {
				return nil, fmt.Errorf("%s has with and %s, and with stands alone: what is counted, what it costs and the limit are said once, in outbound.usage.%s", where, strings.Join(slices.Sorted(maps.Keys(given)), ", "), u.With)
			}
			out[name] = u
			continue
		}
		if raw, has := given["what"]; has {
			if err := json.Unmarshal(raw, &u.What); err != nil || u.What == "" {
				return nil, fmt.Errorf(`%s.what is the path to the name of what was used, such as "model", and here it is %s`, where, shown(raw))
			}
		}
		raw, has := given["counts"]
		if !has {
			return nil, fmt.Errorf(`%s needs counts, the path to each number by its name, such as {"tokens_in": "usage.input_tokens"}, or with, the connection it is counted with`, where)
		}
		paths, err := members(raw, where+".counts", nil)
		if err != nil {
			return nil, err
		}
		u.Counts = make(map[string]string, len(paths))
		for count, raw := range paths {
			var path string
			if err := json.Unmarshal(raw, &path); err != nil {
				return nil, fmt.Errorf(`%s.counts.%s is the path to a number, such as "usage.input_tokens", and here it is %s`, where, count, shown(raw))
			}
			u.Counts[count] = path
		}
		if raw, has := given["total"]; has {
			if u.Total, err = countNames(raw, where+".total"); err != nil {
				return nil, err
			}
		}
		if raw, has := given["cost"]; has {
			if u.Cost, err = costOf(raw, where+".cost"); err != nil {
				return nil, err
			}
		}
		if raw, has := given["limit"]; has {
			amount, err := figure(raw, where+".limit")
			if err != nil {
				return nil, err
			}
			u.Limit = &amount
		}
		if raw, has := given["most"]; has {
			amount, err := figure(raw, where+".most")
			if err != nil {
				return nil, err
			}
			u.Most = &amount
		}
		if raw, has := given["included"]; has {
			amount, err := figure(raw, where+".included")
			if err != nil {
				return nil, err
			}
			u.Included = &amount
		}
		out[name] = u
	}
	if err := store.CheckUsage(out); err != nil {
		return nil, fmt.Errorf("outbound.usage: %v", err)
	}
	return out, nil
}

// costOf reads what the replies on a connection cost (ADR-0138, item 1).
// What it says of a mistake names the place and never a figure: the rates
// are the operator's, and what a server writes is read by others (item 5).
func costOf(raw []byte, where string) (*store.UsageCost, error) {
	given, err := braced(raw, where, costMembers)
	if err != nil {
		return nil, err
	}
	c := &store.UsageCost{}
	if err := json.Unmarshal(given["name"], &c.Name); err != nil || c.Name == "" {
		return nil, fmt.Errorf(`%s.name is the name the cost is counted under, such as "cost"`, where)
	}
	if raw, has := given["per"]; has {
		if c.Per, err = figure(raw, where+".per"); err != nil {
			return nil, err
		}
		if c.Per <= 0 {
			return nil, fmt.Errorf("%s.per is how many a rate is for, a number above 0", where)
		}
	}
	if raw, has := given["size"]; has {
		if c.Size, err = countNames(raw, where+".size"); err != nil {
			return nil, err
		}
	}
	var rates []json.RawMessage
	if err := json.Unmarshal(given["rates"], &rates); err != nil || len(rates) == 0 {
		return nil, fmt.Errorf("%s.rates is a list of rates, each with what and each", where)
	}
	for i, raw := range rates {
		at := where + ".rates, rate " + strconv.Itoa(i+1)
		given, err := braced(raw, at, rateMembers)
		if err != nil {
			return nil, err
		}
		r := store.UsageRate{}
		if err := json.Unmarshal(given["what"], &r.What); err != nil || r.What == "" {
			return nil, fmt.Errorf(`%s: what is the name of what was used, or "*" for any other`, at)
		}
		if raw, has := given["from"]; has {
			if err := json.Unmarshal(raw, &r.From); err != nil || r.From == "" {
				return nil, fmt.Errorf(`%s: from is the first day it holds, written as "2027-03-01"`, at)
			}
		}
		if raw, has := given["over"]; has {
			if r.Over, err = figure(raw, at+": over"); err != nil {
				return nil, err
			}
		}
		each, err := braced(given["each"], at+": each", nil)
		if err != nil {
			return nil, err
		}
		r.Each = make(map[string]float64, len(each))
		for count, raw := range each {
			if r.Each[count], err = figure(raw, at+": "+count); err != nil {
				return nil, err
			}
		}
		c.Rates = append(c.Rates, r)
	}
	return c, nil
}

// braced reads the members of an object of the cost, without showing what
// stands there when it is none.
func braced(raw []byte, where string, known []string) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || raw[0] != '{' {
		return nil, fmt.Errorf("%s is an object, written in braces", where)
	}
	return members(raw, where, known)
}

// figure reads a number of 0 or more, without showing what stands there
// when it is none.
func figure(raw []byte, where string) (float64, error) {
	var n *float64
	if err := json.Unmarshal(raw, &n); err != nil || n == nil || *n < 0 {
		return 0, fmt.Errorf("%s is a number of 0 or more", where)
	}
	return *n, nil
}

// countNames reads a list of names of counts.
func countNames(raw []byte, where string) ([]string, error) {
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil || len(names) == 0 {
		return nil, fmt.Errorf(`%s is a list of names of counts, such as ["tokens_in", "tokens_out"]`, where)
	}
	return names, nil
}

// signOns reads the company sign-ons of the settings. A sign-on is
// named as a connection is, and never as one: its secret is found under
// its name, as a connection's is, and one name finds one secret.
func signOns(raw []byte, conns map[string][]string) ([]signon.Provider, error) {
	named, err := members(raw, "signon", nil)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(named))
	for name := range named {
		names = append(names, name)
	}
	sort.Strings(names)
	var out []signon.Provider
	seen := map[string]string{}
	for _, name := range names {
		if reason := model.NameReason(name); reason != "" {
			return nil, fmt.Errorf("signon has %q, which is no name: %s", name, reason)
		}
		if other, twice := seen[strings.ToUpper(name)]; twice {
			return nil, fmt.Errorf("signon has %s and %s, which differ in case only", other, name)
		}
		seen[strings.ToUpper(name)] = name
		for conn := range conns {
			if strings.EqualFold(conn, name) {
				return nil, fmt.Errorf("signon.%s has the name of a connection, and one name finds one secret: name it otherwise", name)
			}
		}
		where := "signon." + name
		one, err := members(named[name], where, signonMembers)
		if err != nil {
			return nil, err
		}
		p := signon.Provider{Name: name}
		for member, into := range map[string]*string{"label": &p.Label, "issuer": &p.Issuer, "client_id": &p.ClientID} {
			if raw, given := one[member]; given {
				if json.Unmarshal(raw, into) != nil || *into == "" {
					return nil, fmt.Errorf("%s.%s is text, and here it is %s", where, member, shown(raw))
				}
			}
		}
		if p.Issuer == "" || p.ClientID == "" {
			return nil, fmt.Errorf("%s needs issuer and client_id, as the company's provider gives them", where)
		}
		if err := signon.CheckIssuer(p.Issuer); err != nil {
			return nil, fmt.Errorf("%s.issuer is %q: %v", where, p.Issuer, err)
		}
		if raw, given := one["company_emails"]; given {
			if json.Unmarshal(raw, &p.CompanyEmails) != nil {
				return nil, fmt.Errorf("%s.company_emails is true or false, and here it is %s", where, shown(raw))
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// countOf reads a limit that is a whole number above zero.
func countOf(raw []byte, where string) (int64, error) {
	n, err := strconv.ParseInt(string(bytes.TrimSpace(raw)), 10, 64)
	if err != nil || n < 1 || n > 1<<40 {
		return 0, fmt.Errorf("%s is a whole number above zero, and here it is %s; leave it out for the usual", where, shown(raw))
	}
	return n, nil
}

// secondsOf reads a limit of time in seconds, which may have a
// fraction.
func secondsOf(raw []byte, where string) (time.Duration, error) {
	return secondsUpTo(raw, where, longestCommand)
}

// secondsUpTo reads a time as secondsOf does, at most longest.
func secondsUpTo(raw []byte, where string, longest time.Duration) (time.Duration, error) {
	secs, err := strconv.ParseFloat(string(bytes.TrimSpace(raw)), 64)
	if err != nil || secs <= 0 || secs > longest.Seconds() {
		return 0, fmt.Errorf("%s is a number of seconds above zero and at most %d, and here it is %s; leave it out for the usual", where, int(longest.Seconds()), shown(raw))
	}
	d := time.Duration(secs * float64(time.Second))
	if d < time.Millisecond {
		return 0, fmt.Errorf("%s is at least a millisecond, and here it is %s", where, shown(raw))
	}
	return d, nil
}
