package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/FadoDB/fadodb/internal/formula"
)

// EventCommented is the event of a comment (ADR-0098, item 8): its id is
// the comment's, its before_version the version the comment was written
// on, and it has no after_version, since a comment makes no version.
const EventCommented = "commented"

// Comment is one comment on a document (ADR-0098): the words of whoever
// wrote them, kept by the engine beside the document. Who and when are
// the engine's; the caller says only the words.
type Comment struct {
	// ID is the comment's, and the id of its event.
	ID    string `json:"comment_id"`
	Class string `json:"class"`
	DocID string `json:"doc_id"`
	Text  string `json:"text"`
	// ActorID is who wrote it, ActorKind what they are, person, agent or
	// service, and ActorFor whom they acted for (ADR-0050, ADR-0053).
	ActorID   string `json:"actor_id"`
	ActorKind string `json:"actor_kind,omitempty"`
	ActorFor  string `json:"actor_for,omitempty"`
	// Version is the version of the document the comment was written on.
	Version      int64  `json:"version"`
	BusinessDate string `json:"business_date"`
	TS           int64  `json:"ts"`
	// Kind is what the comment is beyond words (ADR-0121): suggestion,
	// reply, resolve, accepted or rejected; empty for a comment that
	// opens a thread, on the document or on words of it.
	Kind string `json:"kind,omitempty"`
	// ReplyTo is the first comment of the thread a reply, a resolve, an
	// accepted or a rejected answers.
	ReplyTo string `json:"reply_to,omitempty"`
	// Variable and Words are the words of a text variable the comment
	// is on, as they stood in the version it was written on; WordsFound
	// says, as comments reads it, whether they stand there once in the
	// document as it is now.
	Variable   string `json:"variable,omitempty"`
	Words      string `json:"words,omitempty"`
	WordsFound *bool  `json:"words_found,omitempty"`
	// ReplaceWith is a suggestion's: the words it would put in place of
	// Words, empty to take them out.
	ReplaceWith *string `json:"replace_with,omitempty"`
	// MadeVersion is an accepted's: the version of the document the
	// accept made.
	MadeVersion int64 `json:"made_version,omitempty"`
	// Open is the first comment's of a thread, as comments reads it: a
	// suggestion nobody has accepted or rejected, or a thread whose last
	// answer is no resolve.
	Open *bool `json:"open,omitempty"`
}

// What a comment is beyond its words (ADR-0121).
const (
	CommentSuggestion = "suggestion"
	CommentReply      = "reply"
	CommentResolve    = "resolve"
	CommentAccepted   = "accepted"
	CommentRejected   = "rejected"
)

// CommentAsk is what a comment says beyond its words (ADR-0121). The
// zero value is a comment on the whole document, as ADR-0098 has it.
type CommentAsk struct {
	// Variable and Words put the comment on words of a text variable,
	// which must stand there once in the document as the caller sees it.
	Variable, Words string
	// ReplyTo makes the comment a reply in the thread of that first
	// comment. Resolve closes a thread.
	ReplyTo string
	// ReplaceWith makes a comment on words a suggestion: the words it
	// would put in their place, empty to take them out.
	ReplaceWith *string
}

// kind is the kind the ask makes.
func (a CommentAsk) kind() string {
	switch {
	case a.ReplaceWith != nil:
		return CommentSuggestion
	case a.ReplyTo != "":
		return CommentReply
	}
	return ""
}

func (a CommentAsk) plain() bool {
	return a.Variable == "" && a.Words == "" && a.ReplyTo == "" && a.ReplaceWith == nil
}

