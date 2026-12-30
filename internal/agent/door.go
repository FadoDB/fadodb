package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// The door for agents is spoken to in the form of the protocol that
// greets nobody: every request says its version (ADR-0064).
const (
	doorAddress     = "/mcp"
	protocolVersion = "2026-07-28"
	metaVersion     = "io.modelcontextprotocol/protocolVersion"
	metaCapable     = "io.modelcontextprotocol/clientCapabilities"
)

// callTime is how long one call at the door may take. A wait for
// changes is let to run its 60 seconds and what the server adds.
const callTime = 2 * time.Minute

// answerBytes is the most of an answer the runner reads.
const answerBytes = 32 << 20

// memberSandbox is the member of a command's object that names the
// sandbox of the server to carry it out in.
const memberSandbox = "sandbox"

// errNotLetIn says the door did not take the credential: a pass that
// ended, a grant its person ended, or a key the server does not know.
var errNotLetIn = errors.New("the door does not take the runner's credential")

// door is the door for agents of one server, for one caller.
type door struct {
	// base is the server's address, with no path.
	base string
	web  *http.Client
	// bearer answers the credential of the next request: a key, or a
	// pass renewed in time.
	bearer func(ctx context.Context) (string, error)
	// agent is what the runner calls itself to the server.
	agent string
	ids   atomic.Int64
}

// offered is one tool of the door, as far as the runner needs it.
type offered struct {
	// reads: the door marks the tool as one that only reads.
	reads bool
	// keyed: the tool takes a key, so sent again it makes no second
	// commit.
	keyed bool
	// inSandbox: the tool takes the name of a sandbox of the server, and
	// is then carried out there (ADR-0137, item 13).
	inSandbox bool
}

// rpcError is the error of the protocol itself, not a refusal of the
// database.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("the door answered %d: %s", e.Code, e.Message) }

// tools asks the door which tools it offers this caller.
func (d *door) tools(ctx context.Context) (map[string]offered, error) {
	var listed struct {
		Tools []struct {
			Name        string `json:"name"`
			InputSchema struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"inputSchema"`
			Annotations struct {
				ReadOnlyHint bool `json:"readOnlyHint"`
			} `json:"annotations"`
		} `json:"tools"`
	}
	if err := d.ask(ctx, "tools/list", "", nil, &listed); err != nil {
		return nil, err
	}
	out := make(map[string]offered, len(listed.Tools))
	for _, t := range listed.Tools {
		_, keyed := t.InputSchema.Properties["key"]
		_, inSandbox := t.InputSchema.Properties[memberSandbox]
		out[t.Name] = offered{reads: t.Annotations.ReadOnlyHint, keyed: keyed, inSandbox: inSandbox}
	}
	return out, nil
}

// call runs one command as a tool of the door. It answers the text the
// server wrote, and whether that text is a refusal of the database.
func (d *door) call(ctx context.Context, name string, args json.RawMessage) (text string, refused bool, err error) {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	var called struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	params := map[string]any{"name": name, "arguments": args}
	if err := d.ask(ctx, "tools/call", name, params, &called); err != nil {
		return "", false, err
	}
	var words []string
	for _, c := range called.Content {
		if c.Type == "text" {
			words = append(words, c.Text)
		}
	}
	return strings.TrimSpace(strings.Join(words, "\n")), called.IsError, nil
}

// ask sends one request of the protocol and reads its result into out.
func (d *door) ask(ctx context.Context, method, name string, params map[string]any, out any) error {
	if params == nil {
		params = map[string]any{}
	}
	params["_meta"] = map[string]any{metaVersion: protocolVersion, metaCapable: map[string]any{}}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": d.ids.Add(1), "method": method, "params": params})
	if err != nil {
		return err
	}
	// A server that is full says so and asks to be tried again; the
	// runner tries a few times and then gives the call up.
	for try := 0; ; try++ {
		status, text, err := d.post(ctx, method, name, body)
		if err != nil {
			return err
		}
		switch {
		case status == http.StatusUnauthorized:
			return errNotLetIn
		case status == http.StatusServiceUnavailable && try < 5:
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
			continue
		}
		var got struct {
			Result json.RawMessage `json:"result"`
			Error  *rpcError       `json:"error"`
		}
		if err := json.Unmarshal(text, &got); err != nil {
			return fmt.Errorf("what answered at %s%s is no door for agents (status %d)", d.base, doorAddress, status)
		}
		if got.Error != nil {
			return got.Error
		}
		if got.Result == nil {
			return fmt.Errorf("the door answered %s with no result (status %d)", method, status)
		}
		return json.Unmarshal(got.Result, out)
	}
}

// post sends the body to the door and answers the status and the text.
func (d *door) post(ctx context.Context, method, name string, body []byte) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, callTime)
	defer cancel()
	credential, err := d.bearer(ctx)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.base+doorAddress, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("MCP-Protocol-Version", protocolVersion)
	req.Header.Set("Mcp-Method", method)
	if name != "" {
		req.Header.Set("Mcp-Name", name)
	}
	if d.agent != "" {
		req.Header.Set("User-Agent", d.agent)
	}
	resp, err := d.web.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("the server at %s did not answer: %w", d.base, err)
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(io.LimitReader(resp.Body, answerBytes))
	if err != nil {
		return 0, nil, fmt.Errorf("the answer of %s broke off: %w", d.base, err)
	}
	return resp.StatusCode, text, nil
}

// refusalOf reads the code and the words of a refusal of the database,
// as the server wrote it.
func refusalOf(text string) (code, message string) {
	var r struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(text), &r) != nil {
		return "", text
	}
	return r.Error.Code, r.Error.Message
}
