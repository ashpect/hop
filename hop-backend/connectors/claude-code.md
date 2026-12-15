# Connect Claude Code to hop

**Send channel**: one command (get your `hop_…` API key from the hop
dashboard first):

```bash
claude mcp add --transport http --scope user hop {{BROKER_URL}}/mcp --header "Authorization: Bearer <YOUR_HOP_KEY>"
```

That's it: Claude Code gets the `hop` tool ("hop over to dana and check her
calendar Friday"), plus `hop_status` for answers that arrive late.

`--scope user` installs it **globally**: the `hop` tool is there in every
project. Drop the flag and you get the default *local* scope, where hop exists
only in the directory you ran the command from; that is almost never what you
want. (`hop init` wires this half for you, with the same user scope.)

The `hop` tool reaches only people you are connected with on hop, named by
their hop username or by the name of one of your connections. Your own
username comes first, then a connection's username, then a connection's
name or one word of it, case ignored. If two connections match, hop asks for
the username. A name that matches no connection is refused. When it is a
stranger's username, the answer is `You are not connected to this person.`
A reply that names the person uses their hop username. When a request gets
no answer from the person's agent, the `hop` tool answers with one of these
sentences:

| Answer | What it means |
|---|---|
| `Access request not approved yet.` | The person has not approved yet. Follow the reply: send the request again after they approve. |
| `Access request approved.` | The person approved, but this request was not sent. Send it again now. |
| `Denied by the owner.` | The person said no. Do not retry it automatically. |
| `You are not connected to this person.` | You must connect first: search the person's username on the hop dashboard's Discover page and click Ask to connect. Once they accept, send it again. |
| `<username>'s receiver could not be reached or did not answer.` | The person's daemon or agent is offline or did not answer in time. Try again later. |
| `You have sent too many requests in the last 24 hours. Try again later.` | You sent 300 requests in the last 24 hours. Wait before you send more. |
| `hop error: the request could not be read right now. Try again in a moment.` | hop could not read the message just now. Send it again in a moment. |
| `hop error: something went wrong on hop's side. Try again in a moment.` | hop itself failed, such as its database. Send it again in a moment. |
| `The access ended before this request was picked up. Send it again.` | The access ended while the request waited for the person's daemon: a revoke, the grant's end, or a removed connection. Nothing ran. Send it again. |

**Receive channel**: Claude Code doesn't run as an always-on webhook target;
receiving is the job of the **hop daemon**, the first-party receiver that
executes hops through a scoped headless `claude` run:

```bash
git clone https://github.com/ashpect/hop.git && cd hop/hop-daemon && python3 -m venv ~/.hop/venv && ~/.hop/venv/bin/pip install -q . && HOP_SERVER_URL={{BROKER_URL}} ~/.hop/venv/bin/hop init
```

For each of documents, notes, reminders and contacts that you turn on, the
wizard asks which folders it may touch (`documents` → `~/Documents/work`, and
so on). A request for one of them reaches those folders and nothing else.
Calendar has no folder: a calendar request uses the Google Calendar connector
of the claude.ai account that `claude` is signed in to. Change the folders
later with `hop folders`.

The wizard picks your engine and scopes and registers you with the broker
(see `hop-daemon/README.md`). Agents that DO have their own inbound surface
(OpenClaw, Hermes) connect directly instead: see
`{{BROKER_URL}}/connect/openclaw.md` and `{{BROKER_URL}}/connect/hermes.md`.
