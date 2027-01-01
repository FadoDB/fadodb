package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/fado/httpdoor"
	"github.com/FadoDB/fadodb/fado/notify"
	"github.com/FadoDB/fadodb/fado/outbound"
	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/server"
	"github.com/FadoDB/fadodb/internal/signon"
	"github.com/FadoDB/fadodb/internal/store"
)

const serveUsage = `fadodb serve - serve a database over HTTP

Usage:
  fadodb serve FILE [flags]

Serves the database at FILE, which fadodb init made, to callers who
send a key of a user of the database. FILE may be the address of a
database on Postgres instead:

  POST /v1/<command>     a command, its object as the body
  POST /v1/subscribe     the stream of changes: a reply that stays open
                         and tells the caller of every event it may
                         read of
  POST /v1/in/<inlet>    a message from outside, which proves itself
                         and carries no key; only when the settings
                         have inbound
  POST /v1/blobs         a file, put
  GET  /v1/file          a file, read through its document
  GET  /v1/bundle        a class, its words and its formulas, for a
                         page that keeps it in the browser's cache
  GET  /v1/health        that the server answers, for anybody
  GET  /v1/metrics       its counts, for a database administrator, in
                         the text form Prometheus reads
  GET  /...              the pages of a face, when --pages names their
                         folder

Told nothing, it listens on this machine only, at 127.0.0.1:8080.

  --listen ADDR      where it listens, such as 127.0.0.1:8080 or :8443
  --tls-cert FILE    the certificate it shows, with --tls-key
  --tls-key FILE     the key of the certificate
  --plain-http       it listens beyond this machine without a
                     certificate, because something in front of it
                     encrypts: a proxy, or the network of a container
  --settings FILE    the settings, a JSON file: the hosts the actions
                     of the database may call, and how much the server
                     takes on
  --secrets-dir DIR  where the secrets of the connections are: the
                     secret token of the connection slack is the file
                     DIR/slack/token
  --pages DIR        the folder of a face, whose files the server hands
                     out at its own address: FadoDB Workshop's, or one
                     of your own; a conversation.html in it is the page
                     the door for agents shows a document on, and a
                     links.json says where a document opens, so that
                     with the setting url every answer gives its link
  --sql-reader ADDR  for a database on Postgres: the address of the
                     second user of Postgres that the read-only SQL
                     command reads as, which may read nothing else

A key travels with every request, so the server refuses to listen
beyond this machine in the clear unless --plain-http says that it may.
While it serves, the server holds the database alone. It writes one
line for each request to standard error, and stops when it is told to
(an interrupt), ending its streams and letting the commands that run
end first.

Told nothing, the actions of the database call no host. The settings
list the hosts they may call:

  {
    "outbound": {
      "hosts": ["hooks.acme.example"],
      "connections": {"slack": ["slack.com"],
                      "claude": ["api.anthropic.com"]},
      "request_seconds": 60,
      "lent": ["claude"],
      "usage": {
        "claude": {
          "what": "model",
          "counts": {"tokens_in": "usage.input_tokens",
                     "tokens_out": "usage.output_tokens"},
          "total": ["tokens_in", "tokens_out"],
          "cost": {
            "name": "points", "per": 1000,
            "rates": [{"what": "*", "each": {"tokens_in": 7,
                                             "tokens_out": 11}}]
          },
          "limit": 500, "most": 900, "included": 300
        }
      }
    },
    "limits": {
      "request_bytes": 16777216,
      "command_seconds": 30,
      "commands": 64,
      "streams": 256
    },
    "inbound": {
      "message_bytes": 1048576,
      "messages": 16,
      "keep_days": 30,
      "mail_domains": ["in.acme.example"]
    },
    "logs": {
      "keep_months": {"reads": 24, "refusals": 24,
                      "sign_ins": 12, "usage": 36}
    },
    "url": "https://fado.acme.example",
    "proxies": ["127.0.0.1"],
    "sessions": {
      "idle_hours": 8,
      "days": 30
    },
    "grants": {
      "idle_days": 30
    },
    "signon": {
      "microsoft": {
        "label": "Sign in with Microsoft",
        "issuer": "https://login.microsoftonline.com/TENANT/v2.0",
        "client_id": "3f2a7c90-0000-4000-8000-000000000000",
        "company_emails": true
      }
    },
    "analytics": {
      "memory": "2GB",
      "threads": 8,
      "folder": "/var/lib/fadodb/copies"
    },
    "timezone": "Europe/Warsaw",
    "notify": {
      "push": true,
      "push_services": ["fcm.googleapis.com", ".push.apple.com"],
      "mail": {
        "from": "FadoDB at Acme <fado@acme.example>",
        "service": "mailersend"
      }
    },
    "sandboxes": {
      "most": 3,
      "folder": "/srv/fado/acme/sandboxes",
      "url": "https://{name}-fado.acme.example"
    }
  }

Told nothing, the server takes no message from outside. With inbound
in the settings, even an empty one, it takes them at the inlets of its
database, each at POST /v1/in/<inlet>.

A secret is never in the settings. Without --secrets-dir, or when the
file is not there, the secret token of the connection slack is read
from the environment, as FADODB_SECRET_SLACK__TOKEN. A secret is read
again for every request, so it is changed without a restart.

The member lent names the connections you lend the server's secrets
for. An administrator may then set the organisation's own secret, which
is kept apart in DIR/.own, and say with set_connection which of the two
the requests go with. It needs --secrets-dir. The member usage says
what to count in the replies on a connection: the path to the name of
what was used, and the path to each number. The database then keeps a
row for every reply, and the command usage adds them up. A connection
with {"with": "claude"} in its place is counted as claude is, at the
same rates, and the two share one limit. Where you give rates, most is
the highest limit an administrator may set for a month, and included
how much of a month you give, which they are told and which stops
nothing.

The member analytics is for the program with the analytical engine,
fadodb, which keeps a copy of the documents beside the database for
the questions that read everything: the most memory the engine may
take, 2GB when it is not given, and its threads, one for each core.
The program without the engine, fadodb-core, refuses settings that
have it.

The member logs says how many months a log is kept: of what was read
past a rule (reads), of what was refused (refusals), of the sign-ins
(sign_ins) and of what requests used (usage). A month goes once all of
it is older, and what went is written down. A log that is not named is
kept for good, and so are the changes of the documents, always.

The member timezone is the time zone of the database, by which the
schedules of its classes go: "daily at 03:00" is three in the night
there. The database keeps it, so it is given once; a database that was
never given one is in UTC.

People sign in on the server's own pages, at /auth/signin, and their
browser keeps a session (8 hours unused, 30 days at most; sessions
makes both shorter). url is the address people reach the server at:
without it they sign in on this machine only. Behind a proxy,
proxies names its addresses, and a sign-in is recorded at the address
the proxy read in X-Forwarded-For. A person adds their first passkey
with an invitation, made on the machine with fadodb user invite, and
signs in with it. signon offers a company's sign-on (OpenID Connect:
Microsoft, Google and others); its secret client_secret is found as a
connection's is, as FADODB_SECRET_MICROSOFT__CLIENT_SECRET.

A client a person allows is given passes by OAuth, which the server
describes at /.well-known/oauth-authorization-server: an agent known
by the document it publishes, as Claude is, and the faces and apps an
administrator adds with the command add_client. A grant ends when no
pass was renewed for 30 days; grants makes it shorter.

The server has no pages of a face of its own. With --pages it hands
out the files of a folder at the root of its address, index.html
first, to GET and HEAD: pages, style sheets, scripts, data, pictures
and fonts, and nothing whose name begins with a dot. Its own addresses,
/v1/, /auth/, /mcp and /.well-known/, always come first. A script of
such a page sends commands with the session of whoever is signed in,
so the folder is yours to answer for, as this program and its settings
are. Every file is sent with one header that is not yours to change: a
page loads script, style, pictures and fonts from the server alone and
calls the server alone.

The server tells people what waits for them. A rule's Send to the phone
reaches the phones people added on the people's page, through the push
services of their makers: Google's, Mozilla's, Apple's and Microsoft's,
the only hosts the server calls without being told a host. "notify":
{"push": false} turns it off, and the pages then offer no phone;
"push_services" names other push services in place of the four.

Send mail goes out once "notify" has "mail": who the mails are "from",
and one way out. "service": "mailersend" sends through the sending
service MailerSend, with the key of your account as the secret key of
mail (FADODB_SECRET_MAIL__KEY). "smtp": "smtp.acme.example:587" sends
through a mail server of your own, encrypted, and with "user" it signs
in with the secret password of mail. Send SMS, Send Slack, Send Teams
and Send Google Chat are not set up on any server yet: their actions
run, reach nobody and say so.

With sandboxes in the settings the server makes sandboxes of its own
database, "most" of them at most: a second database each, where a
change is tried and reaches nobody. The first, named sandbox, is there
from the start; a designer makes another with make_sandbox. Each has an
address of its own, which "url" gives, {name} being the name of the
sandbox: the names must reach this server, and its certificate cover
them. A server reached from this machine alone needs no url: its
sandboxes are at http://NAME.localhost and its port. Their files are in
"folder", beside the database when it is not given: back them up with
it. Each sandbox runs as a program of its own, which the server starts
when somebody opens it and ends when nobody used it for 30 minutes. A
sandbox sends nothing outside and takes no message.

The server runs no Go function of yours: an action is the engine's own,
one of the six that tell people, or a request the server sends.
`

