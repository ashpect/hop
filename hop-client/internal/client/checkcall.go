package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// The lines check-call writes on a refusal; Claude Code shows them in the run's record.
const (
	callDry      = "hop: this is a dry run; the call was not sent"
	callNotOurs  = "hop: this call is not the approved one; it was not sent"
	callTwice    = "hop: the approved call was already made once in this run; this one was not sent"
	callUnread   = "hop: the call could not be checked; it was not sent"
	callApproved = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","permissionDecisionReason":"hop: the approved call"}}`
)

// CheckCall is hop check-call, the program of the PreToolUse hook of a
// custom run. It gives the exit code.
//
//	check-call refuse              refuses every call (the dry run)
//	check-call check <binding>     lets through the one call that is the binding, once
//
// Anything unexpected refuses: exit 2 and one line on stderr.
func CheckCall(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	refuse := func(line string) int {
		fmt.Fprintln(stderr, line)
		return 2
	}
	if len(args) == 1 && args[0] == "refuse" {
		return refuse(callDry)
	}
	if len(args) != 2 || args[0] != "check" {
		return refuse(callUnread)
	}
	var binding struct {
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	data, err := os.ReadFile(args[1])
	if err != nil || json.Unmarshal(data, &binding) != nil || binding.Tool == "" || len(binding.Arguments) == 0 {
		return refuse(callUnread)
	}
	in, err := io.ReadAll(io.LimitReader(stdin, 1<<20+1))
	var call struct {
		Tool  string          `json:"tool_name"`
		Input json.RawMessage `json:"tool_input"`
	}
	if err != nil || len(in) > 1<<20 || json.Unmarshal(in, &call) != nil {
		return refuse(callUnread)
	}
	if call.Tool != binding.Tool || !sameJSON(call.Input, binding.Arguments) {
		return refuse(callNotOurs)
	}
	f, err := os.OpenFile(args[1]+".used", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return refuse(callTwice)
	}
	if err != nil || f.Close() != nil {
		return refuse(callUnread)
	}
	fmt.Fprintln(stdout, callApproved)
	return 0
}
