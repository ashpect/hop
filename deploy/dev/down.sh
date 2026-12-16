#!/bin/sh
# Stops hop. What it keeps (accounts, connections, rules, grants and
# requests) stays in Docker's volume, and up.sh starts it again.
#   ./down.sh          stop, and keep the data
#   ./down.sh --wipe   stop, and remove the data for good; it asks first
set -eu
cd "$(dirname "$0")"

if [ ! -e .env ]; then
  echo "There is no deploy/dev/.env, so hop was not started from this folder." >&2
  exit 1
fi
unset COMPOSE_PROJECT_NAME # .env names this folder's hop, as for up.sh
case "${1:-}" in
  "")
    docker compose down
    echo "hop is stopped. Its data is kept: deploy/dev/up.sh starts it again."
    ;;
  --wipe)
    echo "This removes everything this hop server keeps: every account, connection, rule, grant and request."
    echo "It cannot be undone."
    printf "Type wipe to remove it all: "
    read -r answer || answer=
    if [ "$answer" != wipe ]; then
      echo "Nothing was removed."
      exit 1
    fi
    docker compose down --volumes
    echo "hop is stopped, and its data is removed."
    ;;
  *)
    echo "down.sh stops hop and keeps its data; down.sh --wipe also removes the data." >&2
    exit 2
    ;;
esac