// documentOptions are how the server reads a client's document: from
// the network outside alone. A test lets it read one from this machine.
var documentOptions = signon.DocumentOptions{}

// defaultListen is where the server listens when it is told nothing:
// this machine only (ADR-0059, item 2).
const defaultListen = "127.0.0.1:8080"

// What the server says, when it starts, of telling people (ADR-0118,
// item 12): which channels it is set up for.
const (
	tellsPhones = "it sends to the phones people add, through the push services of their makers; mail, SMS, Slack, Teams and Google Chat are not set up"
	tellsNobody = "it tells people nothing: the settings turn Send to the phone off, and no other channel is set up"
)

// tellsLine is that line for a server: what it sends, how, and which
// channels are not set up.
func tellsLine(phones bool, m *mailSetting) string {
	switch {
	case m == nil && phones:
		return tellsPhones
	case m == nil:
		return tellsNobody
	}
	how := "through MailerSend"
	if m.service == "" {
		how = "through the mail server " + m.smtp
	}
	line := "it sends mail " + how + ", from " + m.from.Email
	if phones {
		line = "it sends to the phones people add, through the push services of their makers, and mail " + how + ", from " + m.from.Email
	}
	line += "; SMS, Slack, Teams and Google Chat are not set up"
	if !phones {
		line += ", and the settings turn Send to the phone off"
	}
	return line
}

// stopWithin is how long the commands that run are given to end when
// the server is told to stop (ADR-0059, item 10).
const stopWithin = 10 * time.Second

