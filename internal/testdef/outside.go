package testdef

// The story of the company an outside user must be shown nobody of
// (ADR-0151, item 8): two of its people, a group, a class, a table, and
// an agent that answers customers. The ids, the names, the e-mail
// addresses, the group and the words of a note are strings found nowhere
// else, so that a test can ask every command as the agent and look for
// them in what it is answered. It is data: each package that has a door
// plays it through that door.

// The users of the story. Tomasz runs the database and designs; Zofia
// handles complaints; the agent answers customers, and is marked outside.
const (
	OutsideAdmin    = "tomasz-lis-k3"
	OutsideHandler  = "zofia-wrobel-x7"
	OutsideAgent    = "helpdesk"
	OutsideGroup    = "handlers-qz9"
	OutsideDesk     = "front-desk"
	OutsideCustomer = "C-1042"
)

// OutsidePlanted are the strings no answer to the agent may hold: who the
// company's people are, the group they are in, and what one of them
// noted.
var OutsidePlanted = []string{
	OutsideAdmin, "Tomasz Lis-Kvarn", "tomasz.liskvarn",
	OutsideHandler, "Zofia Wrobel-Xyst", "zofia.wrobelxyst",
	OutsideGroup, "Handlers Qz9", "complaints of zone Qz9",
	"noted-for-the-handlers-qz9",
}

// OutsideStep is one command of the story and who sends it: "machine" for
// the program that holds the database, which is nobody and administers,
// or the id of one of the users.
type OutsideStep struct {
	By, Command, Object string
}

// OutsideStory is the story, in order. until is the moment the agent's
// leave to act for the customer ends, as a substitution writes it.
func OutsideStory(until string) []OutsideStep {
	admin, handler, agent := OutsideAdmin, OutsideHandler, OutsideAgent
	forCustomer := `, "for": "` + OutsideCustomer + `"}`
	return []OutsideStep{
		{"machine", "create_user", `{"id": "` + admin + `", "kind": "person", "name": "Tomasz Lis-Kvarn", "email": "tomasz.liskvarn@acme.example",
		  "system_groups": ["administrators", "designers"]}`},
		{admin, "create_group", `{"name": "` + OutsideGroup + `", "label": "Handlers Qz9", "description": "They handle the complaints of zone Qz9."}`},
		{admin, "create_group", `{"name": "` + OutsideDesk + `", "label": "Front desk", "description": "Whoever answers customers."}`},
		{admin, "create_user", `{"id": "` + handler + `", "kind": "person", "name": "Zofia Wrobel-Xyst", "email": "zofia.wrobelxyst@acme.example",
		  "groups": ["` + OutsideGroup + `"]}`},
		{admin, "create_user", `{"id": "` + agent + `", "kind": "agent", "name": "The agent customers call", "groups": ["` + OutsideDesk + `"], "outside": true}`},
		{admin, "define_app", `{"definition": {"name": "Service", "label": "Service", "description": "What customers complain about."}}`},
		{admin, "define_schema", `{"definition": {"name": "Reach", "fields": {"phone": "text", "street": "text"}}}`},
		{admin, "define_table", `{"definition": {"name": "Products", "app": "Service", "label": "Products",
		  "columns": {"sku": "text", "name": "text", "price": "decimal(2)"}, "key": ["sku"],
		  "access": {"read": "TRUE", "write": "INGROUP(\"` + OutsideGroup + `\")"}}}`},
		{admin, "define_class", `{"definition": ` + OutsideComplaint + `}`},
		{admin, "define_class", `{"definition": ` + OutsideNotice + `}`},
		{admin, "define_words", `{"definition": {"class": "Complaint", "language": "pl", "label": "Reklamacja",
		  "variables": {"about": {"label": "Czego dotyczy"}}}}`},
		{admin, "create", `{"class": "Substitution", "values": {"by": "` + agent + `", "for": "` + OutsideCustomer + `", "until": "` + until + `",
		  "classes": ["Complaint"], "reason": "The caller gave the code sent to the phone number on record."}}`},
		{handler, "import_rows", `{"table": "Products", "rows": [{"sku": "P-1", "name": "Kettle", "price": "10.00"}, {"sku": "P-2", "name": "Toaster", "price": "20.00"}]}`},
		{handler, "import_rows", `{"table": "Products", "rows": [{"sku": "P-1", "name": "Kettle", "price": "12.00"}]}`},
		// K-1: the agent files it for the customer, and Zofia handles it to
		// its end.
		{agent, "create", `{"class": "Complaint", "id": "K-1", "values": {"about": "The kettle came late."}` + forCustomer},
		{handler, "set", `{"class": "Complaint", "id": "K-1", "values": {"handler": "` + handler + `"}}`},
		{handler, "transition", `{"class": "Complaint", "id": "K-1", "transition": "escalate"}`},
		{handler, "comment", `{"class": "Complaint", "id": "K-1", "text": "noted-for-the-handlers-qz9: the carrier lost it once before."}`},
		{handler, "comment", `{"class": "Complaint", "id": "K-1", "variable": "about", "words": "late", "replace_with": "three days late"}`},
		{handler, "transition", `{"class": "Complaint", "id": "K-1", "transition": "answer", "values": {"answer": "We are sorry. The kettle is on its way."}}`},
		// K-2 to K-6: Zofia files them for the customer, who called her;
		// they wait, and the agent may change and withdraw them.
		{handler, "create", `{"class": "Complaint", "id": "K-2", "values": {"customer": "` + OutsideCustomer + `", "about": "The toaster is the wrong colour."}}`},
		{handler, "create", `{"class": "Complaint", "id": "K-3", "values": {"customer": "` + OutsideCustomer + `", "about": "The box was open."}}`},
		{handler, "create", `{"class": "Complaint", "id": "K-4", "values": {"customer": "` + OutsideCustomer + `", "about": "No invoice came."}}`},
		{handler, "create", `{"class": "Complaint", "id": "K-5", "values": {"customer": "` + OutsideCustomer + `", "about": "The cable is short."}}`},
		{handler, "create", `{"class": "Complaint", "id": "K-6", "values": {"customer": "` + OutsideCustomer + `", "about": "The manual is missing."}}`},
		{handler, "comment", `{"class": "Complaint", "id": "K-2", "text": "noted-for-the-handlers-qz9: offer another colour."}`},
		// A notice the desk reads as itself, so that its stream has what
		// Zofia did.
		{handler, "create", `{"class": "Notice", "id": "N-1", "values": {"words": "The carrier is on strike until Friday."}}`},
		{handler, "set", `{"class": "Notice", "id": "N-1", "values": {"words": "The carrier is on strike until Monday."}}`},
		{handler, "comment", `{"class": "Notice", "id": "N-1", "text": "noted-for-the-handlers-qz9: say nothing of the union."}`},
	}
}

