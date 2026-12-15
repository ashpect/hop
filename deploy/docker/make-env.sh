#!/bin/sh
# Makes .env next to this file from sample.env, with new random secrets.
# It prints no secret, and it never overwrites an .env that is already there.
set -eu
cd "$(dirname "$0")"
if [ -e .env ]; then
  echo ".env is already there. Nothing was changed." >&2
  exit 1
fi
db=$(openssl rand -hex 32)
root=$(openssl rand -hex 32)
jwt=$(openssl rand -hex 32)
oauth=$(openssl rand -hex 32)
phoenix=$(openssl rand -hex 32)
admin=$(openssl rand -hex 32)
enc=$(openssl rand -base64 32)
umask 077
sed -e "s|^DB_PASSWORD=\$|&$db|" \
  -e "s|^DB_ROOT_PASSWORD=\$|&$root|" \
  -e "s|^JWT_SECRET=\$|&$jwt|" \
  -e "s|^OAUTH_SIGNING_KEY=\$|&$oauth|" \
  -e "s|^PHOENIX_SECRET=\$|&$phoenix|" \
  -e "s|^PHOENIX_ADMIN_PASSWORD=\$|&$admin|" \
  -e "s|^ENCRYPTION_KEY=\$|&$enc|" \
  sample.env >.env
echo "Made .env. Now put your Anthropic key and HOP_HOST in it."