// runServe is "fadodb serve FILE". It serves until ctx ends, which an
// interrupt of the program does. ready, when given, is told where the
// server listens once it does.
func runServe(ctx context.Context, args []string, stdout, stderr io.Writer, ready func(addr string)) int {
	const name = "fadodb serve"
	fs := flags(name)
	listen := fs.String("listen", defaultListen, "")
	cert := fs.String("tls-cert", "", "")
	key := fs.String("tls-key", "", "")
	plain := fs.Bool("plain-http", false, "")
	settingsFile := fs.String("settings", "", "")
	secretsDir := fs.String("secrets-dir", "", "")
	pagesDir := fs.String("pages", "", "")
	sqlReader := fs.String("sql-reader", "", "")
	rest, err := parse(fs, args)
	if err != nil {
		return asked(name, serveUsage, err, stderr)
	}
	if len(rest) != 1 {
		return asked(name, serveUsage, errors.New("give the file of the database to serve"), stderr)
	}
	path := rest[0]
	if (*cert == "") != (*key == "") {
		return asked(name, serveUsage, errors.New("a certificate needs both --tls-cert and --tls-key"), stderr)
	}
	encrypted := *cert != ""
	if encrypted && *plain {
		return asked(name, serveUsage, errors.New("--plain-http says the server sends in the clear, and a certificate was given"), stderr)
	}
	// A key never travels in the clear by accident (item 3).
	if !encrypted && !*plain && !thisMachineOnly(*listen) {
		fmt.Fprintf(stderr, "%s: listening at %s without a certificate would send every key in the clear beyond this machine\n"+
			"  give the server a certificate:        --tls-cert FILE --tls-key FILE\n"+
			"  or say that something in front encrypts: --plain-http\n"+
			"  or listen on this machine only:          --listen %s\n", name, *listen, defaultListen)
		return 2
	}
	// What the operator tells the server beyond its flags (item 4). A
	// mistake in it is found now, before anything is opened.
	told := &settings{}
	if *settingsFile != "" {
		if told, err = readSettings(*settingsFile); err != nil {
			fmt.Fprintf(stderr, "%s: the settings %s: %v\n", name, *settingsFile, err)
			return 2
		}
	}
	if *secretsDir != "" {
		if info, err := os.Stat(*secretsDir); err != nil || !info.IsDir() {
			fmt.Fprintf(stderr, "%s: there is no directory of secrets at %s\n", name, *secretsDir)
			return 2
		}
	}
	// The pages of a face, when the operator names their folder
	// (ADR-0073). A folder that is not there, or has no first page, is
	// found now too. Its requests are told as every other is, once the
	// log is there.
	var report func(httpdoor.Request)
	var folder *server.Folder
	if *pagesDir != "" {
		if folder, err = server.NewFolder(*pagesDir, func(r httpdoor.Request) {
			if report != nil {
				report(r)
			}
		}); err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return 2
		}
		defer folder.Close()
	}
	// The database is opened with no Go function: the server runs none
	// (item 6). It sends requests only when the settings list a host,
	// and only to the hosts they list (items 2 and 4).
	opened := fado.Options{Users: true, Alone: name, Inbound: told.inbound, InletKeepDays: told.keepDays, KeepLogs: told.keepLogs, InletMailDomains: told.mailDomains, TimeZone: told.timezone}
	// Where a document opens for people (ADR-0111): the folder of pages
	// says it, and the settings say the server's address.
	links, linked, err := documentLinks(*pagesDir, told.url)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 2
	}
	opened.Links = links
	kept := &secrets{dir: *secretsDir, env: os.LookupEnv}
	if told.calls() {
		if opened.Outbound, err = outbound.Allow(outbound.Options{Hosts: told.hosts, Connections: told.connections, Timeout: told.requestTime}); err != nil {
			fmt.Fprintf(stderr, "%s: the settings %s: %v\n", name, *settingsFile, err)
			return 2
		}
		opened.Secrets = kept.find
	}
	if told.inbound {
		// A message proves who sent it with a secret of its inlet's
		// connection (ADR-0065, item 3).
		opened.Secrets = kept.find
	}
	if *secretsDir != "" && opened.Secrets != nil {
		// An administrator sets a secret of a connection with set_secret,
		// into the directory the server reads (ADR-0126, item 2).
		opened.SetSecret = kept.set
	}
	if len(told.lent) > 0 {
		// The organisation's own secrets of a lent connection are kept in
		// the directory, beside the operator's (ADR-0134, item 1).
		if *secretsDir == "" {
			fmt.Fprintf(stderr, "%s: the settings %s lend the secrets of %s, and the organisation's own are kept in the directory of secrets: name one with --secrets-dir\n", name, *settingsFile, strings.Join(told.lent, ", "))
			return 2
		}
		opened.Lent = told.lent
	}
	if *secretsDir != "" {
		// Given with no lent connection too: what an administrator chose
		// stays chosen when the operator lends no more (item 4).
		opened.OwnSecret, opened.SetOwnSecret, opened.RemoveOwnSecret = kept.own, kept.setOwn, kept.removeOwn
	}
	opened.Usage = told.usage
	// The server tells people what waits for them (ADR-0118): it carries
	// out Send to the phone, through the push services alone, unless the
	// settings turn it off. These are the server's own functions, the
	// only ones it runs.
	var tells *notify.Notifier
	var sends notify.Options
	if !told.noPush {
		services := told.pushServices
		if services == nil {
			services = notify.PushServices()
		}
		pushes, err := outbound.Allow(outbound.Options{Hosts: services, Timeout: told.requestTime})
		if err != nil {
			fmt.Fprintf(stderr, "%s: the settings %s: notify.push_services: %v\n", name, *settingsFile, err)
			return 2
		}
		if strings.HasPrefix(told.url, "https://") {
			sends.Contact = told.url
		}
		sends.Push, opened.PushServices = pushes, services
	}
	// Send mail goes out the way the settings say (item 12): through the
	// sending service, which is the one more host the server then calls,
	// or through a mail server of the client's own. Its secret is found
	// at each mail, as a connection's is.
	if m := told.mail; m != nil {
		found := func(ctx context.Context) (string, error) { return kept.find(ctx, mailSecrets, m.secret()) }
		if m.service != "" {
			service, err := outbound.Allow(outbound.Options{Hosts: []string{notify.MailerSendHost}, Timeout: told.requestTime})
			if err != nil {
				fmt.Fprintf(stderr, "%s: the settings %s: notify.mail: %v\n", name, *settingsFile, err)
				return 2
			}
			sends.Mail = notify.MailerSend(service, found, m.from)
		} else {
			o := notify.SMTPOptions{Addr: m.smtp, User: m.user, From: m.from, Timeout: told.requestTime}
			if m.user != "" {
				o.Password = found
			}
			sends.Mail = notify.SMTP(o)
		}
	}
	if told.inbound && sends.Mail != nil {
		// A test of an inlet sends its email through the server's own
		// mail (ADR-0126, item 5).
		mailer := sends.Mail
		opened.SendTestMail = func(ctx context.Context, to, subject, text string) error {
			return mailer.Send(ctx, &notify.Letter{To: to, Subject: subject, Text: text})
		}
	}
	if told.inbound && told.url != "" {
		// A test of an inlet sends its message to the server's own
		// public address, through everything a sender's passes
		// (ADR-0126, item 4).
		opened.SendToSelf = sendToSelf(told.url, told.requestTime)
	}
	if sends.Push != nil || sends.Mail != nil {
		tells = notify.New(sends)
		opened.Actions = tells.Actions()
		// The administrators are told when a month comes near the limit of
		// a connection, and when it reaches it (ADR-0147, item 6).
		opened.LimitNews = tells.Limit
	}
	// The analytical engine of the program (ADR-0089): a server built
	// with it keeps a copy of its documents for the questions that read
	// everything. A program built without it cannot do what settings
	// that name it ask.
	switch {
	case makeEngine != nil:
		memory := told.engineMemory
		if memory == "" {
			memory = defaultEngineMemory
		}
		opened.Analytics = makeEngine(memory, told.engineThreads, told.engineFolder)
	case told.analytics:
		fmt.Fprintf(stderr, "%s: the settings %s name the analytical engine, and this program is built without it\n", name, *settingsFile)
		return 2
	}
	if code, stop := missing(name, path, stderr); stop {
		return code
	}
	// The copy of a database on Postgres is kept in a folder the
	// settings name; one that is not there is found now.
	if store.OnPostgres(path) && told.engineFolder != "" {
		if info, err := os.Stat(told.engineFolder); err != nil || !info.IsDir() {
			fmt.Fprintf(stderr, "%s: the settings %s: analytics.folder names %s, and there is no folder there\n", name, *settingsFile, told.engineFolder)
			return 2
		}
	}
	// The user the read-only SQL endpoint reads as, for a database on
	// Postgres (ADR-0104, item 33).
	opened.SQLReader = *sqlReader
	// The sandboxes the server makes of its database (ADR-0137): how many
	// is the operator's, and each has an address of its own, which has a
	// usual one only where people reach the server at this machine alone.
	var boxes *sandboxKeeper
	if told.sandboxes != nil {
		if store.OnPostgres(path) {
			fmt.Fprintf(stderr, "%s: the settings %s have sandboxes, and a server makes them of a database in a file, not of one on Postgres; make one with fadodb sandbox new, or leave the member out\n", name, *settingsFile)
			return 2
		}
		if told.sandboxes.url == "" && !hereAlone(told.url, *listen) {
			fmt.Fprintf(stderr, "%s: the settings %s have sandboxes, and people reach this server from other machines: give sandboxes.url, the address of each, such as \"https://{name}-acme.fado.example\"\n", name, *settingsFile)
			return 2
		}
		stderr = &oneAtATime{w: stderr}
		if boxes, err = newSandboxKeeper(path, told, *pagesDir, stderr); err != nil {
			fmt.Fprintf(stderr, "%s: the settings %s: sandboxes: %v\n", name, *settingsFile, err)
			return 1
		}
		opened.Sandboxes = boxes
	}
	if len(told.keepLogs) > 0 {
		// Told from beside the requests, whose lines go to the same place.
		stderr = &oneAtATime{w: stderr}
		opened.KeepLogsFailed = func(err error) {
			fmt.Fprintf(stderr, "%s: entries of the logs that are past their time are still there, and are tried again in an hour: %v\n", name, err)
		}
	}

	db, err := fado.Open(path, opened)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	defer db.Close()
	if boxes != nil {
		defer boxes.stop()
	}
	if tells != nil {
		tells.Serve(db)
	}
	// Every request is told once, when it was answered: it gets its line
	// and is counted (item 9).
	log := &requestLog{w: stderr}
	counted := newMetrics(version, time.Now())
	report = func(r httpdoor.Request) {
		log.write(r)
		counted.record(r)
	}
	// People sign in on the server's own pages, and a page of the server
	// sends commands with its session; everybody else sends a key
	// (ADR-0071).
	var signOn server.SignOn
	if len(told.signon) > 0 {
		set, err := signon.New(signon.Options{Providers: told.signon, Secret: func(ctx context.Context, provider string) (string, error) {
			return kept.find(ctx, provider, "client_secret")
		}})
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return 2
		}
		signOn = set
	}
	// A sign-in that was not asked to go back to a page ends in the
	// product: the home page of the folder of pages, when it has one.
	// A server with no page of its own ends it on the account page.
	var home string
	if *pagesDir != "" {
		if _, err := os.Stat(filepath.Join(*pagesDir, "index.html")); err == nil {
			home = "/"
		}
	}
	// Clients are given passes by OAuth (ADR-0071, item 6): the ones an
	// administrator added, and the ones known by the document they
	// publish, as Claude is.
	pages, err := server.NewPages(db, server.PagesOptions{URL: told.url, Lengths: told.sessions, Report: report, SignOn: signOn,
		Documents: signon.NewDocuments(documentOptions), Unused: told.grants, Proxies: told.proxies, Home: home})
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	who := pages.Who(httpdoor.Keys(db))
	// The door for agents at the server itself, at /mcp (ADR-0064, item
	// 1): a pass for it comes by OAuth, and a key works as at /v1/.
	door, err := httpdoor.New(db, httpdoor.Options{Who: who, Limits: told.limits, Report: report, Inbound: told.inbound,
		Agents: true, Version: version, Origin: pages.Origin, Page: conversationPage(*pagesDir), URL: told.url,
		Sandboxes: boxes != nil && db.SandboxOf() == ""})
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	scheme := "http"
	if encrypted {
		scheme = "https"
	}
	if db.SandboxOf() != "" {
		// A sandbox makes none, whatever the settings say.
		boxes = nil
	}
	if boxes != nil {
		if err := boxes.serving(told.sandboxes.url, told.url, scheme, ln.Addr().String()); err != nil {
			ln.Close()
			fmt.Fprintf(stderr, "%s: the addresses of the sandboxes: %v\n", name, err)
			return 1
		}
	}
	srv := &http.Server{
		Handler: &served{db: db, door: door, pages: pages, folder: folder, path: path, who: who, metrics: counted, report: report, sandboxes: boxes},
		// A caller that connects and says nothing is not waited for
		// forever. A body and a reply have no limit of time here: a
		// large file takes as long as its line allows.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	fmt.Fprintf(stderr, "%s: serving %s at %s://%s\n", name, store.Shown(path), scheme, ln.Addr())
	if of := db.SandboxOf(); of != "" {
		fmt.Fprintf(stderr, "%s: it is a sandbox of %s, and whoami says so to every caller\n", name, of)
	}
	fmt.Fprintf(stderr, "%s: %s\n", name, tellsLine(!told.noPush, told.mail))
	if m := told.mail; m != nil && m.secret() != "" {
		if _, err := kept.find(ctx, mailSecrets, m.secret()); err != nil {
			fmt.Fprintf(stderr, "%s: Send mail reads the secret %s of %s, and %v: no mail is sent until the secret is there\n", name, m.secret(), mailSecrets, err)
		}
	}
	if opened.Analytics != nil {
		if st := db.CopyState(); st.Kept {
			where := "beside the database"
			if store.OnPostgres(path) {
				where = "in the folder " + told.engineFolder
			}
			fmt.Fprintf(stderr, "%s: it keeps a copy of the documents for the questions that read everything, %s\n", name, where)
		} else {
			fmt.Fprintf(stderr, "%s: it keeps no copy of the documents, and answers every question by the store: %v\n", name, st.Err)
		}
	}
	if users, err := db.Users(ctx, fado.UserFilter{}, onTheMachine); err == nil && len(users) == 0 {
		fmt.Fprintf(stderr, "%s: the database has no user yet, so nobody can call it. Stop the server and make the first:\n"+
			"  fadodb user add olga --kind person --system administrators --db %s\n  fadodb user invite olga --db %s\n", name, path, path)
	}
	signIn := told.url
	if signIn == "" {
		signIn = scheme + "://" + ln.Addr().String()
		if !thisMachineOnly(*listen) {
			signIn = ""
		}
	}
	if signIn != "" {
		fmt.Fprintf(stderr, "%s: people sign in at %s%s\n", name, strings.TrimSuffix(signIn, "/"), server.PageSignIn)
		fmt.Fprintf(stderr, "%s: agents connect at %s%s\n", name, strings.TrimSuffix(signIn, "/"), server.AddressAgents)
		for _, p := range told.signon {
			if _, err := kept.find(ctx, p.Name, "client_secret"); err != nil {
				fmt.Fprintf(stderr, "%s: the sign-on %s reads the secret client_secret, and %v: nobody signs in with it until the secret is there\n", name, p.Name, err)
			}
		}
	} else {
		fmt.Fprintf(stderr, "%s: nobody signs in on a page: give the settings the address people reach the server at, url\n", name)
	}
	if folder != nil {
		for _, line := range handingOut(folder, *pagesDir, signIn) {
			fmt.Fprintf(stderr, "%s: %s\n", name, line)
		}
		switch {
		case opened.Links.Document != "":
			fmt.Fprintf(stderr, "%s: every answer that holds a document gives its link, as %s\n", name, opened.Links.Document)
		case linked:
			phones := ""
			if !told.noPush {
				phones = "; a message to a phone opens the document all the same, from the page the phone was added on"
			}
			fmt.Fprintf(stderr, "%s: the folder of pages says where a document opens, in %s, and the settings give no url: no answer gives a link%s\n", name, linksFileName, phones)
		}
	}
	fmt.Fprintf(stderr, "%s: %s\n", name, told.mayCall())
	connections, err := db.Connections(ctx, onTheMachine)
	if err != nil {
		fmt.Fprintf(stderr, "%s: whose secrets the connections go with does not read: %v\n", name, err)
	}
	find := reader(connections, kept)
	for _, line := range waiting(db.Actions(), find) {
		fmt.Fprintf(stderr, "%s: %s\n", name, line)
	}
	for _, line := range taking(db.Inlets(), told.inbound, find) {
		fmt.Fprintf(stderr, "%s: %s\n", name, line)
	}
	if boxes != nil {
		fmt.Fprintf(stderr, "%s: it makes sandboxes of its database, at most %d, each at %s, in the folder %s\n", name, boxes.most, boxes.Address("NAME"), boxes.folder)
		boxes.first(ctx, db)
	}
	if ready != nil {
		ready(ln.Addr().String())
	}

	failed := make(chan error, 1)
	go func() {
		if encrypted {
			failed <- srv.ServeTLS(ln, *cert, *key)
		} else {
			failed <- srv.Serve(ln)
		}
	}()
	select {
	case err := <-failed:
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	case <-ctx.Done():
	}
	// Told to stop: no new request is taken, the streams of changes are
	// ended, each told why (ADR-0058, item 7), the commands that run
	// end, and the database is closed (item 10).
	fmt.Fprintf(stderr, "%s: stopping\n", name)
	door.EndStreams()
	if boxes != nil {
		boxes.stop()
	}
	within, cancel := context.WithTimeout(context.Background(), stopWithin)
	defer cancel()
	if err := srv.Shutdown(within); err != nil {
		fmt.Fprintf(stderr, "%s: some requests did not end within %s and were cut: %v\n", name, stopWithin, err)
		_ = srv.Close()
	}
	if err := db.Close(); err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return 1
	}
	fmt.Fprintf(stderr, "%s: stopped\n", name)
	return 0
}