// commentsDDL is the table of comments (ADR-0098, item 11): made when a
// database is opened, an older one too, with no change to the schema's
// number.
var commentsDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_comments (comment_id TEXT PRIMARY KEY, class TEXT NOT NULL, doc_id TEXT NOT NULL, text TEXT NOT NULL, actor_id TEXT NOT NULL, actor_kind TEXT, actor_for TEXT, version INTEGER NOT NULL, business_date INTEGER NOT NULL, ts INTEGER NOT NULL)`,
	`CREATE INDEX IF NOT EXISTS fado_comments_doc ON fado_comments (class, doc_id, ts, comment_id)`,
	// What a comment is beyond its words (ADR-0121): a line for each
	// comment that is on words, a suggestion, or an answer in a thread.
	// A table of its own, made when a database is opened, so that the
	// table of ADR-0098 and the schema's number stay as they are; an
	// older engine passes over it.
	`CREATE TABLE IF NOT EXISTS fado_comment_marks (comment_id TEXT PRIMARY KEY, kind TEXT, reply_to TEXT, variable TEXT, words TEXT, replace_with TEXT, made_version INTEGER)`,
	`CREATE INDEX IF NOT EXISTS fado_comment_marks_thread ON fado_comment_marks (reply_to)`,
}

// commentWords is the text of a comment as it is kept (ADR-0098, item
// 6): a carriage return before a line break is dropped, line breaks and
// tabs are kept, any other control character is refused; words that are
// empty once trimmed are refused, unless the comment may have none, and
// so are words longer than the database's limit for a text. path is the
// member the words came in.
func commentWords(text string, max int, path string, mayBeEmpty bool) (string, *Error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	for i, r := range text {
		if r == '\n' || r == '\t' {
			continue
		}
		if unicode.IsControl(r) {
			return "", &Error{Code: CodeBadValue, Message: "the words of a comment hold a control character at byte " + strconv.Itoa(i), Hint: "write plain text; a line break is kept", Path: path}
		}
	}
	if strings.TrimSpace(text) == "" {
		if mayBeEmpty {
			return "", nil
		}
		return "", &Error{Code: CodeRequired, Message: "a comment needs words", Hint: "give the words in " + strings.TrimPrefix(path, "/"), Path: path}
	}
	if n := utf8.RuneCountInString(text); max > 0 && n > max {
		return "", &Error{Code: CodeOutOfRange, Message: fmt.Sprintf("the comment has %d code points; the database's limit for a text is %d (ADR-0021)", n, max), Hint: "write it shorter, or in several comments", Path: path}
	}
	return text, nil
}

// commentHash identifies a comment's command for the key check of
// ADR-0026: the class, the document and the words, and what the comment
// is beyond them (ADR-0121). A comment on the whole document is hashed
// as ADR-0098 hashed it, so a key kept before stands.
func commentHash(class, id, text string, kind string, ask CommentAsk) string {
	h := sha256.New()
	fmt.Fprintf(h, "comment\x00%s\x00%s\x00%s", strings.ToUpper(class), id, text)
	if kind != "" || !ask.plain() {
		with := ""
		if ask.ReplaceWith != nil {
			with = "=" + *ask.ReplaceWith
		}
		fmt.Fprintf(h, "\x00%s\x00%s\x00%s\x00%s\x00%s", kind, ask.ReplyTo, strings.ToUpper(ask.Variable), ask.Words, with)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Comment writes a comment on a document (ADR-0098). Whoever may read
// the document as it is stored now may comment on it, in any state; the
// comment makes no version of it and runs nothing, and its event,
// commented, is written with it.
func (s *Store) Comment(ctx context.Context, class, id, text string, opts ...Option) (*Comment, error) {
	return s.CommentWith(ctx, class, id, text, CommentAsk{}, opts...)
}

// CommentWith writes a comment that says more than its words
// (ADR-0121): on words of a text variable, a suggestion of other words,
// or a reply in a thread. Who may is who may comment.
func (s *Store) CommentWith(ctx context.Context, class, id, text string, ask CommentAsk, opts ...Option) (*Comment, error) {
	return s.writeComment(ctx, class, id, text, ask.kind(), ask, "/reply_to", opts)
}

// writeComment checks a comment of a kind and writes it. path is the
// member that named the thread, for its refusals.
func (s *Store) writeComment(ctx context.Context, class, id, text, kind string, ask CommentAsk, threadPath string, opts []Option) (*Comment, error) {
	c, e := s.class(class)
	if e != nil {
		return nil, e
	}
	o, e := s.asked(ctx, opts, c.cls.Name)
	if e != nil {
		return nil, e
	}
	// A comment is the company's own note: a caller that talks to
	// outsiders writes none and reads none (ADR-0151, item 3).
	if e := closedToOutside(o.principal); e != nil {
		return nil, e
	}
	if e := refuseAt(o, "comment"); e != nil {
		return nil, e
	}
	if e := checkPrincipal(o.principal); e != nil {
		return nil, e
	}
	if strings.HasPrefix(o.key, outboxKeyPrefix) || strings.HasPrefix(o.key, inletKeyPrefix) {
		return nil, hintf(CodeBadValue, "", "a key may not start with "+outboxKeyPrefix+" or "+inletKeyPrefix+", the prefixes of the commits the engine makes", "choose another key")
	}
	if c.cls.States == nil {
		return nil, hintf(CodeStateless, "", c.cls.Name+" declares no states: it is a stateless application and stores no documents to comment on", "comment on a document of a class with states")
	}
	if e := ask.check(kind, threadPath); e != nil {
		return nil, e
	}
	// A suggestion says it in the words it puts in, a resolve and a
	// rejected in the act: their words may be left out.
	words, e := commentWords(text, s.limits.MaxText, "/text", kind == CommentSuggestion || kind == CommentResolve || kind == CommentRejected)
	if e != nil {
		return nil, e
	}
	if ask.ReplaceWith != nil {
		with, e := commentWords(*ask.ReplaceWith, s.limits.MaxText, "/replace_with", true)
		if e != nil {
			return nil, e
		}
		if with == "" {
			with = *ask.ReplaceWith // words taken out, or only white space put in: kept as given
		}
		ask.ReplaceWith = &with
	}
	for tries := 0; ; tries++ {
		// The words a comment is on are looked for in the document as
		// the caller sees it, before the writer is taken: the writer
		// then holds the comment to that version.
		var seen int64
		if ask.Words != "" {
			v, d, version, e := s.wordsIn(ctx, c, id, ask.Variable, opts)
			if e != nil {
				return nil, e
			}
			if n := strings.Count(d, ask.Words); n != 1 {
				return nil, wordsNotOnce(c, v, ask.Words, n, "/words")
			}
			if ask.ReplaceWith != nil && *ask.ReplaceWith == ask.Words {
				return nil, &Error{Code: CodeBadValue, Message: "the suggestion would put in the words it takes out", Hint: "suggest other words, or comment on them", Path: "/replace_with"}
			}
			ask.Variable, seen = v.v.Name, version
		}
		made, moved, err := s.commentOnce(ctx, c, id, words, kind, ask, threadPath, o, seen)
		if moved && tries < 3 {
			continue
		}
		if moved {
			return nil, hintf(CodeStaleVersion, "", "the document "+id+" kept changing while the comment was written", "send the comment again")
		}
		return made, err
	}
}

// check refuses an ask that does not hold together.
func (a CommentAsk) check(kind, threadPath string) *Error {
	bad := func(path, message, hint string) *Error {
		return &Error{Code: CodeBadValue, Message: message, Hint: hint, Path: path}
	}
	switch {
	case (a.Variable == "") != (a.Words == ""):
		if a.Variable == "" {
			return bad("/variable", "words were given and no variable", "name the text variable the words are in")
		}
		return bad("/words", "a variable was given and no words", "give the words of the variable the comment is on")
	case a.ReplaceWith != nil && a.Words == "":
		return &Error{Code: CodeRequired, Message: "a suggestion is on words, and none were given", Hint: "give the variable and the words to replace", Path: "/words"}
	case (kind == CommentReply || kind == CommentResolve || kind == CommentRejected || kind == CommentAccepted) && a.ReplyTo == "":
		return &Error{Code: CodeRequired, Message: "an answer names the thread it answers", Hint: "give the id of the thread's first comment", Path: threadPath}
	case a.ReplyTo != "" && a.Words != "":
		return bad("/words", "a reply is on its thread, not on words", "leave the words out of a reply, or start a thread on them")
	}
	return nil
}

// wordsIn reads, as the caller sees the document now, the value of the
// text variable a comment on words names: the variable, its value and
// the version read.
func (s *Store) wordsIn(ctx context.Context, c *class, id, variable string, opts []Option) (*cvar, string, int64, error) {
	v := c.byName[strings.ToUpper(variable)]
	if v == nil {
		return nil, "", 0, &Error{Code: CodeUnknownVariable, Message: c.cls.Name + " has no variable " + variable, Hint: "name a text variable of the class", Path: "/variable"}
	}
	if v.v.Type.Kind != formula.KindText {
		return nil, "", 0, &Error{Code: CodeBadValue, Message: "the variable " + v.v.Name + " holds no text, and a comment is on words of a text", Hint: "name a text variable of the class", Path: "/variable"}
	}
	d, err := s.Get(ctx, c.cls.Name, id, opts...)
	if err != nil {
		return nil, "", 0, err
	}
	value, _ := d.Values[v.v.Name].(string)
	return v, value, d.Version, nil
}

// wordsNotOnce refuses words a comment is on, or a suggestion would
// replace, that do not stand once in the variable.
func wordsNotOnce(c *class, v *cvar, words string, n int, path string) *Error {
	code, said := CodeBadValue, "are not in"
	switch {
	case path != "/words":
		code = CodeWordsGone
		said = "are no longer once in"
		if n > 1 {
			said = "stand " + strconv.Itoa(n) + " times in"
		}
	case n > 1:
		said = "stand " + strconv.Itoa(n) + " times in"
	}
	e := hintf(code, "", "the words "+strconv.Quote(words)+" "+said+" "+v.v.Name+" of the "+c.cls.Name, "quote words that stand once, with more of the words around them")
	if path == "/words" {
		e.Path = path
	} else {
		e.Hint = "the text changed since the suggestion was written: reject it, and suggest again on the text as it is"
	}
	return e
}

// commentOnce writes a comment in a transaction of its own. moved says
// the document changed between the read of the words and the writer.
func (s *Store) commentOnce(ctx context.Context, c *class, id, words, kind string, ask CommentAsk, threadPath string, o options, seen int64) (*Comment, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, false, errf(CodeClosed, "", "the store is closed")
	}
	now := s.now()
	if err := s.beginWriter(ctx, "BEGIN IMMEDIATE"); err != nil {
		return nil, false, storageErr("begin", err)
	}
	made, again, moved, err := s.comment(ctx, c, id, words, kind, ask, threadPath, o, now, seen)
	if err != nil || again || moved {
		if rerr := s.rollbackWriter(); rerr != nil && err == nil {
			return nil, false, storageErr("rollback", rerr)
		}
		return made, moved, err
	}
	if err := s.endTransaction(ctx); err != nil {
		_ = s.rollbackWriter()
		return nil, false, storageErr("commit", err)
	}
	return made, false, nil
}

// comment is the work of a comment inside the writer's transaction.
// again is true for a key that wrote this comment before, which is
// answered as it was and writes nothing (ADR-0098, item 9); moved is
// true when the document is no longer at seen, the version its words
// were read in.
func (s *Store) comment(ctx context.Context, c *class, id, words, kind string, ask CommentAsk, threadPath string, o options, now time.Time, seen int64) (*Comment, bool, bool, error) {
	hash := ""
	if o.key != "" {
		hash = commentHash(c.cls.Name, id, words, kind, ask)
		var evKind, class, docID, keyed string
		var after sql.NullInt64
		var stored sql.NullString
		err := s.stmts.lookupKey.QueryRowContext(ctx, o.key).Scan(&evKind, &class, &docID, &after, &stored, &keyed)
		switch {
		case err == sql.ErrNoRows:
		case err != nil:
			return nil, false, false, storageErr("look up the command key", err)
		case evKind != EventCommented || stored.String != hash:
			return nil, false, false, hintf(CodeKeyReused, "", "the key "+o.key+" was used by a different command (ADR-0026)", "a key names one command; a new command takes a new key")
		default:
			made, err := s.commentByID(ctx, keyed)
			return made, true, false, err
		}
	}
	// The document as it is stored now, under the class version that
	// computed it: a deleted one takes no comment, and one the caller may
	// not see is not there for them (ADR-0049, item 3).
	row, err := c.scanW(c.w.selectCurrent.QueryRowContext(ctx, id), false)
	if err == sql.ErrNoRows {
		return nil, false, false, noDocument(c, id)
	}
	if err != nil {
		return nil, false, false, storageErr("read the document", err)
	}
	vc := c
	if row.classVersion != c.cls.Version && row.classVersion != 0 {
		if vc = s.classAt(c.cls.Name, row.classVersion); vc == nil {
			return nil, false, false, errf(CodeStorage, "", "the document %s was computed by version %d of %s, which the store does not have", row.id, row.classVersion, c.cls.Name)
		}
		if row, err = vc.scanW(vc.w.selectCurrent.QueryRowContext(ctx, id), false); err != nil {
			return nil, false, false, storageErr("read the document under its class version", err)
		}
	}
	if !s.seesRow(c, vc, row, o) {
		return nil, false, false, noDocument(c, id)
	}
	if o.version != 0 && o.version != row.version {
		return nil, false, false, staleVersion(c, row, o.version)
	}
	if seen != 0 && seen != row.version {
		return nil, false, true, nil
	}
	if ask.ReplyTo != "" {
		first, decided, e := s.threadOf(ctx, s.writer, c.cls.Name, row.id, ask.ReplyTo, threadPath)
		if e != nil {
			return nil, false, false, e
		}
		switch {
		case kind == CommentResolve && first.Kind == CommentSuggestion:
			return nil, false, false, &Error{Code: CodeBadValue, Message: "a suggestion is not resolved: it is accepted or rejected", Hint: "accept or reject it", Path: threadPath}
		case kind == CommentRejected && first.Kind != CommentSuggestion:
			return nil, false, false, &Error{Code: CodeBadValue, Message: "the comment " + first.ID + " is no suggestion", Hint: "name a suggestion: a comment that has replace_with", Path: threadPath}
		case kind == CommentRejected && decided != "":
			return nil, false, false, hintf(CodeNotAllowed, "", "the suggestion "+first.ID+" was "+decided+" already", "a suggestion is decided once; suggest again to change the words")
		}
	}
	s.actAs(o.principal)
	secs, day := now.Unix(), businessDay(o, now)
	made := &Comment{ID: s.ids.next(now), Class: c.cls.Name, DocID: row.id, Text: words, ActorID: o.principal.ID, ActorKind: o.principal.Kind, ActorFor: o.principal.For,
		Version: row.version, BusinessDate: formula.Render(formula.Date(day)), TS: secs,
		Kind: kind, ReplyTo: ask.ReplyTo, Variable: ask.Variable, Words: ask.Words, ReplaceWith: ask.ReplaceWith}
	if err := s.keepComment(ctx, made, o.key, hash, day); err != nil {
		return nil, false, false, err
	}
	return made, false, false, nil
}

// keepComment writes a comment, its line of marks when it has any, and
// its event, in the writer's transaction.
func (s *Store) keepComment(ctx context.Context, made *Comment, key, hash string, day int64) error {
	if err := s.writeEvent(ctx, made.ID, made.Class, made.DocID, eventInfo{kind: EventCommented}, made.ActorID, made.Version, nil, key, hash, day, made.TS); err != nil {
		return err
	}
	if _, err := s.writer.ExecContext(ctx, "INSERT INTO fado_comments (comment_id, class, doc_id, text, actor_id, actor_kind, actor_for, version, business_date, ts) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		made.ID, made.Class, made.DocID, made.Text, made.ActorID, nullText(made.ActorKind), nullText(made.ActorFor), made.Version, day, made.TS); err != nil {
		return storageErr("keep the comment", err)
	}
	if made.Kind == "" && made.Words == "" {
		return nil
	}
	var with any
	if made.ReplaceWith != nil {
		with = *made.ReplaceWith
	}
	var madeVersion any
	if made.MadeVersion != 0 {
		madeVersion = made.MadeVersion
	}
	if _, err := s.writer.ExecContext(ctx, "INSERT INTO fado_comment_marks (comment_id, kind, reply_to, variable, words, replace_with, made_version) VALUES (?, ?, ?, ?, ?, ?, ?)",
		made.ID, nullText(made.Kind), nullText(made.ReplyTo), nullText(made.Variable), nullText(made.Words), with, madeVersion); err != nil {
		return storageErr("keep what the comment is", err)
	}
	return nil
}

// threadOf reads the first comment of a thread on a document, through
// the connection given, and how a suggestion was decided: accepted,
// rejected, or "" while it is open. path is the member that named it.
func (s *Store) threadOf(ctx context.Context, q threadReader, class, docID, first, path string) (*Comment, string, *Error) {
	rows, err := q.QueryContext(ctx, commentsSQL+" WHERE c.comment_id = ?", first)
	if err != nil {
		return nil, "", storageErr("read the thread", err).(*Error)
	}
	list, err := scanComments(rows)
	if err != nil {
		return nil, "", err.(*Error)
	}
	if len(list) == 0 || !strings.EqualFold(list[0].Class, class) || list[0].DocID != docID {
		return nil, "", &Error{Code: CodeUnknownComment, Message: "no comment " + first + " on " + class + " " + docID, Hint: "name a comment of this document, as comments answers it", Path: path}
	}
	head := list[0]
	if head.ReplyTo != "" {
		return nil, "", &Error{Code: CodeBadValue, Message: "the comment " + first + " answers the thread of " + head.ReplyTo, Hint: "name the thread's first comment, " + head.ReplyTo, Path: path}
	}
	decided := ""
	if head.Kind == CommentSuggestion {
		var kind string
		err := q.QueryRowContext(ctx, "SELECT kind FROM fado_comment_marks WHERE reply_to = ? AND kind IN (?, ?)", first, CommentAccepted, CommentRejected).Scan(&kind)
		switch {
		case err == sql.ErrNoRows:
		case err != nil:
			return nil, "", storageErr("read the thread", err).(*Error)
		default:
			decided = kind
		}
	}
	return head, decided, nil
}

// threadReader is what a thread is read through: the writer inside a
// transaction, the readers outside.
type threadReader interface {
	querier
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// commentByID reads one comment on the writer, for the repeat of a key.
func (s *Store) commentByID(ctx context.Context, commentID string) (*Comment, error) {
	rows, err := s.writer.QueryContext(ctx, commentsSQL+" WHERE c.comment_id = ?", commentID)
	if err != nil {
		return nil, storageErr("read the comment", err)
	}
	list, err := scanComments(rows)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errf(CodeStorage, "", "the key names the comment %s, which the database does not hold", commentID)
	}
	return list[0], nil
}

const commentsSQL = "SELECT c.comment_id, c.class, c.doc_id, c.text, c.actor_id, c.actor_kind, c.actor_for, c.version, c.business_date, c.ts, " +
	"m.kind, m.reply_to, m.variable, m.words, m.replace_with, m.made_version FROM fado_comments c LEFT JOIN fado_comment_marks m ON m.comment_id = c.comment_id"

func scanComments(rows *sql.Rows) ([]*Comment, error) {
	defer rows.Close()
	var out []*Comment
	for rows.Next() {
		var cm Comment
		var kind, acts, mark, replyTo, variable, words, with sql.NullString
		var made sql.NullInt64
		var day int64
		if err := rows.Scan(&cm.ID, &cm.Class, &cm.DocID, &cm.Text, &cm.ActorID, &kind, &acts, &cm.Version, &day, &cm.TS,
			&mark, &replyTo, &variable, &words, &with, &made); err != nil {
			return nil, storageErr("read the comments", err)
		}
		cm.ActorKind, cm.ActorFor = kind.String, acts.String
		cm.BusinessDate = formula.Render(formula.Date(day))
		cm.Kind, cm.ReplyTo, cm.Variable, cm.Words, cm.MadeVersion = mark.String, replyTo.String, variable.String, words.String, made.Int64
		if with.Valid {
			w := with.String
			cm.ReplaceWith = &w
		}
		out = append(out, &cm)
	}
	if err := rows.Err(); err != nil {
		return nil, storageErr("read the comments", err)
	}
	return out, nil
}

// Comments reads the comments on a document, the oldest first; none for
// a document the principal may not see, as Events answers (ADR-0098,
// item 3). A content administrator reads past the rule with a reason,
// which the log of reads keeps. The first comment of each thread says
// whether it is open, and each comment on words whether they still
// stand once in the document as the caller sees it now (ADR-0121).
func (s *Store) Comments(ctx context.Context, class, id string, opts ...Option) ([]*Comment, error) {
	c, e := s.class(class)
	if e != nil {
		return nil, e
	}
	o, e := s.asked(ctx, opts, c.cls.Name)
	if e != nil {
		return nil, e
	}
	if e := closedToOutside(o.principal); e != nil {
		return nil, e
	}
	r := o.newRead("comments", c)
	if seen, err := s.lookID(ctx, c, id, o, r); err != nil {
		return nil, err
	} else if !seen {
		s.keepUnseen(ctx, "comments", c, id, o)
		return nil, nil
	}
	q := commentsSQL + " WHERE c.class = ? AND c.doc_id = ?"
	args := []any{c.cls.Name, id}
	if !o.at.IsZero() { // what was written up to the moment the call reads at
		q += " AND c.ts <= ?"
		args = append(args, o.at.Unix())
	}
	rows, err := s.db.QueryContext(ctx, q+" ORDER BY c.ts, c.comment_id", args...)
	if err != nil {
		return nil, storageErr("read the comments", err)
	}
	out, err := scanComments(rows)
	if err != nil {
		return nil, err
	}
	if err := s.logRead(ctx, o, r); err != nil {
		return nil, err
	}
	s.markThreads(ctx, c, id, out, opts)
	return out, nil
}

// markThreads says of each first comment whether its thread is open, and
// of each comment on words whether they stand once in the document now.
func (s *Store) markThreads(ctx context.Context, c *class, id string, list []*Comment, opts []Option) {
	firsts := map[string]*Comment{}
	var doc *Document
	looked := false
	for _, cm := range list {
		if cm.ReplyTo == "" {
			open := true
			cm.Open = &open
			firsts[cm.ID] = cm
		}
		if cm.Words != "" {
			if !looked {
				looked = true
				doc, _ = s.Get(ctx, c.cls.Name, id, opts...)
			}
			found := false
			if doc != nil {
				value, _ := doc.Values[cm.Variable].(string)
				found = strings.Count(value, cm.Words) == 1
			}
			cm.WordsFound = &found
		}
	}
	for _, cm := range list { // oldest first: the last answer stands
		first := firsts[cm.ReplyTo]
		if first == nil {
			continue
		}
		switch {
		case first.Kind == CommentSuggestion:
			if cm.Kind == CommentAccepted || cm.Kind == CommentRejected {
				*first.Open = false
			}
		case cm.Kind == CommentResolve:
			*first.Open = false
		case cm.Kind == CommentReply:
			*first.Open = true
		}
	}
}

// Resolve closes a thread (ADR-0121): a line in it, with words or none.
// A later reply opens it again. Whoever may comment on the document may
// resolve; a suggestion is not resolved, but accepted or rejected.
func (s *Store) Resolve(ctx context.Context, class, id, thread, text string, opts ...Option) (*Comment, error) {
	return s.writeComment(ctx, class, id, text, CommentResolve, CommentAsk{ReplyTo: thread}, "/thread", opts)
}

// Reject says no to a suggestion (ADR-0121): a line in its thread, with
// words or none. Whoever may comment on the document may reject, its
// author too, who so takes it back. A suggestion is decided once.
func (s *Store) Reject(ctx context.Context, class, id, suggestion, text string, opts ...Option) (*Comment, error) {
	return s.writeComment(ctx, class, id, text, CommentRejected, CommentAsk{ReplyTo: suggestion}, "/suggestion", opts)
}

// Accept puts a suggestion's words in place of the words it is on, in
// one commit, as the caller (ADR-0121): a set, or the transition named
// with those words as its values, through the class's rules and rights
// as any set or transition goes. The thread gets an accepted line with
// the version the commit made, and the event of the commit names the
// suggestion as its cause. Words that no longer stand once in the
// variable are refused with words_gone: the suggestion can then only be
// rejected.
func (s *Store) Accept(ctx context.Context, class, id, suggestion, transition string, opts ...Option) (*Document, error) {
	c, e := s.class(class)
	if e != nil {
		return nil, e
	}
	o, e := s.asked(ctx, opts, c.cls.Name)
	if e != nil {
		return nil, e
	}
	if e := closedToOutside(o.principal); e != nil {
		return nil, e
	}
	if e := refuseAt(o, "accept"); e != nil {
		return nil, e
	}
	if suggestion == "" {
		return nil, &Error{Code: CodeRequired, Message: "accept names the suggestion", Hint: "give the id of the suggestion, as comments answers it", Path: "/suggestion"}
	}
	for tries := 0; ; tries++ {
		// A document the caller may not see has no comments for them
		// either (ADR-0098, item 3).
		if _, err := s.Get(ctx, c.cls.Name, id, opts...); err != nil {
			return nil, err
		}
		first, decided, e := s.threadOf(ctx, s.db, c.cls.Name, id, suggestion, "/suggestion")
		if e != nil {
			return nil, e
		}
		if first.Kind != CommentSuggestion {
			return nil, &Error{Code: CodeBadValue, Message: "the comment " + first.ID + " is no suggestion", Hint: "name a suggestion: a comment that has replace_with", Path: "/suggestion"}
		}
		if decided != "" {
			if decided == CommentAccepted && o.key != "" && s.acceptedWith(ctx, o.key, c.cls.Name, id) {
				// The same accept sent again with its key is answered with
				// the document, and writes nothing (ADR-0026).
				return s.Get(ctx, c.cls.Name, id, opts...)
			}
			return nil, hintf(CodeNotAllowed, "", "the suggestion "+first.ID+" was "+decided+" already", "a suggestion is decided once; suggest again to change the words")
		}
		v, value, version, err := s.wordsIn(ctx, c, id, first.Variable, opts)
		if err != nil {
			return nil, err
		}
		if n := strings.Count(value, first.Words); n != 1 {
			return nil, wordsNotOnce(c, v, first.Words, n, "/suggestion")
		}
		next := strings.Replace(value, first.Words, *first.ReplaceWith, 1)
		co := o
		if co.version == 0 {
			co.version = version
		}
		cmd := command{op: opSet, c: c, id: id, values: Values{v.v.Name: next}, o: co, cause: first.ID}
		if transition != "" {
			cmd.op, cmd.transition = opTransition, transition
		}
		cmd.then = func(ctx context.Context, res *result, now time.Time) error {
			if _, decided, e := s.threadOf(ctx, s.writer, c.cls.Name, id, first.ID, "/suggestion"); e != nil {
				return e
			} else if decided != "" {
				return hintf(CodeNotAllowed, "", "the suggestion "+first.ID+" was "+decided+" already", "a suggestion is decided once; suggest again to change the words")
			}
			s.actAs(co.principal)
			secs, day := now.Unix(), businessDay(co, now)
			made := &Comment{ID: s.ids.next(now), Class: c.cls.Name, DocID: id, ActorID: co.principal.ID, ActorKind: co.principal.Kind, ActorFor: co.principal.For,
				Version: version, TS: secs, Kind: CommentAccepted, ReplyTo: first.ID}
			if res.doc != nil {
				made.MadeVersion = res.doc.Version
			}
			return s.keepComment(ctx, made, "", "", day)
		}
		res, err := s.commit(ctx, cmd)
		var se *Error
		if err != nil && o.version == 0 && tries < 3 && errors.As(err, &se) && se.Code == CodeStaleVersion {
			continue // the document moved between the read and the writer: read it again
		}
		if err != nil {
			return nil, err
		}
		return res.doc, nil
	}
}

// acceptedWith says whether the key wrote a commit on the document: the
// accept it was given to, sent again.
func (s *Store) acceptedWith(ctx context.Context, key, class, id string) bool {
	var kind, cls, docID string
	if err := s.db.QueryRowContext(ctx, "SELECT kind, class, doc_id FROM events WHERE command_key = ?", key).Scan(&kind, &cls, &docID); err != nil {
		return false
	}
	return strings.EqualFold(cls, class) && docID == id && kind != EventCommented
}
