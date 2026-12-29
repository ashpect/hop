// Command hop is hop's own client on a device (docs/internals.md, part 4):
// the daemon, hop run, and hop CLI, the commands that set it up and look at
// it through its local API (design/07-segregation.md).
//
//	hop init [--server URL] [--name NAME] [--no-browser] [--use-folder]
//	                                                     sign in and set this device up
//	hop run [--no-browser]                               register the hop folder, run requests, serve the app
//	hop service install | remove                         keep hop run going in the background
//	hop status                                           what runs here, and what waits on you
//	hop connect | disconnect                             Claude Code on this device
//	hop link <folder> | unlink <folder>                  share a folder from where it is
//	hop signout                                          sign this device out; hop run ends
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
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/conscience-ai/netlayer/hop-client/internal/client"
)

const usage = `hop: hop's client for this device.

  hop init [--server URL] [--name NAME] [--no-browser] [--use-folder]
                                                       sign in and set this device up; in a terminal it asks
                                                       for the server and the hop folder it was not given
  hop run [--no-browser]                               register the hop folder, run requests, serve the app
  hop service install | remove                         keep hop run going in the background: it starts with
                                                       the computer, and again when it fails

These ask the hop run that runs on this device:
  hop status                                           what runs here, and what waits on you
  hop connect | disconnect                             Claude Code on this device: it can ask through hop, and answer
  hop link <folder> | unlink <folder>                  share a folder from where it is, with read and ask
  hop signout                                          sign this device out; hop run ends, the hop folder stays
  hop open                                             open the app

  hop app [--no-browser]                               the client inside Hop.app: the door, the sign in and the work;
                                                       events on stdout, one JSON object a line; ends with stdin
  hop mcp                                              the MCP server Claude Code starts for this Mac (hop-device): set up custom resources
  hop check-call check <binding.json> | refuse         the check of one call of a custom run, for Claude Code's hook

Every command takes --home and --folder; run, app and the commands that ask the hop run take --door;
run and app take --app. Options come before a folder's name.
hop app's door takes a free port unless --door names one.
With --no-browser, hop run and hop app open nothing on this device: a sign in page is only linked in the app.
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
	local := map[string]bool{"status": true, "connect": true, "disconnect": true, "link": true, "unlink": true, "signout": true, "open": true}
	if cmd == "run" || cmd == "app" || local[cmd] {
		fs.StringVar(&s.Door, "door", s.Door, "the local door, 127.0.0.1:<port> (HOP_DOOR_ADDR)")
	}
	if cmd == "run" || cmd == "app" {
		fs.StringVar(&s.App, "app", s.App, "the built app's folder (HOP_APP_DIR)")
	}
	fs.Parse(os.Args[2:])
	// An option after the folder or the verb would be read as nothing.
	if want := map[string]int{"link": 1, "unlink": 1, "service": 1}[cmd]; (local[cmd] || cmd == "service") && fs.NArg() > want {
		fmt.Fprintf(os.Stderr, "hop %s: %q is one thing too many. Options such as --home come right after hop %s.\n", cmd, fs.Arg(want), cmd)
		os.Exit(2)
	}
	var err error
	// A person at a terminal is asked for what hop init was not given, before
	// Ctrl-C is caught below: it ends the questions as it ends any command.
	if cmd == "init" && client.Terminal(os.Stdin) && client.Terminal(os.Stdout) {
		if s, *server, err = client.AskInit(os.Stdin, os.Stdout, s, *server); err != nil {
			fmt.Fprintln(os.Stderr, client.Words(err.Error()))
			os.Exit(1)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch cmd {
	case "init":
		open := client.OpenHere
		if s.NoBrowser {
			open = nil
		}
		if _, err = client.SignIn(ctx, s, *server, *name, open, os.Stdout); err == nil {
			fmt.Println("Next: hop run starts it, and hop service install keeps it running.")
		}
	case "run":
		err = client.Run(ctx, s, nil)
		if ctx.Err() != nil {
			err = nil
		}
		// Said, and ended well: a service starts hop run again only after a
		// failure, and here there is nothing to try again until hop init.
		if errors.Is(err, client.ErrSignedOut) || errors.Is(err, client.ErrNotSetUp) {
			fmt.Fprintln(os.Stderr, client.Words(err.Error()))
			err = nil
		}
	case "service":
		err = client.Service(ctx, s, fs.Arg(0), os.Stdout)
	case "status":
		err = client.Status(ctx, s, os.Stdout)
	case "connect", "disconnect":
		err = client.ConnectAgent(ctx, s, cmd == "connect", os.Stdout)
	case "link":
		err = client.LinkFolder(ctx, s, fs.Arg(0), os.Stdout)
	case "unlink":
		err = client.UnlinkFolder(ctx, s, fs.Arg(0), os.Stdout)
	case "signout":
		err = client.SignOut(ctx, s, os.Stdout)
	case "app":
		os.Setenv("PATH", client.LoginPath(os.Getenv("SHELL"), os.Getenv("PATH")))
		err = client.App(ctx, s, os.Stdin, os.Stdout)
	case "open":
		err = client.Open(s, client.OpenHere)
	case "mcp":
		err = client.MCP(ctx, s, os.Stdin, os.Stdout)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, client.Words(err.Error()))
		os.Exit(1)
	}
}
