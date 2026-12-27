package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// maxLine is the longest line of a run's stream that is read.
const maxLine = 1 << 20

// ReadRecord reads a run's stream-json from r, line by line, into a Record.
// onInit, when not nil, is called with the record once the first line (init)
// is read; when it gives false, ReadRecord stops reading and gives the record.
func ReadRecord(r io.Reader, onInit func(Record) bool) (Record, error) {
	var rec Record
	br := bufio.NewReader(r)
	calls := map[string]int{} // tool_use id to its index in rec.Calls
	for {
		line, tooLong, err := ReadLine(br, maxLine)
		if tooLong {
			return rec, errors.New("a line of the run's output is longer than 1 MiB")
		}
		if len(bytes.TrimSpace(line)) > 0 && readLineInto(&rec, calls, line) && onInit != nil && !onInit(rec) {
			return rec, nil
		}
		if err == io.EOF {
			return rec, nil
		}
		if err != nil {
			return rec, err
		}
	}
}

// ReadLine reads one line of at most max bytes. A longer one is reported and
// not kept.
func ReadLine(r *bufio.Reader, max int) (line []byte, tooLong bool, err error) {
	for {
		chunk, err := r.ReadSlice('\n')
		if !tooLong {
			if len(line)+len(chunk) > max+1 { // the newline is not counted
				tooLong, line = true, nil
			} else {
				line = append(line, chunk...)
			}
		}
		if err != bufio.ErrBufferFull {
			return line, tooLong, err
		}
	}
}

// streamLine is the part of one line of stream-json that a record reads.
type streamLine struct {
	Type       string          `json:"type"`
	Subtype    string          `json:"subtype"`
	Tools      []string        `json:"tools"`
	MCPServers []ServerState   `json:"mcp_servers"`
	Message    json.RawMessage `json:"message"`
	Meta       []struct {
		ID       string `json:"id"`
		Decision struct {
			Decision string `json:"decision"`
			Source   string `json:"source"`
		} `json:"permission_decision"`
	} `json:"tool_result_meta"`
	IsError    bool              `json:"is_error"`
	Denials    []json.RawMessage `json:"permission_denials"`
	Structured json.RawMessage   `json:"structured_output"`
	Result     json.RawMessage   `json:"result"`
}

type contentBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
	Text      string          `json:"text"`
}

// readLineInto adds one line to the record. It says whether the line was the
// first init line. A line that is not a JSON object is skipped.
func readLineInto(rec *Record, calls map[string]int, line []byte) (init bool) {
	var l streamLine
	if json.Unmarshal(line, &l) != nil {
		return false
	}
	switch l.Type {
	case "system":
		if l.Subtype != "init" || rec.Started {
			return false
		}
		rec.Started, rec.Tools, rec.Servers = true, l.Tools, l.MCPServers
		return true
	case "assistant":
		id, bs := blocksOf(l.Message)
		for _, b := range bs {
			if b.Type == "tool_use" {
				calls[b.ID] = len(rec.Calls)
				rec.Calls = append(rec.Calls, Call{Message: id, Tool: b.Name, Input: b.Input})
			}
		}
	case "user":
		_, bs := blocksOf(l.Message)
		for _, b := range bs {
			i, ok := calls[b.ToolUseID]
			if b.Type != "tool_result" || !ok {
				continue
			}
			c := &rec.Calls[i]
			c.Answered, c.IsError, c.Text = true, b.IsError, resultText(b.Content)
			for _, m := range l.Meta {
				if m.ID == b.ToolUseID {
					c.Decision, c.Source = m.Decision.Decision, m.Decision.Source
				}
			}
		}
	case "result":
		d := &Done{Subtype: l.Subtype, IsError: l.IsError, Denials: len(l.Denials)}
		if s := bytes.TrimSpace(l.Structured); len(s) > 0 && string(s) != "null" {
			d.Structured = l.Structured
		}
		if l.IsError { // Claude Code's own words on why it stopped; else it is the model's answer
			var said string
			json.Unmarshal(l.Result, &said)
			d.Problem = firstLine(said)
		}
		rec.Done = d
	}
	return false
}

// blocksOf is a message's id and its content blocks, read only when the message
// is an object whose content is a list.
func blocksOf(message json.RawMessage) (string, []contentBlock) {
	var m struct {
		ID      string          `json:"id"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(message, &m) != nil {
		return "", nil
	}
	var bs []contentBlock
	json.Unmarshal(m.Content, &bs)
	return m.ID, bs
}

// resultText is a tool result's text: a string, or its text blocks joined.
func resultText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var bs []contentBlock
	json.Unmarshal(content, &bs)
	var parts []string
	for _, b := range bs {
		if b.Type == "text" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}
