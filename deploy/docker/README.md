# Hop in containers

This folder starts all of Hop on one machine with Docker. There are four containers on one private network:

- `server`: Hop's Go server.
- `web`: Caddy, the only way in. It serves the web app and passes Hop's own paths to the server.
- `db`: MySQL 8.4, Hop's database.
- `phoenix`: Phoenix, where you see the traces of the rule conversation (project `hop-rules`).

The server and the database are never published. The same files start Hop in two ways:

- **Local.** Plain HTTP on this computer, so a phone or a laptop on the same Wi-Fi can open Hop. Phoenix has no sign-in here, so it opens on this computer only.
- **With a domain.** HTTPS with real certificates. Hop and Phoenix each get their own host name. Phoenix has a sign-in.

You need Docker with Compose (Docker Engine 25 or newer). On a new Ubuntu 24.04 server, this installs it, and the second line lets you run `docker` without `sudo` after your next login:

```sh
sudo apt-get update && sudo apt-get install -y docker.io docker-compose-v2 docker-buildx
sudo usermod -aG docker "$USER"
```

Run every command below in this folder:

```sh
cd deploy/docker
```

## The settings file

```sh
sh make-env.sh
```

This makes `.env` from `sample.env`, with new random secrets. It prints no secret, and it never overwrites an `.env` that is already there. Then open `.env` and fill in:

- `ANTHROPIC_API_KEY`: your Anthropic key.
- `HOP_HOST`: for the local way, this computer's Wi-Fi address (on a Mac `ipconfig getifaddr en0` shows it). For the domain way, Hop's host name.

`sample.env` explains every setting in one line. `.env` holds every secret: never commit it, and keep a copy in a safe place. Do not change a secret once Hop has data, because the data needs the old one. A setting with the same name in your shell wins over `.env`.

Hop refuses a receiver on a private address, such as `192.168.1.20`: `ALLOW_PRIVATE_ENDPOINTS` is `false` unless `.env` sets it. For the local way, set `ALLOW_PRIVATE_ENDPOINTS=true` only if a push daemon or an agent listens on a private address. A pull daemon, the hop daemon's default, has no address and needs nothing. The domain way keeps it `false` whatever `.env` says.

OAuth sign-ins, such as claude.ai's or ChatGPT's, go back only to `claude.ai`, `claude.com` or `chatgpt.com`, or to an app on the same computer as the browser. That is the server's default for `OAUTH_REDIRECT_HOSTS`.

The server gets only the settings that `compose.yaml` and `compose.domain.yaml` pass to it, and its image holds no `.env`. A line in `.env` for a server setting the compose files do not pass, such as `OAUTH_REDIRECT_HOSTS`, `LOG_LEVEL`, `RULES_ENABLED` or `CLERK_ISSUER`, changes nothing. The server uses its default. Sign in with Google is off here. The web image is built with no Clerk key, so the web app shows no Google button. The server has no `CLERK_ISSUER`, so `/api/v1/auth/clerk` answers 501.

Before the first start, check that Anthropic's API answers this machine. This sends no key:

```sh
curl -s -o /dev/null -w '%{http_code}\n' -X POST https://api.anthropic.com/v1/messages
```

It must print `401`. If it prints `403`, Anthropic does not serve this machine's region, and Hop cannot work on this machine. This happened with a machine in Hong Kong.

## Start, the local way

```sh
docker compose up -d --build --wait
```

The first start builds the two images. When the command ends, everything is running.

- Hop: `http://<HOP_HOST>:8080`, from any device on the same Wi-Fi. On this computer `http://localhost:8080` works too.
- Phoenix: `http://localhost:6006`, on this computer only.

`HOP_PORT` and `PHOENIX_PORT` in `.env` change the two ports. `HOP_BIND=127.0.0.1` keeps Hop on this computer. If the Wi-Fi address changes, put the new one in `HOP_HOST` and run the start command again.

Over plain HTTP, the browser may block the Copy buttons. Then select the text by hand.