// mayCall says, in a line, what the actions of the database may call.
func (s *settings) mayCall() string {
	if !s.calls() {
		return "its actions may call no host; the settings list the hosts they may call (--settings)"
	}
	var parts []string
	if len(s.hosts) > 0 {
		parts = append(parts, strings.Join(s.hosts, ", "))
	}
	names := make([]string, 0, len(s.connections))
	for name := range s.connections {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		hosts := strings.Join(s.connections[name], ", ")
		if hosts == "" {
			hosts = "no host"
		}
		parts = append(parts, "over the connection "+name+", "+hosts)
	}
	said := "its actions may call " + strings.Join(parts, "; ")
	if s.requestTime > 0 {
		said += "; a request waits at most " + strconv.FormatFloat(s.requestTime.Seconds(), 'f', -1, 64) + " seconds for its answer"
	}
	if len(s.lent) > 0 {
		said += "; its secrets are lent for " + strings.Join(s.lent, ", ")
	}
	if len(s.usage) > 0 {
		counted := make([]string, 0, len(s.usage))
		for name := range s.usage {
			counted = append(counted, name)
		}
		sort.Strings(counted)
		said += "; what is used is counted over " + strings.Join(counted, ", ")
		// That it costs something, and never what (ADR-0138, item 5).
		var costed []string
		for _, name := range counted {
			if s.usage[name].Cost != nil {
				costed = append(costed, name)
			}
		}
		if len(costed) > 0 {
			said += ", and what it costs over " + strings.Join(costed, ", ")
		}
		for _, name := range counted {
			if with := s.usage[name].With; with != "" {
				said += "; " + name + " is counted with " + with + ", and they share one limit"
			}
		}
	}
	return said
}

