# A hop server of your own

This is `deploy/dev`: hop on a computer of your own, to try it at home. One server for the people who share with each other, on a network they trust, such as a home Wi-Fi. It is not for a server on the internet: that is `deploy/prod` (`deploy/prod/README.md`).

The computer that runs the server stays on, and can be a Mac or a Linux computer. The other computers reach it over the network. The Macs that share run hop's client, as on any server (`docs/client.md`).

## The one command

On the server's computer, from the hop repo:

```bash
deploy/dev/up.sh
```

The first time, it:

1. Makes `deploy/dev/.env`, readable by you only: this hop's name in Docker (`COMPOSE_PROJECT_NAME`, `hop-dev-` and a number made from the folder, so another copy of the repo is another hop), new random secrets, the database's password, the port `3931`, and the address the other computers use, which is this computer's address on the network, such as `http://192.168.1.10:3931`.
2. Asks for your Anthropic API key, once, and does not show it as you type. When `ANTHROPIC_API_KEY` is set in your shell, it takes that one instead, and says so. The server uses it for two things: the conversation in which you write a rule, and the check of each question and instruction that another person's agent sends. The server does not start without one. The key stays in `deploy/dev/.env`.
3. Builds the server and the app in Docker, starts the server and its database, and waits until hop answers.
4. Prints the address to open, the line to run on each Mac, and how to stop it.

Every later run uses `deploy/dev/.env` as it is, builds what changed, and starts hop again. It prints no secret.

Two settings count only on the first run, the one that makes `deploy/dev/.env`, even when it fails:

| Setting | What |
|---|---|
| `HOP_PORT=4000 deploy/dev/up.sh` | Another port than 3931 |
| `HOP_ADDRESS=192.168.1.10 deploy/dev/up.sh` | Another address, when the one hop finds is not the one the other computers reach. `HOP_ADDRESS=127.0.0.1` keeps hop on this computer only: nothing else can reach it |

hop finds the address with `ipconfig getifaddr en0` (then `en1`) on a Mac, and with `ip route` or `hostname -I` on Linux.

Once `deploy/dev/.env` is there, `up.sh` refuses the two and says so. To use another port then, change it in `HOP_PORT` and in `PUBLIC_BASE_URL` in `deploy/dev/.env`. For another address, change `PUBLIC_BASE_URL` (and `HOP_BIND`: `127.0.0.1` for an address of this computer only, else `0.0.0.0`). Then run `up.sh` again. After a first run that failed, starting over is simpler: `deploy/dev/down.sh --wipe`, remove `deploy/dev/.env`, and run `up.sh` with the settings.

## What it needs

| What | Why |
|---|---|
| Docker, running (Docker Desktop on a Mac) | It runs the server and its database |
| An Anthropic API key | The rule conversation and the check of questions and instructions. The server does not start without one |
| `curl` and `openssl` | `up.sh` uses them. A Mac has both |

Nothing else on the server's computer: Docker builds the server and the app.

## What the other computers do

Each Mac that shares needs hop's client, built from the hop repo (Go 1.25, Node and npm):

```bash
(cd hop-client && GOFLAGS=-mod=readonly go build -o ../build/hop ./cmd/hop)
(cd hop-frontend && npm ci && npm run build) && rm -rf build/app && cp -R hop-frontend/dist build/app
build/hop init --server http://192.168.1.10:3931
build/hop run
```

`hop init` opens the server's own page "Is this your computer?". Sign in there if it asks, and click "Approve this device". Then `build/hop run` in a terminal of its own, and `build/hop open` opens the app through the client. Every step of the client is in `docs/startup.md`, from step 7.

A computer that only allows and denies needs no client: the app at the server's address, in a browser, signs in on its own.

## How a person signs up and connects

1. Open the server's address in a browser, click "Sign in", and choose "Make an account": a username, a name, an email and a password.
2. On each Mac that shares: `build/hop init --server <the address>`, then `build/hop run` and `build/hop open`. Or the Hop app, from "Download for Mac" on the server's front page: it offers hop's public server, so in its first card click "Another server" and type this address.
3. In the app: Connect Claude Code on the device's page, so it can send requests and answer them. Put a file or a folder in the hop folder (`~/Desktop/hop-shared`): your connections can request it, and nothing is given until you allow it.
4. In People, "Connect a person" with their username. The other person accepts.

A Mac that is set up on another hop server moves here with Change server, in Settings in the app (`docs/client.md`, "Change server"). The account does not move: make one here first.

## What stays rough

