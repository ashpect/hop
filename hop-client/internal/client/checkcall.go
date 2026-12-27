package client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"
)

// The lines check-call writes on a refusal; Claude Code shows them in the run's record.
const (
	callDry      = "hop: this is a dry run; the call was not sent"
	callNotOurs  = "hop: this call is not the approved one; it was not sent"
	callTwice    = "hop: the approved call was already made once in this run; this one was not sent"
	callLate     = "hop: the time of this run is over; the call was not sent"
	callUnread   = "hop: the call could not be checked; it was not sent"
	callApproved = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","permissionDecisionReason":"hop: the approved call","updatedInput":%s}}`
)

// CheckCall is hop check-call, the program of the PreToolUse hook of a
// custom run. It gives the exit code.
//
//	check-call refuse              refuses every call (the dry run)
//	check-call check <binding>     lets through one call of the binding's tool, with the binding's arguments
//
// A model does not always copy arguments as they are, and with none to copy it
// makes some up. So what it wrote is never what is sent: Claude Code sends
// updatedInput in its place.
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
		Until     *time.Time      `json:"until"`
	}
	data, err := os.ReadFile(args[1])
	if err != nil || json.Unmarshal(data, &binding) != nil || binding.Tool == "" || len(binding.Arguments) == 0 {
		return refuse(callUnread)
	}
	in, err := io.ReadAll(io.LimitReader(stdin, 1<<20+1))
	var call struct {
		Tool string `json:"tool_name"`
	}
	if err != nil || len(in) > 1<<20 || json.Unmarshal(in, &call) != nil {
		return refuse(callUnread)
	}
	if call.Tool != binding.Tool {
		return refuse(callNotOurs)
	}
	if binding.Until != nil && time.Now().After(*binding.Until) { // the Mac slept, and the request ended meanwhile
		return refuse(callLate)
	}
	f, err := os.OpenFile(args[1]+".used", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return refuse(callTwice)
	}
	if err != nil || f.Close() != nil {
		return refuse(callUnread)
	}
	sent, _ := json.Marshal(binding.Arguments) // on one line, each number as it was
	fmt.Fprintf(stdout, callApproved+"\n", sent)
	return 0
}