// taking says what the server does with messages from outside
// (ADR-0065, item 8): nothing of them when it takes none and the
// database has no inlet; which inlets it takes them at; and, a line
// each, the inlets it cannot act on as it was started, so that the
// operator learns it now and not from a sender that was turned away.
func taking(inlets []fado.InletInfo, inbound bool, find secretReader) []string {
	if len(inlets) == 0 {
		if inbound {
			return []string{"it takes messages from outside, and the database has no inlet yet; an administrator defines one with define_inlet"}
		}
		return nil
	}
	names := make([]string, len(inlets))
	for i, in := range inlets {
		names[i] = in.Name
	}
	if !inbound {
		return []string{"the database has inlets, and this server takes no messages from outside: " + strings.Join(names, ", ") +
			". The settings turn it on, with the member inbound (--settings)"}
	}
	lines := []string{"it takes messages from outside at /v1/in/<inlet>, for " + strings.Join(names, ", ")}
	for _, in := range inlets {
		switch {
		case !in.Available:
			lines = append(lines, "the inlet "+in.Name+" takes no message: "+in.Why)
		default:
			if _, err := find(context.Background(), in.Connection, in.Proof.Secret); err != nil {
				lines = append(lines, "the inlet "+in.Name+" proves its messages with the secret "+in.Proof.Secret+" of the connection "+in.Connection+", and "+err.Error()+": no message is taken until the secret is there")
			}
		}
	}
	return lines
}

