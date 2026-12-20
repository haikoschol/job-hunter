#!/usr/bin/env bash
set -euo pipefail
umask 077

if [[ $# != 1 || $EUID != 0 || ! $1 =~ ^jh-[0-9a-f]{12}$ ]]; then
  echo 'Usage (root): activate-deployment.sh FIRST_RELEASE_TAG' >&2
  exit 1
fi
[[ -f /etc/caddy/job-hunter.caddy && ! -L /etc/caddy/job-hunter.caddy ]]
[[ ! -L /etc/caddy/Caddyfile ]]
cd /etc/caddy
temporary=$(mktemp /etc/caddy/.job-hunter-activate.XXXXXX)
trap 'rm -f -- "$temporary"' EXIT
if [[ -e Caddyfile ]]; then
  cat Caddyfile > "$temporary"
fi
if ! grep -Fxq 'import /etc/caddy/job-hunter.caddy' "$temporary"; then
  printf '\nimport /etc/caddy/job-hunter.caddy\n' >> "$temporary"
fi
caddy validate --config "$temporary" --adapter caddyfile

/usr/local/libexec/job-hunter-deploy bootstrap "$1"
if [[ -e Caddyfile ]]; then
  cp -p Caddyfile "Caddyfile.before-job-hunter-$(date -u +%Y%m%dT%H%M%SZ)"
fi
install -o root -g root -m 0644 "$temporary" Caddyfile
systemctl enable job-hunter.service caddy.service
systemctl enable --now job-hunter-webhook.service job-hunter-deploy.path
if systemctl is-active --quiet caddy.service; then
  systemctl reload caddy.service
else
  systemctl start caddy.service
fi
echo 'Application and webhook listener activated. Configure the matching signed release webhook in GitHub.'