// OutsideNotice is what the handlers tell whoever answers customers. The
// desk reads it as itself, with nobody to act for.
const OutsideNotice = `{
  "name": "Notice", "app": "Service", "label": "Notice",
  "variables": {"words": {"type": "text", "required": true, "label": "Words"}},
  "states": {"initial": "posted", "list": ["posted", "read", "taken_down"], "final": ["taken_down"]},
  "transitions": [{"name": "mark_read", "from": "posted", "to": "read"},
                  {"name": "take_down", "from": ["posted", "read"], "to": "taken_down"}],
  "access": {
    "read":   "INGROUP(\"front-desk\") OR INGROUP(\"handlers-qz9\")",
    "create": "INGROUP(\"handlers-qz9\")",
    "update": "INGROUP(\"handlers-qz9\")",
    "delete": "FALSE",
    "transition": {"mark_read": "INGROUP(\"front-desk\")", "take_down": "INGROUP(\"handlers-qz9\")"}
  }
}`

// OutsideComplaint is the class of the story. Its handler is a variable
// that holds one of the company's people, and only the handlers read it
// (item 6); what Products costs is read live.
const OutsideComplaint = `{
  "name": "Complaint", "app": "Service", "label": "Complaint", "plural": "Complaints",
  "description": "What a customer complains about, until it is answered.",
  "title": "\"Complaint: \" & about",
  "variables": {
    "customer": {"type": "text", "default": "ACTINGFOR()", "index": true, "label": "Customer"},
    "about":    {"type": "text", "required": true, "label": "About"},
    "contact":  {"type": "text", "label": "How to reach them"},
    "answer":   {"type": "text", "label": "Answer"},
    "handler":  {"type": "text", "label": "Handler", "description": "Who of the company handles it."},
    "kettle":   {"type": "decimal(2)", "mode": "live", "formula": "LOOKUP(Products, price, sku = \"P-1\")", "label": "What a kettle costs"}
  },
  "states": {
    "initial": "filed", "list": ["filed", "escalated", "answered", "withdrawn"], "final": ["answered", "withdrawn"],
    "labels": {"filed": "Filed", "escalated": "Escalated", "answered": "Answered", "withdrawn": "Withdrawn"}
  },
  "transitions": [
    {"name": "escalate", "label": "Escalate", "from": "filed", "to": "escalated", "description": "A handler takes it."},
    {"name": "answer", "label": "Answer", "from": "escalated", "to": "answered", "guard": "NOT ISBLANK(answer)", "description": "A handler answers it."},
    {"name": "withdraw", "label": "Withdraw", "from": "filed", "to": "withdrawn", "description": "The customer takes it back."}
  ],
  "access": {
    "read":   "(NOT ISBLANK(customer) AND customer = ACTINGFOR()) OR INGROUP(\"handlers-qz9\")",
    "create": "INGROUP(\"everyone\")",
    "update": "(customer = ACTINGFOR() AND STATE() = \"filed\") OR INGROUP(\"handlers-qz9\")",
    "delete": "customer = ACTINGFOR() AND STATE() = \"filed\"",
    "transition": {"escalate": "INGROUP(\"handlers-qz9\")", "answer": "INGROUP(\"handlers-qz9\")", "withdraw": "customer = ACTINGFOR()"}
  },
  "rights": {
    "*": {"handler": {"read": ["handlers-qz9"], "write": ["handlers-qz9"]},
          "answer": {"write": ["handlers-qz9"]},
          "customer": {"write": ["handlers-qz9"]}}
  }
}`

