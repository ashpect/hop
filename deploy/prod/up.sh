#!/bin/sh
# Starts hop on a server with a domain, or updates it to the code in this
# copy of the repo: builds what changed and starts it on the same data.
# It needs .env next to this file (make-env.sh makes it). README.md says more.
set -eu
cd "$(dirname "$0")"

if [ ! -e .env ]; then
  echo "There is no deploy/prod/.env. Make it first: sh make-env.sh, then put ANTHROPIC_API_KEY, HOP_HOST and PHOENIX_HOST in it." >&2
  exit 1
fi
if ! docker info >/dev/null 2>&1; then
  echo "Docker is not running, or this user may not use it (docker info says which). Fix that, then run this again." >&2
  exit 1
fi

# --wait ends when every container is healthy; web's check asks the server's /health.
docker compose up --detach --build --wait

echo
echo "hop is running at https://$(sed -n 's/^HOP_HOST=//p' .env)"
echo "To stop it and keep everything: cd deploy/prod && docker compose stop"