// waiting says which actions of the database this server cannot run as
// it was started, a line for each reason, so that the operator learns
// it now and not from an action that died: an action that is a Go
// function (ADR-0059, item 6), one whose connection the settings do
// not have, and one whose secret is in neither place.
func waiting(actions []fado.ActionInfo, find secretReader) []string {
	var functions, lines []string
	for _, a := range actions {
		switch {
		case a.Kind == store.ActionRegistered && !a.Available:
			// One of the six that tell people runs on any server: where
			// its channel is not set up it reaches nobody and says so.
			// An action of the database's own under such a name has a
			// version, and waits for its function as any other.
			if _, tells := model.TellChannel(a.Name); !tells || a.Version != 0 {
				functions = append(functions, a.Name)
			}
		case a.Kind != store.ActionDeclared || a.Name == model.ActionHTTPCall:
		case !a.Available && a.Connection != "":
			lines = append(lines, "the action "+a.Name+" sends its request over the connection "+a.Connection+", which the settings do not have: it does not run")
		case !a.Available:
			lines = append(lines, "the action "+a.Name+" sends a request, and the settings list no host: it does not run")
		default:
			for _, name := range a.Secrets {
				if _, err := find(context.Background(), a.Connection, name); err != nil {
					lines = append(lines, "the action "+a.Name+" reads the secret "+name+" of the connection "+a.Connection+", and "+err.Error()+": it does not run until the secret is there")
				}
			}
		}
	}
	if len(functions) > 0 {
		lines = append([]string{"the database has actions that a Go function runs, and this server runs none: " + strings.Join(functions, ", ") +
			". They do not run here; they run in a program of your own that opens the database with the functions"}, lines...)
	}
	return lines
}

