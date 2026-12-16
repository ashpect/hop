# selfhost

Hop on a computer of your own, at home: the server, which serves the app, and its database, in Docker.

```bash
selfhost/up.sh            # the first time: makes .env, asks for your Anthropic key, builds and starts hop
selfhost/down.sh          # stops hop and keeps its data
selfhost/down.sh --wipe   # stops hop and removes its data, after asking
```

It needs Docker and an Anthropic API key, which `up.sh` asks for, or takes from `ANTHROPIC_API_KEY` in the shell and says so. `up.sh` prints the address to open and the `hop init --server` line for each Mac. The address is plain http: use it only on a network you trust. Anyone who can reach it can make an account there. `.env` holds the secrets and is never committed. Everything else, from how a person signs up to backups: `docs/selfhost.md`.
