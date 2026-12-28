package mcp

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/conscience-ai/netlayer/internal/app/requests"
	"github.com/conscience-ai/netlayer/internal/app/wire"
)

// The newer path: the MCP protocol of 2026-07-28, hand-written in front of
// go-sdk on /mcp (docs/internals.md, 5.7). Every request stands alone: one
// JSON-RPC object in, one JSON answer out, no session and no event stream.
// An agent that sends the tasks extension gets a task for a hop_request
// that has to wait, follows it with tasks/get, and can take it back with
// tasks/cancel.

const (
	modernVersion = "2026-07-28"
	tasksExt      = "io.modelcontextprotocol/tasks"
)

// rpcError is a JSON-RPC error.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// call is one JSON-RPC message of the newer path, with what hop reads of it.
type call struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		Name      string          `json:"name"`
		TaskID    string          `json:"taskId"`
		Arguments json.RawMessage `json:"arguments"`
		Meta      struct {
			Version string `json:"io.modelcontextprotocol/protocolVersion"`
			Caps    struct {
				Extensions map[string]json.RawMessage `json:"extensions"`
			} `json:"io.modelcontextprotocol/clientCapabilities"`
		} `json:"_meta"`
	} `json:"params"`
}

// tasks says whether the client sent the tasks extension.
func (c *call) tasks() bool {
	_, ok := c.Params.Meta.Caps.Extensions[tasksExt]
	return ok
}

