#!/bin/sh
# Updates hop on the server from your own computer: sends the last commit of
# this repo there and starts it with up.sh. Every argument goes to ssh, and
# the last one names the server:
#   deploy/prod/ship.sh -i ~/.ssh/key.pem user@server
# The server holds a plain copy of the repo in ~/hop, with its settings in
# ~/hop/deploy/prod/.env. The copy from before stays in ~/hop-before.
set -eu
cd "$(dirname "$0")/../.."

if [ $# -lt 1 ]; then
  echo "usage: deploy/prod/ship.sh [ssh options] user@server" >&2
  exit 2
fi
if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
  echo "There are changes that are not committed. ship.sh sends the last commit only: commit them first." >&2
  exit 1
fi
commit=$(git rev-parse --short HEAD)

# ssh itself answers 255 when it cannot reach the server; 1 is the test's own no.
ssh "$@" 'test -e ~/hop/deploy/prod/.env' || {
  if [ $? -eq 255 ]; then
    echo "The server could not be reached. Nothing was sent." >&2
  else
    echo "The server has no ~/hop/deploy/prod/.env. For a first start, see deploy/prod/README.md." >&2
  fi
  exit 1
}
echo "Sending $commit to the server."
# A fresh folder each time, so a file deleted in the repo is gone there too.
ssh "$@" 'rm -rf ~/hop-new && mkdir ~/hop-new'
git archive HEAD | ssh "$@" 'tar -x -C ~/hop-new'
ssh "$@" "set -e
  cp -p ~/hop/deploy/prod/.env ~/hop-new/deploy/prod/.env
  echo $commit > ~/hop-new/COMMIT
  rm -rf ~/hop-before
  mv ~/hop ~/hop-before
  mv ~/hop-new ~/hop
  ~/hop/deploy/prod/up.sh"
echo "The server runs $commit. The copy from before is in ~/hop-before there."
