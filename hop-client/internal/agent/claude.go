package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Claude runs Claude Code headless, once per job, with its working folder in
// the box (03-client-execution.md, "The Claude Code connector").
type Claude struct {
	Bin     string   // the claude CLI, as FindClaude found it
	Model   string   // a cheap model: "haiku" unless set
	Sandbox bool     // wrap the whole run in /usr/bin/sandbox-exec
	Environ []string // the client's own environment: only HOME, USER and the CLI's sign-in settings are passed on
}

const sandboxExec = "/usr/bin/sandbox-exec"

// profile is the macOS sandbox a run is wrapped in, a second wall for the
// day the CLI's own limits fail. The run can read the box, its own temp
// folder, the system, and what the CLI itself needs to start and sign in
// (its folder, ~/.claude but the owner's sessions and typed prompts,
// ~/.claude.json, the login keychain). It can write only the box, its temp
// folder and the login keychain, where the CLI renews its sign in, with the
// locks it takes for that: nothing of how the owner's own Claude Code starts, what it remembers or which MCP
// servers it runs. It can start only the CLI and /usr/bin/security: no shell,
// and nothing it wrote. Later rules win over earlier ones. The network rules
// are added by network.
const profile = `(version 1)
(deny default)
(import "system.sb")

(allow process-fork)
(allow process-exec (subpath (param "CLI")) (literal "/usr/bin/security"))
(allow signal (target same-sandbox))
(allow sysctl-read)
(allow mach-lookup)
(allow ipc-posix-shm*)
(allow user-preference-read)
(allow system-socket)
(allow file-read-metadata)

(allow file-read*
  (subpath "/usr") (subpath "/bin") (subpath "/sbin")
  (subpath "/private/etc") (subpath "/private/var/db/mds")
  (subpath "/Library/Preferences") (subpath "/Library/Application Support/ClaudeCode")
  (literal "/dev/tty")
  (regex #"/\.CFUserTextEncoding$")
  (subpath (param "CLI"))
  (subpath (string-append (param "HOME") "/.claude"))
  (prefix (string-append (param "HOME") "/.claude.json"))
  (subpath (string-append (param "HOME") "/Library/Keychains"))
  (subpath (param "BOX"))
  (subpath (param "TMP")))

(allow file-write*
  (subpath (param "BOX"))
  (subpath (param "TMP"))
  (subpath (string-append (param "HOME") "/Library/Keychains"))
  (literal "/dev/null") (literal "/dev/tty")
  ;; Without these the CLI does not renew a sign in that ran out, and says nothing.
  (prefix (string-append (param "HOME") "/.claude/.oauth_refresh.lock"))
  (prefix (string-append (param "HOME") "/.claude/.storage-write.lock"))
  (subpath (string-append (param "HOME") "/.claude.lock")))

(allow file-map-executable (subpath (param "CLI")) (subpath (param "TMP")))

;; The owner's own Claude Code sessions and typed prompts stay closed.
(deny file-read*
  (subpath (string-append (param "HOME") "/.claude/projects"))
  (literal (string-append (param "HOME") "/.claude/history.jsonl")))

(allow network-outbound (literal "/private/var/run/mDNSResponder"))
`

