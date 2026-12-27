package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// ownTool is a tool as a url server lists it itself. Claude Code's record has
// only names; a connector's list never reaches hop.
type ownTool struct {
	Name        string `json:"name"`
	InputSchema struct {
		Required []string `json:"required"`
	} `json:"inputSchema"`
	Annotations struct {
		ReadOnly    *bool `json:"readOnlyHint"`
		Destructive *bool `json:"destructiveHint"`
	} `json:"annotations"`
}

// listTools is initialize and tools/list of a url server.
func listTools(ctx context.Context, address string) ([]ownTool, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	session, version := "", ""
	call := func(id int, method string, params, out any) error {
		msg := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if id > 0 {
			msg["id"] = id
		}
		body, _ := json.Marshal(msg)
		req, err := http.NewRequestWithContext(ctx, "POST", address, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if session != "" {
			req.Header.Set("Mcp-Session-Id", session)
		}
		if version != "" {
			req.Header.Set("MCP-Protocol-Version", version)
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return fmt.Errorf("%s: %d", method, resp.StatusCode)
		}
		if s := resp.Header.Get("Mcp-Session-Id"); s != "" {
			session = s
		}
		if id == 0 {
			return nil
		}
		// One JSON object, or a stream whose data lines each hold one.
		lines := bufio.NewScanner(io.LimitReader(resp.Body, 4<<20))
		lines.Buffer(nil, 4<<20)
		if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
			lines.Split(func(data []byte, end bool) (int, []byte, error) {
				if end && len(data) > 0 {
					return len(data), data, nil
				}
				return 0, nil, nil
			})
		}
		for lines.Scan() {
			var got struct {
				ID     int             `json:"id"`
				Result json.RawMessage `json:"result"`
			}
			if json.Unmarshal(bytes.TrimPrefix(lines.Bytes(), []byte("data:")), &got) == nil && got.ID == id && got.Result != nil {
				return json.Unmarshal(got.Result, out)
			}
		}
		return errors.New(method + ": no result")
	}
	defer func() { // the end of the session: many servers keep one until they start again
		if session == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "DELETE", address, nil)
		if err != nil {
			return
		}
		req.Header.Set("Mcp-Session-Id", session)
		req.Header.Set("MCP-Protocol-Version", version)
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
	var hello struct {
		Version string `json:"protocolVersion"`
	}
	if err := call(1, "initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "hop", "version": "1"}}, &hello); err != nil {
		return nil, err
	}
	version = hello.Version
	if err := call(0, "notifications/initialized", map[string]any{}, nil); err != nil {
		return nil, err
	}
	var all []ownTool
	for id, cursor := 2, ""; id < 12; id++ { // ten pages
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var page struct {
			Tools []ownTool `json:"tools"`
			Next  string    `json:"nextCursor"`
		}
		if err := call(id, "tools/list", params, &page); err != nil {
			return nil, err
		}
		if all = append(all, page.Tools...); page.Next == "" {
			break
		}
		cursor = page.Next
	}
	return all, nil
}

// listed is what a url server's own list says against an action.
func listed(tools []ownTool, a DraftAction) string {
	i := slices.IndexFunc(tools, func(t ownTool) bool { return t.Name == a.Tool })
	if i < 0 {
		return "" // the dry run says it, with the tools there are
	}
	t := tools[i]
	var args map[string]json.RawMessage
	json.Unmarshal(a.Arguments, &args)
	left := slices.DeleteFunc(slices.Clone(t.InputSchema.Required), func(n string) bool { _, ok := args[n]; return ok })
	if len(left) > 0 {
		return fmt.Sprintf("%s needs %s, which the arguments of %s leave out.", a.Tool, listWith(left, " and "), a.Name)
	}
	h := t.Annotations // destructive says something only of a tool that does not say it reads; many servers write it on every tool
	if !a.Changes && (h.ReadOnly != nil && !*h.ReadOnly || h.ReadOnly == nil && h.Destructive != nil && *h.Destructive) {
		return fmt.Sprintf("its server says that %s changes something. Set changes of %s to true.", a.Tool, a.Name)
	}
	return ""
}