## Start, with a domain

1. Point the DNS names for Hop and Phoenix at the machine, and open ports 80 and 443 to the internet.
2. In `.env`, set `HOP_HOST` (like `hop.example.com`) and `PHOENIX_HOST` (like `phoenix.example.com`).
3. Start:
   ```sh
   docker compose -f compose.yaml -f compose.domain.yaml up -d --build --wait
   ```
   Caddy gets the certificates by itself. Hop opens at `https://<HOP_HOST>`, Phoenix at `https://<PHOENIX_HOST>`.
4. Sign in to Phoenix with the email `admin@localhost` and the password `PHOENIX_ADMIN_PASSWORD` from `.env`. Phoenix then asks you for a new password. Then open `https://<PHOENIX_HOST>/settings/users`, press "Add User", and make a user for yourself with the role admin and an email that is not public. Use that user from now on. Everyone knows `admin@localhost`, and 5 wrong passwords lock an email for 5 minutes.
5. Make the key that Hop sends with its traces. Open `https://<PHOENIX_HOST>/settings/api-keys`. Under "System API Keys" press "New Key", name it `hop`, and copy the key. Phoenix shows it only once.
6. Put the key in `.env` as `PHOENIX_API_KEY`, and run the start command of step 3 again. Only the server restarts.

Until step 6, Phoenix refuses Hop's traces. Hop itself keeps working.

With a domain, every `docker compose` command needs both files: `docker compose -f compose.yaml -f compose.domain.yaml ...`.

## Status and logs

```sh
docker compose ps
docker compose logs -f server
```

The server's log line "reachable on LAN" shows the container's own address. Ignore it.

`docker compose logs web` is Caddy's log. When the server can't be reached, Caddy writes each request there with its headers, and shows `Authorization`, `Cookie` and `X-Hop-Secret` as `REDACTED`.

The server counts wrong passwords per account and per client address. It takes the client's address from the `X-Forwarded-For` header that Caddy sets, and it trusts that header only from a loopback or private address. Caddy reaches it on this setup's private network, so that holds here. Keep the server unpublished: a device on a private network, such as the same Wi-Fi, that reached the server directly could write its own `X-Forwarded-For`. If Docker shows Caddy every client as one address, all clients share one count.

## Stop

```sh
docker compose stop
```

This stops the containers and keeps everything. `docker compose down` also removes the containers, and the data still stays. Never add `-v` to `down`, unless you want to delete all data.

While the server or the database is down or restarting, a pull daemon's poll gets an error (502 or 500), and the daemon keeps trying until the server answers again. Only a 401, when the server does not know the daemon or its secret, stops it.

When Docker starts again, the containers start by themselves, unless you stopped them. On a Mac, Docker Desktop starts after a restart of the computer only when "Start Docker Desktop when you sign in to your computer" is on (Docker Desktop, Settings, General). Otherwise open Docker Desktop yourself.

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

The database, into the file `~/hop-backups/hop-db.sql`:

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

Keep a copy of `.env` with the backups. Without `ENCRYPTION_KEY`, the daemon secrets and agent tokens in the database cannot be read. Then every owner must register their receiver again (`hop init`, or `hop_setup` for an agent), and until they do, their pull daemon gets 500 and keeps trying.

## Update to a new version

```sh
git pull
docker compose up -d --build --wait
```

With a domain, add `-f compose.yaml -f compose.domain.yaml` after `docker compose`. Only what changed is built and restarted. The server updates its database tables by itself when it starts.

A page that was open before the update may ask for its old script. Caddy answers 404 for any file under `/assets/` that is not there, so reload the page.

Caddy's log from before this version can hold a pull daemon's `X-Hop-Secret`, from any time the server could not be reached. After an update from an older version, clear that log once by making the `web` container new, which deletes its old log:

```sh
docker compose up -d --force-recreate web
```

With a domain, add `-f compose.yaml -f compose.domain.yaml` after `docker compose` here too.