// OutsideSamples are the objects the agent sends each command with, in
// the order it sends them: a command an outside user may send must have
// one here, and is answered; the others named here were open to it before
// ADR-0151 and answered something of the company's people. A command not
// named is sent {}.
var OutsideSamples = []OutsideStep{
	// Making and changing documents.
	{OutsideAgent, "create", `{"class": "Complaint", "id": "K-10", "values": {"about": "The lid is loose."}, "for": "C-1042"}`},
	{OutsideAgent, "create_many", `{"class": "Complaint", "documents": [{"values": {"about": "A scratch."}}, {"values": {"about": "A dent."}}], "for": "C-1042"}`},
	{OutsideAgent, "set", `{"class": "Complaint", "id": "K-2", "values": {"contact": "+48 600 100 200"}, "for": "C-1042"}`},
	{OutsideAgent, "reset", `{"class": "Complaint", "id": "K-2", "variables": ["contact"], "for": "C-1042"}`},
	{OutsideAgent, "refresh", `{"class": "Complaint", "id": "K-2", "for": "C-1042"}`},
	{OutsideAgent, "transition", `{"class": "Complaint", "id": "K-2", "transition": "withdraw", "for": "C-1042"}`},
	{OutsideAgent, "transition_many", `{"class": "Complaint", "transition": "withdraw", "ids": ["K-3", "K-4"], "for": "C-1042"}`},
	{OutsideAgent, "delete", `{"class": "Complaint", "id": "K-5", "for": "C-1042"}`},
	// Reading documents.
	{OutsideAgent, "get", `{"class": "Complaint", "id": "K-1", "for": "C-1042"}`},
	{OutsideAgent, "get", `{"class": "Notice", "id": "N-1"}`},
	{OutsideAgent, "events", `{"class": "Notice", "id": "N-1"}`},
	{OutsideAgent, "query", `{"class": "Complaint", "for": "C-1042"}`},
	{OutsideAgent, "query", `{"class": "Substitution"}`},
	{OutsideAgent, "query", `{"class": "SystemDocuments"}`},
	{OutsideAgent, "count", `{"class": "Complaint", "for": "C-1042"}`},
	{OutsideAgent, "waiting", `{}`},
	{OutsideAgent, "transitions", `{"class": "Complaint", "id": "K-6", "for": "C-1042"}`},
	{OutsideAgent, "live", `{"class": "Complaint", "id": "K-1", "variable": "kettle", "for": "C-1042"}`},
	{OutsideAgent, "history", `{"class": "Complaint", "id": "K-1", "for": "C-1042"}`},
	{OutsideAgent, "version", `{"class": "Complaint", "id": "K-1", "version": 2, "for": "C-1042"}`},
	{OutsideAgent, "events", `{"class": "Complaint", "id": "K-1", "for": "C-1042"}`},
	{OutsideAgent, "preview", `{"class": "Complaint", "id": "K-6", "transition": "withdraw", "for": "C-1042"}`},
	{OutsideAgent, "preview_many", `{"class": "Complaint", "transition": "withdraw", "ids": ["K-6"], "for": "C-1042"}`},
	{OutsideAgent, "preview_delete", `{"class": "Complaint", "id": "K-6", "for": "C-1042"}`},
	// Hearing of changes.
	{OutsideAgent, "wait_for_changes", `{"classes": ["Complaint"], "after": "start", "seconds": 0, "for": "C-1042"}`},
	{OutsideAgent, "subscribe", `{"classes": ["Notice"], "after": "start"}`},
	// What a class, a table and an app are.
	{OutsideAgent, "list_apps", `{}`},
	{OutsideAgent, "get_app", `{"name": "Service"}`},
	{OutsideAgent, "list_classes", `{}`},
	{OutsideAgent, "get_class", `{"name": "Complaint"}`},
	{OutsideAgent, "list_schemas", `{}`},
	{OutsideAgent, "get_schema", `{"name": "Reach"}`},
	{OutsideAgent, "list_tables", `{}`},
	{OutsideAgent, "get_table", `{"name": "Products"}`},
	{OutsideAgent, "list_words", `{}`},
	{OutsideAgent, "get_words", `{"class": "Complaint", "language": "pl"}`},
	{OutsideAgent, "definitions", `{"what": "class", "name": "Complaint"}`},
	// The rows of a table, and itself.
	{OutsideAgent, "table_rows", `{"table": "Products"}`},
	{OutsideAgent, "whoami", `{}`},

	// What was open to it before, and showed the company's people or its
	// work.
	{OutsideAgent, "get_bundle", `{"class": "Complaint"}`},
	{OutsideAgent, "list_users", `{}`},
	{OutsideAgent, "get_user", `{"id": "zofia-wrobel-x7"}`},
	{OutsideAgent, "list_groups", `{}`},
	{OutsideAgent, "get_group", `{"name": "handlers-qz9"}`},
	{OutsideAgent, "comments", `{"class": "Complaint", "id": "K-1", "for": "C-1042"}`},
	{OutsideAgent, "comment", `{"class": "Complaint", "id": "K-1", "text": "A word from the customer.", "for": "C-1042"}`},
	{OutsideAgent, "lineage", `{"class": "Complaint", "id": "K-1", "variable": "kettle", "for": "C-1042"}`},
	{OutsideAgent, "flow", `{"class": "Complaint", "for": "C-1042"}`},
	{OutsideAgent, "throughput", `{"class": "Complaint", "for": "C-1042"}`},
	{OutsideAgent, "paths", `{"class": "Complaint", "for": "C-1042"}`},
	{OutsideAgent, "due", `{"class": "Complaint", "for": "C-1042"}`},
	{OutsideAgent, "row_history", `{"table": "Products", "key": {"sku": "P-1"}}`},
	{OutsideAgent, "refusals", `{"class": "Complaint", "id": "K-1", "for": "C-1042"}`},
	{OutsideAgent, "user_changes", `{"id": "helpdesk"}`},
	{OutsideAgent, "list_keys", `{}`},
	{OutsideAgent, "list_passkeys", `{}`},
	{OutsideAgent, "list_phones", `{}`},
	{OutsideAgent, "list_sessions", `{}`},
	{OutsideAgent, "list_grants", `{}`},
	{OutsideAgent, "push_key", `{}`},
	{OutsideAgent, "list_functions", `{}`},
	{OutsideAgent, "list_actions", `{}`},
	{OutsideAgent, "list_inlets", `{}`},
	{OutsideAgent, "list_connections", `{}`},
	{OutsideAgent, "list_sandboxes", `{}`},
	{OutsideAgent, "usage", `{}`},
	{OutsideAgent, "outbox", `{}`},
	{OutsideAgent, "log", `{}`},
	{OutsideAgent, "reads", `{}`},
	{OutsideAgent, "sign_ins", `{}`},
	{OutsideAgent, "check_log", `{}`},
	{OutsideAgent, "check_blobs", `{}`},
	{OutsideAgent, "list_clients", `{}`},
	{OutsideAgent, "list_invitations", `{}`},
	{OutsideAgent, "validate_class", `{"definition": {"name": "X"}}`},
	{OutsideAgent, "preview_draft", `{"definition": {"name": "X"}}`},
}

// OutsideTables are the rows the agent asks for beside the samples: the
// system tables, which are read as any table is.
var OutsideTables = []string{"SystemUsers", "SystemGroups", "SystemApps", "SystemClasses"}
