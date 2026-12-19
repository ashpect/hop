#!/bin/sh
# Starts hop on this computer: the server, which serves the app, and its
# database, in Docker. The first run makes .env next to this file: new
# secrets, the port (3931, or HOP_PORT), the address other computers use
# (this computer's address on the network, or HOP_ADDRESS), and your
# Anthropic key. Every later run uses that .env as it is, and refuses
# HOP_PORT and HOP_ADDRESS. docs/selfhost.md says more.
set -eu
cd "$(dirname "$0")"

for tool in docker curl openssl; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "hop needs $tool, and it is not on this computer. Install it, then run this again." >&2
    exit 1
  fi
done
if ! docker info >/dev/null 2>&1; then
  echo "Docker is not running, or this user may not use it (docker info says which). Fix that, then run this again." >&2
  exit 1
fi

umask 077
if [ ! -e .env ]; then
  # This hop's name in Docker, one for each folder: another copy of the repo is another hop.
  project=${COMPOSE_PROJECT_NAME:-hop-dev-$(pwd -P | cksum | cut -d ' ' -f 1)}
  # A new .env would hold a password that the database of an earlier start refuses.
  if docker volume inspect "${project}_db" >/dev/null 2>&1; then
    echo "hop's data from an earlier start is still in Docker, in the volume ${project}_db, but deploy/dev/.env," >&2
    echo "which holds the password of its database, is gone. Put your copy of it back in deploy/dev/, then run up.sh again." >&2
    echo "To start again with no data instead, remove that data for good first: docker volume rm ${project}_db" >&2
    exit 1
  fi
  port=${HOP_PORT:-3931}
  address=${HOP_ADDRESS:-}
  if [ -z "$address" ]; then
    if [ "$(uname)" = Darwin ]; then
      address=$(ipconfig getifaddr en0 || ipconfig getifaddr en1 || true)
    else
      address=$(ip route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p')
      [ -n "$address" ] || address=$(hostname -I 2>/dev/null | awk '{print $1}')
    fi
  fi
  if [ -z "$address" ]; then
    echo "hop could not find this computer's address on your network. Give it, such as:" >&2
    echo "  HOP_ADDRESS=192.168.1.10 $0" >&2
    exit 1
  fi
  bind=0.0.0.0
  case $address in
    127.* | localhost) bind=127.0.0.1 ;; # this computer only: nothing else can reach it
  esac
  {
    echo "# Made by up.sh. Keep this file: it holds the secrets of this hop server and the password of its database."
    echo "COMPOSE_PROJECT_NAME=$project"
    echo "HOP_PORT=$port"
    echo "HOP_BIND=$bind"
    echo "PUBLIC_BASE_URL=http://$address:$port"
    echo "JWT_SECRET=$(openssl rand -hex 32)"
    echo "OAUTH_SIGNING_KEY=$(openssl rand -hex 32)"
    echo "DB_PASSWORD=$(openssl rand -hex 32)"
    echo "ANTHROPIC_API_KEY="
  } >.env
  echo "Made deploy/dev/.env."
elif [ -n "${HOP_PORT:-}${HOP_ADDRESS:-}" ]; then
  echo "deploy/dev/.env is there already, and HOP_PORT and HOP_ADDRESS count only on the run that makes it, even one that failed." >&2
  echo "To use another port, change it in HOP_PORT and in PUBLIC_BASE_URL in deploy/dev/.env. For another address, change" >&2
  echo "PUBLIC_BASE_URL. Then run up.sh again without them. docs/selfhost.md says more." >&2
  exit 1
fi
# From here on .env decides, not this shell.
unset COMPOSE_PROJECT_NAME HOP_PORT HOP_BIND PUBLIC_BASE_URL JWT_SECRET OAUTH_SIGNING_KEY DB_PASSWORD

files="-f compose.yaml"
if [ -n "${HOP_FAKE_MODEL:-}" ]; then
  files="$files -f compose.test.yaml"
  warning="!!! FOR TESTS ONLY: the server answers from the fake model $HOP_FAKE_MODEL, not from Claude. !!!"
  echo "$warning"
elif ! grep -q '^ANTHROPIC_API_KEY=.' .env; then
  key=${ANTHROPIC_API_KEY:-}
  if [ -z "$key" ]; then
    echo "hop needs an Anthropic API key. The server uses it for two things: the conversation in which"
    echo "you write a rule, and the check of each question and instruction that another person's agent"
    echo "sends. The server does not start without one. You can make one at"
    echo "https://console.anthropic.com/settings/keys. It is kept in deploy/dev/.env, on this computer."
    if [ ! -t 0 ]; then
      echo "Run up.sh in a terminal to type it, or set ANTHROPIC_API_KEY." >&2
      exit 1
    fi
    printf "Your Anthropic API key (it does not show as you type): "
    stty -echo
    trap 'stty echo; exit 1' INT TERM
    read -r key || key=
    stty echo
    trap - INT TERM
    echo
  else
    echo "Using the ANTHROPIC_API_KEY of this shell. It is kept in deploy/dev/.env."
  fi
  if [ -z "$key" ]; then
    echo "No key was given, so hop was not started." >&2
    exit 1
  fi
  grep -v '^ANTHROPIC_API_KEY=' .env >.env.new
  printf 'ANTHROPIC_API_KEY=%s\n' "$key" >>.env.new
  mv .env.new .env
fi
unset ANTHROPIC_API_KEY

echo "Starting hop. The first time, Docker builds the server and the app: that takes a few minutes."
# shellcheck disable=SC2086 # $files is two or four words
docker compose $files up --detach --build

port=$(sed -n 's/^HOP_PORT=//p' .env)
address=$(sed -n 's/^PUBLIC_BASE_URL=//p' .env)
printf "Waiting for hop to answer"
tries=0
until curl -fsS -o /dev/null "http://127.0.0.1:$port/health" 2>/dev/null; do
  tries=$((tries + 1))
  if [ "$tries" -ge 150 ]; then
    echo
    echo "hop did not answer within 5 minutes. To see why: cd $(pwd) && docker compose logs server" >&2
    exit 1
  fi
  printf "."
  sleep 2
done
echo

where="any computer on your network"
if grep -q '^HOP_BIND=127.0.0.1$' .env; then
  where="this computer"
fi
cat <<EOF

hop is running at $address

1. Make your account: open $address in a browser on $where, click "Sign in", and choose "Make an account".
2. Set up each Mac that shares as a device. With the client built from the hop repo there
   (docs/selfhost.md), run in that repo:
     build/hop init --server $address
3. The people you share with make their accounts at $address too, and connect with you in People.

$address is plain http: what goes to it is not encrypted. Use it only on a network you trust,
such as your home Wi-Fi. Anyone who can reach it can make an account there, and every account's
rule conversation uses your Anthropic key.

To stop hop: deploy/dev/down.sh. Your data is kept, and deploy/dev/up.sh starts it again.
EOF
if [ -n "${warning:-}" ]; then
  echo
  echo "$warning"
fi