// answer writes one JSON-RPC answer: result, or e when it is not nil.
func answer(w http.ResponseWriter, status int, id json.RawMessage, result any, e *rpcError) {
	out := map[string]any{"jsonrpc": "2.0", "id": id}
	if len(id) == 0 {
		out["id"] = nil
	}
	if e != nil {
		out["error"] = e
	} else {
		out["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(out)
}

// headerName is the Mcp-Name header, decoded when it is base64.
func headerName(v string) (string, bool) {
	if inner, ok := strings.CutPrefix(v, "=?base64?"); ok {
		if inner, ok = strings.CutSuffix(inner, "?="); ok {
			b, err := base64.StdEncoding.DecodeString(inner)
			return string(b), err == nil
		}
	}
	return v, true
}

// modern serves one request of the newer path. Its checks run in the order
// of 5.7; the credential was checked by the gate, and is read again here.
func (s *Server) modern(w http.ResponseWriter, r *http.Request) {
	// A question or an instruction is at most 4000 characters, so a megabyte
	// is far more than any real request. A longer body is a parse error.
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	var object map[string]json.RawMessage
	var c call
	if err != nil || json.Unmarshal(body, &object) != nil || object == nil || json.Unmarshal(body, &c) != nil {
		answer(w, http.StatusBadRequest, nil, nil, &rpcError{Code: -32700, Message: "Parse error"})
		return
	}
	if string(c.ID) == "null" {
		c.ID = nil
	}
	if v := r.Header.Get("MCP-Protocol-Version"); v != modernVersion {
		answer(w, http.StatusBadRequest, c.ID, nil, &rpcError{Code: -32022, Message: "Unsupported protocol version",
			Data: map[string]any{"supported": []string{modernVersion}, "requested": v}})
		return
	}
	if len(c.ID) == 0 { // a notification
		w.WriteHeader(http.StatusAccepted)
		return
	}
	mismatch := func(header string) {
		answer(w, http.StatusBadRequest, c.ID, nil, &rpcError{Code: -32020, Message: "Header mismatch: " + header})
	}
	if c.Params.Meta.Version != modernVersion {
		mismatch("MCP-Protocol-Version")
		return
	}
	if m, ok := r.Header["Mcp-Method"]; ok && (len(m) != 1 || m[0] != c.Method) {
		mismatch("Mcp-Method")
		return
	}
	isTask := c.Method == "tasks/get" || c.Method == "tasks/update" || c.Method == "tasks/cancel"
	if n, ok := r.Header["Mcp-Name"]; ok && (c.Method == "tools/call" || isTask) {
		want := c.Params.Name
		if isTask {
			want = c.Params.TaskID
		}
		got, good := "", len(n) == 1
		if good {
			got, good = headerName(n[0])
		}
		if !good || got != want {
			mismatch("Mcp-Name")
			return
		}
	}
	switch c.Method {
	case "server/discover", "ping", "tools/list", "tools/call", "tasks/get", "tasks/update", "tasks/cancel":
	default:
		answer(w, http.StatusNotFound, c.ID, nil, &rpcError{Code: -32601, Message: "Method not found"})
		return
	}
	if isTask && !c.tasks() {
		answer(w, http.StatusBadRequest, c.ID, nil, &rpcError{Code: -32021, Message: "Missing required client capability",
			Data: map[string]any{"requiredCapabilities": map[string]any{"extensions": map[string]any{tasksExt: map[string]any{}}}}})
		return
	}
	ok := func(result map[string]any) {
		result["resultType"] = "complete"
		answer(w, http.StatusOK, c.ID, result, nil)
	}
	switch c.Method {
	case "server/discover":
		ok(map[string]any{"supportedVersions": []string{modernVersion},
			"capabilities": map[string]any{"tools": map[string]any{}, "extensions": map[string]any{tasksExt: map[string]any{}}},
			"_meta":        map[string]any{"io.modelcontextprotocol/serverInfo": map[string]any{"name": "hop", "version": "1.0.0"}}})
		return
	case "ping":
		ok(map[string]any{})
		return
	case "tools/list":
		ok(map[string]any{"tools": s.tools})
		return
	case "tools/call":
		if c.Params.Name != "hop_offers" && c.Params.Name != "hop_request" {
			answer(w, http.StatusOK, c.ID, nil, &rpcError{Code: -32602, Message: "Unknown tool: " + c.Params.Name})
			return
		}
	}

	who, err := s.caller(r.Header)
	var bad Unauthenticated
	switch {
	case errors.As(err, &bad): // revoked in the instant after the gate
		http.Error(w, bad.Error(), http.StatusUnauthorized)
		return
	case err != nil:
		slog.Error("mcp credential check", "err", err)
		answer(w, http.StatusOK, c.ID, nil, &rpcError{Code: -32603, Message: "Internal error"})
		return
	}
	notFound := &rpcError{Code: -32602, Message: "Failed to retrieve task: Task not found"}
	failed := func(where string, err error) {
		if errors.Is(err, requests.ErrNotFound) {
			answer(w, http.StatusOK, c.ID, nil, notFound)
			return
		}
		slog.Error("mcp", "where", where, "err", err)
		answer(w, http.StatusOK, c.ID, nil, &rpcError{Code: -32603, Message: "Internal error"})
	}

	switch c.Method {
	case "tools/call":
		args := c.Params.Arguments
		if len(args) == 0 {
			args = json.RawMessage("{}")
		}
		// The 2026-07-28 spec makes an input error a tool's own error; go-sdk
		// answers -32602 on the old path.
		const unread = "the arguments could not be read."
		if c.Params.Name == "hop_offers" {
			var in wire.OffersArgs
			if json.Unmarshal(args, &in) != nil {
				ok(toolResult("hop error: "+unread, wire.Offers{People: []wire.Offer{}}, true))
				return
			}
			res, out := s.offersFor(who, in)
			ok(toolResult(textOf(res), out, res.IsError))
			return
		}
		var in wire.RequestArgs
		if json.Unmarshal(args, &in) != nil {
			const why = unread + ` Every one is a string, and params is an object of strings, such as {"count": "10"}.`
			ok(toolResult("hop error: "+why, wire.RequestOutcome{Said: why}, true))
			return
		}
		s.asked(who)
		if !c.tasks() {
			reply := s.deps.Requests.Ask(r.Context(), who, in)
			ok(toolResult(reply.Text, reply.Outcome, reply.Bad))
			return
		}
		reply, t := s.deps.Requests.AskTask(r.Context(), who, in)
		if t == nil {
			ok(toolResult(reply.Text, reply.Outcome, reply.Bad))
			return
		}
		answer(w, http.StatusOK, c.ID, taskResult(t, "task"), nil)
	case "tasks/get":
		t, err := s.deps.Requests.Task(who, c.Params.TaskID)
		if err != nil {
			failed("tasks/get", err)
			return
		}
		answer(w, http.StatusOK, c.ID, taskResult(t, "complete"), nil)
	case "tasks/cancel":
		if err := s.deps.Requests.TakeBack(who, c.Params.TaskID); err != nil {
			failed("tasks/cancel", err)
			return
		}
		ok(map[string]any{})
	case "tasks/update": // nothing to update: hop asks no input of a task
		if err := s.deps.Requests.Mine(who, c.Params.TaskID); err != nil {
			failed("tasks/update", err)
			return
		}
		ok(map[string]any{})
	}
}

// textOf is the one text block of a go-sdk tool result.
func textOf(res *mcpsdk.CallToolResult) string {
	if len(res.Content) == 1 {
		if t, ok := res.Content[0].(*mcpsdk.TextContent); ok {
			return t.Text
		}
	}
	return ""
}

// toolResult is a tool's result on the newer path: one text block and the
// structured outcome, as the go-sdk path answers it.
func toolResult(text string, structured any, isError bool) map[string]any {
	out := map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "structuredContent": structured}
	if isError {
		out["isError"] = true
	}
	return out
}

// taskResult is a task as the newer path answers it (5.7): resultType task
// when tools/call starts it, complete for tasks/get. A task is never
// forgotten while its request exists, so it has no ttl.
func taskResult(t *requests.Task, resultType string) map[string]any {
	out := map[string]any{"resultType": resultType, "taskId": t.ID, "status": t.Status,
		"createdAt": requests.Stamp(t.CreatedAt), "lastUpdatedAt": requests.Stamp(t.UpdatedAt),
		"ttlMs": nil, "pollIntervalMs": t.PollMs}
	if t.Message != "" {
		out["statusMessage"] = t.Message
	}
	if t.Result != nil {
		out["result"] = toolResult(t.Result.Text, t.Result.Outcome, false)
	}
	return out
}
