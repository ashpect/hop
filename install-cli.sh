#!/bin/sh
# Installs hop, the command, on a Linux computer: the client that is inside
# the Hop app, for a computer with no window, such as a server. It downloads
# the newest hop and puts it in ~/.local/bin. Run it again to update.
#
#   curl -fsSL https://github.com/ashpect/hop/releases/latest/download/install-cli.sh | sh
#
# HOP_INSTALL_DIR puts it somewhere else. HOP_CLI_URL takes hop from another
# address, such as an older release.
set -eu

# Everything runs from the last line, so a script cut off on its way does nothing.
main() {
  if [ "$(uname)" != Linux ]; then
    echo "This installs hop on Linux. On a Mac, install the Hop app: https://github.com/ashpect/hop#readme" >&2
    exit 1
  fi
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *)
      echo "hop is built for x86_64 and arm64. This computer is $(uname -m)." >&2
      exit 1
      ;;
  esac
  url=${HOP_CLI_URL:-https://github.com/ashpect/hop/releases/latest/download/hop-linux-$arch}
  dir=${HOP_INSTALL_DIR:-$HOME/.local/bin}
  mkdir -p "$dir"
  dir=$(cd "$dir" && pwd)
  was=0
  [ -e "$dir/hop" ] && was=1

  tmp=$(mktemp "$dir/.hop.XXXXXX")
  trap 'rm -f "$tmp"' EXIT
  echo "Downloading hop..."
  if ! curl -fsSL --retry 3 --connect-timeout 20 --speed-limit 1024 --speed-time 60 -o "$tmp" "$url"; then
    echo "hop could not be downloaded from $url. Nothing was changed." >&2
    exit 1
  fi
  chmod 755 "$tmp"
  if ! "$tmp" help > /dev/null 2>&1; then
    echo "What was downloaded does not run on this computer. Nothing was changed." >&2
    exit 1
  fi
  mv -f "$tmp" "$dir/hop"
  trap - EXIT

  echo "hop is in $dir."
  case ":$PATH:" in
    *":$dir:"*) ;;
    *) echo "That folder is not on your PATH. Add it: export PATH=\"$dir:\$PATH\"" ;;
  esac
  if [ "$was" = 1 ]; then
    echo "A hop that runs now is still the old one. Start it again: hop service install, or stop hop run and start it."
  else
    echo "Next: hop init"
  fi
}

main "$@"
