# deploy/prod

Hop on a server with a domain, in Docker. This is how `https://hop.ashpect.me` runs. To try hop on your own Wi-Fi instead, use `deploy/dev`.

Four containers on one network of their own:

- `server`: Hop's Go server.
- `web`: Caddy, the only way in. It serves the web app, passes Hop's own paths to the server, and gets the certificates by itself. It sends the same safety headers with the app as the server does (`appPolicy` in `hop-backend/internal/server/app.go`): an outside address the app loads from must be added in both places, or the browser refuses it.
- `db`: MySQL 8.4, Hop's database.
- `phoenix`: Phoenix, where you see the traces of the rule conversation (project `hop-rules`), on its own host name, with a sign-in. Anyone can reach that page, and its password is what guards it: make it a long one.

Only Caddy's ports 80 and 443 are open. The server and the database are never published.

You need Docker with Compose (Docker Engine 25 or newer). On a new Ubuntu 24.04 server, this installs it, and the second line lets you run `docker` without `sudo` after your next login:

```sh
sudo apt-get update && sudo apt-get install -y docker.io docker-compose-v2 docker-buildx
sudo usermod -aG docker "$USER"
```

## The settings file

```sh
sh deploy/prod/make-env.sh
```

This makes `deploy/prod/.env` from `sample.env`, with new random secrets. It prints no secret, and it never overwrites an `.env` that is already there. Then open `.env` and fill in:

- `ANTHROPIC_API_KEY`: your Anthropic key.
- `HOP_HOST`: Hop's host name, like `hop.example.com`.
- `PHOENIX_HOST`: Phoenix's host name, like `phoenix.example.com`.

For "Continue with Google" on the sign in page, make a Google client. This is optional: without it, people sign in with a password.

1. In the Google Cloud console, open "Google Auth platform". On a project that has none yet, press "Get started": the app's name, a support email, the audience "External", and a contact email.
2. Open "Clients" and press "Create client". Choose "Web application". Under "Authorized redirect URIs" add `https://<HOP_HOST>/api/v1/auth/google/callback`.
3. Open "Audience" and press "Publish app". Until then the app is in "Testing", and Google stops everyone but the test users listed there. Hop asks only for openid, email and profile, which need no review by Google.
4. Put the client's id in `.env` as `GOOGLE_CLIENT_ID` and its secret as `GOOGLE_CLIENT_SECRET`, then run `deploy/prod/up.sh`.

The server logs `google_sign_in=true` at start once both are there.

`sample.env` explains every setting in one line. `.env` holds every secret: never commit it, and keep a copy in a safe place. Do not change a secret once Hop has data, because the data needs the old one. A setting with the same name in your shell wins over `.env`.

The server gets only the settings that `compose.yaml` passes to it, and its image holds no `.env`. A line in `.env` for a server setting that `compose.yaml` does not pass, such as `OAUTH_REDIRECT_HOSTS`, `LOG_LEVEL` or `RULES_ENABLED`, does nothing until you add it under `server: environment:` there.

Before the first start, check that Anthropic's API answers this machine. This sends no key:

```sh
curl -s -o /dev/null -w '%{http_code}\n' -X POST https://api.anthropic.com/v1/messages
```

It must print `401`. If it prints `403`, Anthropic does not serve this machine's region, and Hop cannot work on this machine. This happened with a machine in Hong Kong.

## Start

1. Point the DNS names for Hop and Phoenix at the machine, and open ports 80 and 443 to the internet.
2. Start:
   ```sh
   deploy/prod/up.sh
   ```
   The first start builds the two images. When the command ends, everything is running. Caddy gets the certificates by itself. Hop opens at `https://<HOP_HOST>`, Phoenix at `https://<PHOENIX_HOST>`.