- **No "Continue with Google".** Google sends a sign in back only to https, or to http on `127.0.0.1` or `localhost`, so on a Wi-Fi address Google sign in stays off and people sign in with a password.
- **No web agents.** Claude Code, Codex and other agents sign in to hop only over https, or to hop on their own computer. So on a Wi-Fi address `/connect.txt` tells an agent not to add this server. The agent on a set up Mac asks as always.
- **Plain http on the network.** Anyone on the network can read what goes to hop and back: the password at sign in, the files and the answers that are shared. Use it only on a network you trust.
- **Anyone who can reach the address can make an account.** Every account's rule conversation then calls Claude with your Anthropic key, up to 200 messages in 24 hours each.
- **On a Mac, hop sees every caller as one address.** Docker Desktop passes each connection on from an address of its own, so the count of wrong passwords counts everyone together: ten wrong passwords for your username, from anyone on the network, shut your password sign in for 15 minutes. Everyone also shares the 30 sign ups and 30 device sign ins in 15 minutes, and the device page cannot tell that a sign in was started on another network. The app through `hop open` on a device that is set up does not use your password and keeps working.
- **The address must not change.** It is in `deploy/dev/.env` and in every Mac's `config.json`. Give the server's computer a fixed address in your router (often called a DHCP reservation). If it changes anyway: put the new address in `PUBLIC_BASE_URL` in `deploy/dev/.env` and run `up.sh`. Then on each Mac stop `hop run`, put the new address in `server` in `~/.hop-client/config.json`, start `hop run` again, and on the device's page Disconnect Claude Code, then Connect it. Change server in the app is not for this: on the same server under a new address, it adds the Mac a second time.
- **Everyone who shares must be on this one server.** A connection is between two accounts on the same server. A person on another hop server cannot connect with a person here.
- **No link to hop.ashpect.me.** Accounts, connections and devices there are not here, and nothing moves between the two.
- **Only a Mac shares**: the client's box needs macOS. The Mac app is a download (the README, step 1); the terminal client is built from source.

## Stop, start, update

| To | Run | What happens |
|---|---|---|
| Stop | `deploy/dev/down.sh` | The data stays in Docker's volume `<name>_db`, where `<name>` is `COMPOSE_PROJECT_NAME` in `deploy/dev/.env` |
| Start | `deploy/dev/up.sh` | As above. Docker also starts hop again after the computer restarts, as long as Docker itself starts (Docker Desktop: "Start Docker Desktop when you sign in") |
| Update | `git pull`, then `deploy/dev/up.sh` | Builds the new server and app, and starts them on the same data. Then update each Mac: Hop with Update Hop, a client built from source by building it again. Always the server first: Update Hop does not update it, and an older server shows the owner what it does not know, such as the mark behind a connector's name (`Google Calendar#3f9a1c2b`) |
| Remove everything | `deploy/dev/down.sh --wipe` | Asks first, then removes the data for good. `deploy/dev/.env` stays; remove it too for new secrets and a new address |

When hop does not answer, `docker compose logs server`, run in `deploy/dev/`, says why. Its line `reachable on LAN (same wifi)` names the container's own address, which no other computer reaches: the address to use is `PUBLIC_BASE_URL` in `deploy/dev/.env`.

## Back up

The database holds everything hop keeps. A backup while hop runs:

```bash
cd deploy/dev
docker compose exec -T db sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysqldump -uhop --no-tablespaces --single-transaction hop' > ~/hop-backup.sql
```

Keep a copy of `deploy/dev/.env` in a safe place too: it holds the secrets, your key, the password of the database and the name of this hop in Docker. Without it the data cannot be reached; with it, `deploy/dev/` in any copy of the repo reaches it. When `deploy/dev/.env` is gone from its folder (`git clean -xfd`, or a new clone in the same place) and the data of an earlier start is still in Docker, `up.sh` makes no new one: it says to put your copy back, or how to remove the data to start again empty.

To bring a backup back, into a hop that `up.sh` started (an old one, or a new one after a wipe):

```bash
cd deploy/dev
docker compose stop server
docker compose exec -T db sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysql -uhop hop' < ~/hop-backup.sql
docker compose start server
```

## How it is made

| File | What |
|---|---|
| `deploy/dev/compose.yaml` | Two services: the server, and MySQL 8.4 with its data in the named volume `db`. The project's name is `COMPOSE_PROJECT_NAME` in `deploy/dev/.env`, so each folder's hop has containers and a volume of its own. The server waits for the database, has a health check on `/health`, and both restart unless stopped. Only the server's port is published: on every interface, or on `127.0.0.1` only when the address is `127.0.0.1` |
| `deploy/dev/Dockerfile` | Builds the app (Node 22) and the server (Go 1.25), and ends in a small Alpine image that holds both. The server serves the app from the folder `app` next to it. The build context is the repo root, whose `.dockerignore` lets in only the sources of the two |
| `deploy/dev/up.sh`, `deploy/dev/down.sh` | The two commands above |
| `deploy/dev/compose.test.yaml` | For tests only: with `HOP_FAKE_MODEL=<the absolute path of a fake model's script>`, `up.sh` adds it, the server answers from the script in place of Claude (`docs/internals.md`, part 8) and needs no key. `up.sh` says so at the start and at the end |

The server gets `PORT=3931`, `PUBLIC_BASE_URL`, `JWT_SECRET`, `OAUTH_SIGNING_KEY`, `ANTHROPIC_API_KEY` and the database's settings (`docs/startup.md`, "The server's settings"). `deploy/prod/` is the setup for a server with a domain, the way the live site runs. The two share nothing but the repo.

The test of all of it, in Docker for real (`e2e/README.md`): from `e2e/`, `E2E_SELFHOST=1 go test -count=1 -v -run TestSelfHost -timeout 30m .`. It runs `up.sh` with the fake model on `127.0.0.1`, checks that a later run refuses `HOP_PORT` and `HOP_ADDRESS`, makes two accounts and connects them, signs a client in with `hop init`, runs a read sent over `/mcp`, stops and starts hop, checks that `up.sh` makes no new `.env` over the data, brings a backup back after a wipe, and ends with `down.sh --wipe`.