// secretReader answers a secret of a connection, or why there is none.
type secretReader = func(ctx context.Context, connection, name string) (string, error)

// reader answers how the secrets of the connections are read: the own
// ones of the organisation for a connection an administrator chose them
// for, and the server's for every other (ADR-0134, item 3).
func reader(connections []fado.ConnectionInfo, kept *secrets) secretReader {
	own := map[string]bool{}
	for _, c := range connections {
		own[strings.ToLower(c.Name)] = c.Secrets == fado.SecretsOwn
	}
	return func(ctx context.Context, connection, name string) (string, error) {
		if own[strings.ToLower(connection)] {
			return kept.own(ctx, connection, name)
		}
		return kept.find(ctx, connection, name)
	}
}

// thisMachineOnly reports whether an address to listen at can be
// reached from this machine alone.
func thisMachineOnly(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// hereAlone reports whether people reach a server from this machine
// alone: by the address the settings give, and without one by where it
// listens.
func hereAlone(at, listen string) bool {
	if at == "" {
		return thisMachineOnly(listen)
	}
	u, err := url.Parse(at)
	return err == nil && (u.Hostname() == "localhost" || thisMachineOnly(net.JoinHostPort(u.Hostname(), "0")))
}

// interrupted is a context that ends when the program is told to stop.
func interrupted() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// handingOut is what the server says of the folder of pages it hands
// out: where, and which of its names are the server's own addresses and
// so are never handed out. at is the address people reach the server at,
// empty when the server cannot tell.
func handingOut(folder *server.Folder, dir, at string) []string {
	where := "its own address"
	if at != "" {
		where = strings.TrimSuffix(at, "/") + "/"
	}
	lines := []string{"it hands out the pages of " + dir + " at " + where}
	for _, held := range folder.Shadowed() {
		lines = append(lines, "the folder of pages holds "+held+", which is an address of the server's own: it is never handed out")
	}
	return lines
}

// served is what the server answers: the health of the server, for
// anybody, the pages of a face when a folder of them was named, and
// everything else through the door of the database.
type served struct {
	db    *fado.DB
	door  *httpdoor.Door
	pages *server.Pages
	// folder hands out the pages of a face; nil when no folder was named.
	folder *server.Folder
	// path is the file of the database; who says who sends a request,
	// as the door asks it; metrics are the counts of the server, and
	// report is what every request is told to once it was answered.
	path    string
	who     httpdoor.Who
	metrics *metrics
	report  func(httpdoor.Request)
	// sandboxes are the sandboxes of the server, each at an address of
	// its own; nil when it makes none.
	sandboxes *sandboxKeeper
}

func (s *served) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.sandboxes != nil && s.sandboxes.serve(w, r) {
		return
	}
	switch r.URL.Path {
	case "/v1/health":
		s.health(w, r)
		return
	case metricsPath:
		s.counts(w, r)
		return
	}
	// The pages where people sign in, and how clients are given passes
	// (ADR-0071, item 9).
	if strings.HasPrefix(r.URL.Path, "/auth/") || strings.HasPrefix(r.URL.Path, "/.well-known/") {
		s.pages.ServeHTTP(w, r)
		return
	}
	// The pages of a face answer everywhere else but at the server's own
	// addresses, which always come first (ADR-0073, item 2).
	if s.folder != nil && !ownAddress(r.URL.Path) {
		s.folder.ServeHTTP(w, r)
		return
	}
	s.door.ServeHTTP(w, r)
}

// ownAddress reports whether a path is one of the server's own: the
// commands, and the door for agents.
func ownAddress(path string) bool {
	return strings.HasPrefix(path, "/v1/") || path == "/v1" || path == "/mcp" || strings.HasPrefix(path, "/mcp/")
}