3. Sign in to Phoenix with the email `admin@localhost` and the password `PHOENIX_ADMIN_PASSWORD` from `.env`. Phoenix then asks you for a new password. Then open `https://<PHOENIX_HOST>/settings/users`, press "Add User", and make a user for yourself.
4. Make the key that Hop sends with its traces. Open `https://<PHOENIX_HOST>/settings/api-keys`. Under "System API Keys" press "New Key", name it `hop`, and copy the key. Phoenix shows it only once.
5. Put the key in `.env` as `PHOENIX_API_KEY`, and run `deploy/prod/up.sh` again. Only the server restarts.

Until step 5, Phoenix refuses Hop's traces. Hop itself keeps working.

## Update to a new version

The server holds a plain copy of the repo in `~/hop`, with no git folder. From your own computer, in the repo, one command sends the last commit there and starts it:

```sh
deploy/prod/ship.sh -i ~/.ssh/key.pem user@server
```

Every argument goes to `ssh`. It sends a fresh folder each time, so a file deleted in the repo is gone on the server too, keeps `.env`, and runs `up.sh` there. Only what changed is built and restarted. The server updates its database tables by itself when it starts. `~/hop/COMMIT` names the commit that runs. `~/hop-before` is the copy from before, to go back to.

A page that was open before the update may ask for its old script. Caddy answers 404 for any file under `/assets/` that is not there, so reload the page.

## Status, logs, stop

Run these in `deploy/prod`:

```sh
docker compose ps
docker compose logs -f server
docker compose stop
```

The server's log line "reachable on LAN" shows the container's own address. Ignore it. `docker compose logs web` is Caddy's log.

`docker compose stop` stops the containers and keeps everything. `docker compose down` also removes the containers, and the data still stays. Never add `-v` to `down`, unless you want to delete all data. When Docker starts again, the containers start by themselves, unless you stopped them.

The server counts wrong passwords, sign ups, device sign ins and agents' sign ins by the caller's address, and compares it on the device page. `compose.yaml` sets `TRUST_X_FORWARDED_FOR=true`, so it takes the caller's address from the `X-Forwarded-For` header that Caddy writes. Never set that on a server that is reached without a front door.

If the machine has IPv6 and the Docker network has none, every caller over IPv6 may show as one address, Docker's own gateway, and share one count: 30 sign ups by anyone then shut sign up for all of them for 15 minutes. This was not tried. Before you give `HOP_HOST` an AAAA record, check which address the server sees for a caller over IPv6.

## Where the data is

In three Docker volumes (`docker volume ls` lists them):

- `hop_db`: the database.
- `hop_phoenix`: Phoenix's traces. Phoenix keeps them 30 days. It cleans up once a week, so a trace can stay up to 37 days.
- `hop_caddy`: Caddy's certificates.

## Backup

Keep the backups outside this repo, so that git never takes them. This makes a folder that only you can open:

```sh
mkdir -p -m 700 ~/hop-backups
```

The database, into the file `~/hop-backups/hop-db.sql`, run in `deploy/prod`:

```sh
docker compose exec -T db sh -c 'exec mysqldump -uroot -p"$MYSQL_ROOT_PASSWORD" --single-transaction hop' > ~/hop-backups/hop-db.sql
```

To put that file back into a running setup:

```sh
docker compose exec -T db sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD" hop' < ~/hop-backups/hop-db.sql
```

Phoenix, into the file `~/hop-backups/phoenix-backup.db`. The last line deletes the copy inside the container:

```sh
docker compose exec -T phoenix python3 -c "import sqlite3; s=sqlite3.connect('/home/nonroot/.phoenix/phoenix.db'); d=sqlite3.connect('/tmp/phoenix-backup.db'); s.backup(d); d.close()"
docker compose cp phoenix:/tmp/phoenix-backup.db ~/hop-backups/phoenix-backup.db
docker compose exec -T phoenix python3 -c "import os; os.remove('/tmp/phoenix-backup.db')"
```

Keep a copy of `.env` with the backups. Without its secrets, nobody's sign-in and no agent's sign-in still counts, and the database's password is lost.
