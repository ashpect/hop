package agent

import (
	"bytes"
	"context"
	"fmt"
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

// profile is the macOS sandbox a run is wrapped in. The run can read the box,
// what the CLI itself needs and the system; it can write only the box, its
// own temp folder, and the CLI's own state and sign-in (~/.claude,
// ~/.claude.json, the login keychain). Nothing in the box may be started.
// Later rules win over earlier ones. The network rules are added by network.
const profile = `(version 1)
(deny default)
(import "system.sb")

(allow process-fork)
(allow process-exec)
(deny process-exec (subpath (param "BOX")))
(allow signal (target same-sandbox))
(allow sysctl-read)
(allow mach-lookup)
(allow ipc-posix-shm*)
(allow user-preference-read)
(allow system-socket)
(allow file-read-metadata)

(allow file-read*
  (subpath "/usr") (subpath "/bin") (subpath "/sbin") (subpath "/opt/homebrew")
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
  (subpath (string-append (param "HOME") "/.claude"))
  (prefix (string-append (param "HOME") "/.claude.json"))
  (subpath (string-append (param "HOME") "/Library/Keychains"))
  (literal "/dev/null") (literal "/dev/tty"))

(allow file-map-executable (subpath (param "CLI")) (subpath (param "TMP")))

;; The owner's own Claude Code sessions and typed prompts stay closed.
(deny file-read*
  (subpath (string-append (param "HOME") "/.claude/projects"))
  (literal (string-append (param "HOME") "/.claude/history.jsonl")))
;; Nor may a run change how the owner's own Claude Code starts.
(deny file-write*
  (literal (string-append (param "HOME") "/.claude/settings.json"))
  (literal (string-append (param "HOME") "/.claude/settings.local.json"))
  (literal (string-append (param "HOME") "/.claude/CLAUDE.md"))
  (subpath (string-append (param "HOME") "/.claude/hooks"))
  (subpath (string-append (param "HOME") "/.claude/agents"))
  (subpath (string-append (param "HOME") "/.claude/skills"))
  (subpath (string-append (param "HOME") "/.claude/commands"))
  (subpath (string-append (param "HOME") "/.claude/plugins")))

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

// tools are the only tools a run has: file tools, and for an ask only the
// ones that read. No shell, no web, no MCP server.
func tools(action string) string {
	if action == "write" {
		return "Read,Glob,Grep,Edit,Write"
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
	t := tools(j.Action)
	args := []string{"-p",
		"--model", model,
		"--tools", t, "--allowedTools", t,
		"--permission-mode", "dontAsk", "--permission-prompts", "none",
		"--strict-mcp-config", "--safe-mode", "--restricted",
		"--no-session-persistence", "--disable-slash-commands",
		"--max-turns", "16", "--max-budget-usd", "0.50",
		"--output-format", "text",
		"--append-system-prompt", note,
	}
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
		return "", fmt.Errorf("Claude Code stopped: %s", strings.ReplaceAll(msg, filepath.Dir(j.Dir), "the box"))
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