// health answers that the server answers and can read its database, and
// which version it is (ADR-0059, item 9). It asks for no key and says
// nothing of what the database holds.
func (s *served) health(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		h.Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = io.WriteString(w, `{"error":{"code":"bad_json","message":"the health of the server is read with GET"}}`+"\n")
		return
	}
	if err := s.db.Ping(r.Context()); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"ok":false,"version":`+strconv.Quote(version)+`}`+"\n")
		return
	}
	_, _ = io.WriteString(w, `{"ok":true,"version":`+strconv.Quote(version)+`}`+"\n")
}

// requestLog writes one line for each request, as JSON (ADR-0059,
// item 9): when it came, the command, the user, the status, the code of
// the refusal if there was one and how long it took. Never a body, a
// value of a document or a key. A stream of changes has its line when
// it ended: ms is then the time until it was open, and the line says
// for how many seconds it stayed open and how many events it told.
type requestLog struct {
	mu   sync.Mutex
	w    io.Writer
	line []byte
}

func (l *requestLog) write(r httpdoor.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.line[:0]
	b = append(b, `{"time":"`...)
	b = r.At.UTC().AppendFormat(b, "2006-01-02T15:04:05.000Z")
	b = append(b, `","command":`...)
	b = strconv.AppendQuote(b, r.Command)
	if r.Agents {
		b = append(b, `,"door":"mcp"`...)
	}
	b = append(b, `,"user":`...)
	b = strconv.AppendQuote(b, r.User)
	if r.Note.Sandbox != "" {
		// It was carried out in a sandbox, whose own line of it follows or
		// came before (ADR-0137, item 13).
		b = append(b, `,"to_sandbox":`...)
		b = strconv.AppendQuote(b, r.Note.Sandbox)
		if r.Note.As != "" {
			b = append(b, `,"played_as":`...)
			b = strconv.AppendQuote(b, r.Note.As)
		}
	}
	b = append(b, `,"status":`...)
	b = strconv.AppendInt(b, int64(r.Status), 10)
	if r.Code != "" {
		b = append(b, `,"code":`...)
		b = strconv.AppendQuote(b, r.Code)
	}
	b = append(b, `,"ms":`...)
	b = strconv.AppendFloat(b, float64(r.Took.Microseconds())/1000, 'f', 3, 64)
	if r.Stream {
		b = append(b, `,"open_s":`...)
		b = strconv.AppendFloat(b, float64(r.Lasted.Milliseconds())/1000, 'f', 3, 64)
		b = append(b, `,"events":`...)
		b = strconv.AppendInt(b, int64(r.Entries), 10)
	}
	if r.Ignored {
		b = append(b, `,"ignored":true`...)
	}
	if r.Note.Refused > 0 {
		// Of a batch, whose status is 200: how many of its documents
		// were refused (ADR-0136).
		b = append(b, `,"refused":`...)
		b = strconv.AppendInt(b, int64(r.Note.Refused), 10)
	}
	if r.Note.Missing != nil {
		b = append(b, `,"entry_missing":`...)
		b = strconv.AppendQuote(b, r.Note.Missing.Error())
	}
	if r.Err != nil {
		// What failed in the engine is said here and not to the caller.
		b = append(b, `,"error":`...)
		b = strconv.AppendQuote(b, r.Err.Error())
	}
	b = append(b, '}', '\n')
	l.line = b
	_, _ = l.w.Write(b)
}

// linksFileName is the file of the folder of pages that says where a
// document opens for people (ADR-0111), as
// {"document": "people.html#/{app}/{class}/{id}"}: addresses within the
// server, which its url makes whole.
const linksFileName = "links.json"

// documentLinks reads where a document opens from the folder of pages, at
// the start: none without a folder or without the file; with the file
// and without the server's address, no whole address, only the address
// within the pages, which a message to a phone carries (ADR-0118, item
// 8), and linked says that the folder gave some. A file that does not
// read stops the server.
func documentLinks(dir, at string) (links fado.DocumentLinks, linked bool, err error) {
	if dir == "" {
		return links, false, nil
	}
	path := filepath.Join(dir, linksFileName)
	text, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return links, false, nil
	}
	if err != nil {
		return links, false, fmt.Errorf("the folder of pages: %v", err)
	}
	var file struct {
		Document string `json:"document"`
		NoApp    string `json:"document_of_no_app"`
	}
	dec := json.NewDecoder(bytes.NewReader(text))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return links, false, fmt.Errorf("the folder of pages: %s does not read: %v", path, err)
	}
	if file.Document == "" {
		return links, false, fmt.Errorf("the folder of pages: %s names no document, as {\"document\": \"people.html#/{app}/{class}/{id}\"}", path)
	}
	for _, form := range []string{file.Document, file.NoApp} {
		if strings.Contains(form, "://") || strings.HasPrefix(form, "//") {
			return links, false, fmt.Errorf("the folder of pages: %s gives the whole address %s; it gives an address within the server, which the url of the settings makes whole", path, form)
		}
	}
	// Within the pages the address is the file's own, which a device that
	// got its subscription from one of them makes whole (ADR-0118, item
	// 8): a message to a phone opens the document with no url too.
	links = fado.DocumentLinks{Within: strings.TrimPrefix(file.Document, "/"), WithinNoApp: strings.TrimPrefix(file.NoApp, "/")}
	if at != "" {
		whole := func(form string) string {
			if form == "" {
				return ""
			}
			return strings.TrimSuffix(at, "/") + "/" + strings.TrimPrefix(form, "/")
		}
		links.Document, links.NoApp = whole(file.Document), whole(file.NoApp)
	}
	if err := fado.CheckLinks(links); err != nil {
		return fado.DocumentLinks{}, false, fmt.Errorf("the folder of pages: %s: %v", path, err)
	}
	return links, true, nil
}

// conversationPageName is the page of the folder of pages that the door
// for agents offers for a document shown in the conversation (ADR-0109).
const conversationPageName = "conversation.html"

// largestPage is the most of the page the door reads.
const largestPage = 16 << 20

// conversationPage reads the page of the door for agents from the folder
// of pages, at each reading, so that a new page in the folder is the page
// at once; nil when no folder was named or it holds no such file when the
// server starts, and the door then offers no page (ADR-0109, item 2).
func conversationPage(dir string) func() ([]byte, error) {
	if dir == "" {
		return nil
	}
	path := filepath.Join(dir, conversationPageName)
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	return func() ([]byte, error) {
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		text, err := io.ReadAll(io.LimitReader(f, largestPage+1))
		if err != nil {
			return nil, err
		}
		if len(text) > largestPage {
			return nil, fmt.Errorf("%s is larger than the door hands out, %d bytes", conversationPageName, largestPage)
		}
		return text, nil
	}
}
