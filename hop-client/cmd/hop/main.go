// Command hop is hop's own client on a device (docs/internals.md, part 4).
//
//	hop init --server URL [--name NAME] [--no-browser] [--use-folder]
//	                                                     sign in and set this device up
//	hop run [--no-browser]                               register the hop folder, run requests, serve the app
//	hop open                                             open the app through the running hop run
//	hop app [--no-browser]                               the client inside Hop.app: events on stdout, ends with stdin
//	hop mcp                                              the MCP server Claude Code starts for this Mac (hop-device): set up custom resources
//	hop check-call check <binding.json> | refuse         the check of one call of a custom run, for Claude Code's hook
//
// Settings: HOP_CLIENT_HOME (--home), HOP_FOLDER (--folder), HOP_DOOR_ADDR
// (--door), HOP_APP_DIR (--app), HOP_CLAUDE_BIN, HOP_CLAUDE_MODEL,
// HOP_SANDBOX=off, and HOP_FAKE_AGENT and HOP_UPDATE_URL for tests. hop mcp
// also takes HOP_CLAUDE_CONFIG_DIR, the CLAUDE_CONFIG_DIR of the hop that
// added it to Claude Code.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/conscience-ai/netlayer/hop-client/internal/client"
)

const usage = `hop: hop's client for this device.

  hop init --server URL [--name NAME] [--no-browser] [--use-folder]
                                                       sign in and set this device up
  hop run [--no-browser]                               register the hop folder, run requests, serve the app
  hop open                                             open the app
  hop app [--no-browser]                               the client inside Hop.app: the door, the sign in and the work;
                                                       events on stdout, one JSON object a line; ends with stdin
  hop mcp                                              the MCP server Claude Code starts for this Mac (hop-device): set up custom resources
  hop check-call check <binding.json> | refuse         the check of one call of a custom run, for Claude Code's hook

Every command takes --home and --folder; run, open and app take --door; run and app take --app.
hop app's door takes a free port unless --door names one.
With --no-browser, hop run and hop app open nothing on this Mac: a sign in page is only linked in the app.
`

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "check-call" { // the hook of a custom run: nothing else is set up
		os.Exit(client.CheckCall(os.Args[2:], os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) < 2 || os.Args[1] == "help" || os.Args[1] == "-h" || os.Args[1] == "--help" {
		fmt.Print(usage)
		return
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	s := client.FromEnv(os.Getenv)
	cmd := os.Args[1]
	fs := flag.NewFlagSet("hop "+cmd, flag.ExitOnError)
	fs.StringVar(&s.Home, "home", s.Home, "the client's own folder (HOP_CLIENT_HOME)")
	fs.StringVar(&s.Folder, "folder", s.Folder, "the hop folder (HOP_FOLDER); default: the one of hop init, or ~/Desktop/hop-shared")
	server := fs.String("server", "", "init: the hop server's address")
	name := fs.String("name", "", "init: this device's name (default: the computer's name)")
	if cmd == "init" {
		fs.BoolVar(&s.UseFolder, "use-folder", false, "take a hop folder that already holds things")
	}
	fs.BoolVar(&s.NoBrowser, "no-browser", false, "init: print the sign in address, do not open it; run and app: open nothing on this Mac")
	if cmd == "app" {
		s.Door = "127.0.0.1:0"
	}
	if cmd == "run" || cmd == "open" || cmd == "app" {
		fs.StringVar(&s.Door, "door", s.Door, "the local door, 127.0.0.1:<port> (HOP_DOOR_ADDR)")
	}
	if cmd == "run" || cmd == "app" {
		fs.StringVar(&s.App, "app", s.App, "the built app's folder (HOP_APP_DIR)")
	}
	fs.Parse(os.Args[2:])

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	switch cmd {
	case "init":
		open := func(u string) error { return exec.Command("/usr/bin/open", u).Run() }
		if s.NoBrowser {
			open = nil
		}
		_, err = client.SignIn(ctx, s, *server, *name, open, os.Stdout)
	case "run":
		err = client.Run(ctx, s, nil)
		if ctx.Err() != nil {
			err = nil
		}
	case "app":
		os.Setenv("PATH", client.LoginPath(os.Getenv("SHELL"), os.Getenv("PATH")))
		err = client.App(ctx, s, os.Stdin, os.Stdout)
	case "open":
		err = client.Open(s, func(u string) error { return exec.Command("/usr/bin/open", u).Run() })
	case "mcp":
		err = client.MCP(ctx, s, os.Stdin, os.Stdout)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