// network lets the run reach its model and nothing else: port 443, and the
// port of ANTHROPIC_BASE_URL when the owner set one.
func network(env []string) string {
	rule := `(allow network-outbound (remote tcp "*:443"))` + "\n"
	u, err := url.Parse(lookup(env, "ANTHROPIC_BASE_URL"))
	if err != nil || u.Host == "" {
		return rule
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	if _, err := strconv.Atoi(port); err != nil {
		return rule
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return rule + fmt.Sprintf(`(allow network-outbound (remote ip "localhost:%s"))`, port) + "\n"
	}
	return rule + fmt.Sprintf(`(allow network-outbound (remote tcp "*:%s"))`, port) + "\n"
}

// sandboxArgs are sandbox-exec's own arguments, before the command it runs.
func sandboxArgs(home, cli, dir, tmp string, env []string) []string {
	return []string{"-p", profile + network(env),
		"-D", "HOME=" + home, "-D", "CLI=" + cli, "-D", "BOX=" + dir, "-D", "TMP=" + tmp}
}

// tools are the only tools a run has: file tools, for an ask only the ones
// that read, and none for a clear. No shell, no web, no MCP server.
func tools(action string) string {
	switch action {
	case "write":
		return "Read,Glob,Grep,Edit,Write"
	case "clear":
		return ""
	}
	return "Read,Glob,Grep"
}

// Command builds the process for one job. The question or instruction goes
// in on standard input, inside the prompt, so it can never be read as a flag.
func (c *Claude) Command(ctx context.Context, j Job) (*exec.Cmd, error) {
	bin, err := filepath.EvalSymlinks(c.Bin)
	if err != nil {
		return nil, err
	}
	model := c.Model
	if model == "" {
		model = "haiku"
	}
	t, words := tools(j.Action), note
	if j.Action == "clear" {
		words = clearNote
	}
	args := []string{"-p", "--model", model,
		"--tools", t}
	if t != "" {
		args = append(args, "--allowedTools", t)
	}
	args = append(args,
		"--permission-mode", "dontAsk", "--permission-prompts", "none",
		"--strict-mcp-config", "--safe-mode", "--restricted",
		"--no-session-persistence", "--disable-slash-commands",
		"--max-turns", "16", "--max-budget-usd", "0.50",
		"--output-format", "text",
		"--append-system-prompt", words)
	env := c.env(j)
	name := bin
	if c.Sandbox {
		args = append(append(sandboxArgs(lookup(env, "HOME"), filepath.Dir(bin), j.Dir, j.Tmp, env), bin), args...)
		name = sandboxExec
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = j.Dir
	cmd.Env = env
	cmd.Stdin = strings.NewReader(Prompt(j))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// The CLI starts helpers of its own: end the whole group when time is up.
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	return cmd, nil
}

// env is the run's whole environment. The owner's shell settings stay out;
// the CLI's sign-in settings come in, so it answers as the owner's Claude Code.
func (c *Claude) env(j Job) []string {
	home := lookup(c.Environ, "HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	name := lookup(c.Environ, "USER")
	if u, err := user.Current(); name == "" && err == nil {
		name = u.Username
	}
	env := []string{
		"HOME=" + home, "USER=" + name, "LOGNAME=" + name,
		"PATH=" + filepath.Dir(c.Bin) + ":/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin",
		"TMPDIR=" + j.Tmp, "CLAUDE_CODE_TMPDIR=" + j.Tmp, "LANG=en_US.UTF-8",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "DISABLE_AUTOUPDATER=1",
	}
	for _, kv := range c.Environ {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "ANTHROPIC_") || k == "CLAUDE_CODE_OAUTH_TOKEN" || k == "CLAUDE_CONFIG_DIR" {
			env = append(env, kv)
		}
	}
	return env
}

// Run runs one job and gives back what the CLI printed.
func (c *Claude) Run(ctx context.Context, j Job) (string, error) {
	cmd, err := c.Command(ctx, j)
	if err != nil {
		return "", err
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		msg := firstLine(out.String())
		if msg == "" {
			msg = firstLine(errOut.String())
		}
		if msg == "" {
			msg = err.Error()
		}
		return "", stoppedWith(strings.ReplaceAll(msg, filepath.Dir(j.Dir), "the box"))
	}
	return strings.TrimSpace(out.String()), nil
}

func lookup(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v
		}
	}
	return ""
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

// maxOutput is the most a scoped run may print before it is killed.
const maxOutput = 8 << 20

// Custom runs a custom action, or its dry run, and gives its record. j.Init
// sees the first line; when it gives false the run is killed at once.
func (c *Claude) Custom(ctx context.Context, j CustomJob) (Record, error) {
	cmd, err := c.ScopedCommand(ctx, j)
	if err != nil {
		return Record{}, err
	}
	return c.scoped(ctx, cmd, j.Init)
}

// Draft is a run that suggests actions for j.Server, and gives its record.
func (c *Claude) Draft(ctx context.Context, j CustomJob) (Record, error) {
	j.Mode = "draft"
	return c.Custom(ctx, j)
}

// Servers is the listing run: the MCP servers of a run, by their shown
// names. It is killed when its first line is read, before any model call.
func (c *Claude) Servers(ctx context.Context, dir, tmp string) ([]ServerState, error) {
	cmd, err := c.ScopedCommand(ctx, CustomJob{Dir: dir, Tmp: tmp, Mode: "list"})
	if err != nil {
		return nil, err
	}
	rec, err := c.scoped(ctx, cmd, func(Record) bool { return false })
	return rec.Servers, err
}

// Account is the address of the claude.ai account Claude Code is signed in with.
func (c *Claude) Account(ctx context.Context, tmp string) (string, error) {
	cmd := exec.CommandContext(ctx, c.Bin, "auth", "status")
	cmd.Env = c.env(Job{Tmp: tmp})
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	var st struct {
		Email string `json:"email"`
	}
	err = json.Unmarshal(out, &st)
	return st.Email, err
}

// scoped starts cmd and reads its stream into a record, line by line.
func (c *Claude) scoped(ctx context.Context, cmd *exec.Cmd, onInit func(Record) bool) (Record, error) {
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Record{}, err
	}
	errOut := &capped{max: 64 << 10}
	cmd.Stderr = errOut
	if err := cmd.Start(); err != nil {
		return Record{}, err
	}
	first := &capped{max: 4 << 10}
	limited := &io.LimitedReader{R: io.TeeReader(out, first), N: maxOutput + 1}
	stopped := false
	rec, readErr := ReadRecord(limited, func(r Record) bool {
		if onInit != nil && !onInit(r) {
			stopped = true
			return false
		}
		return true
	})
	if readErr == nil && limited.N <= 0 {
		readErr = errors.New("the run printed more than 8 MiB")
	}
	if stopped || readErr != nil {
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	waitErr := cmd.Wait()
	switch {
	case ctx.Err() != nil:
		return rec, ctx.Err()
	case readErr != nil:
		return rec, fmt.Errorf("Claude Code stopped: %s", readErr)
	case rec.Started:
		return rec, nil
	}
	msg := firstLine(first.String())
	if msg == "" {
		msg = firstLine(errOut.String())
	}
	if msg == "" && waitErr != nil {
		msg = waitErr.Error()
	}
	if msg == "" {
		msg = "it gave no first line"
	}
	return rec, stoppedWith(msg)
}

// ErrNotNative is said when the sandbox could not start the CLI: a script, as
// npm installs it, starts another program from outside the CLI's folder.
var ErrNotNative = errors.New("hop needs the native install of Claude Code: the one on this Mac starts a program from outside its own folder, which hop's sandbox does not allow.")

// stoppedWith is the error of a run that ended with msg, its first line.
func stoppedWith(msg string) error {
	if strings.HasPrefix(msg, "sandbox-exec: execvp() of ") && strings.HasSuffix(msg, "Operation not permitted") {
		return ErrNotNative
	}
	return fmt.Errorf("Claude Code stopped: %s", msg)
}

// capped keeps the first max bytes written to it.
type capped struct {
	max int
	b   bytes.Buffer
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.b.Len(); room > 0 {
		c.b.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (c *capped) String() string { return c.b.String() }
