#!/usr/bin/env bash
set -euo pipefail
umask 077

if [[ $# != 5 || $EUID != 0 ]]; then
  echo 'Usage (root): setup-deployment.sh DOMAIN APP_ENV PGPASS WEBHOOK_SECRET DEPLOY_BINARY' >&2
  exit 1
fi

domain=$1
app_env=$2
pgpass=$3
secret_file=$4
binary=$5
source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../infra/deployment" && pwd)

[[ $(uname -s) == Linux && $(uname -m) == x86_64 ]]
[[ $domain =~ ^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$ && $domain == *.* && $domain != *..* ]]
for tool in systemctl useradd getent install jq caddy webhook; do
  command -v "$tool" > /dev/null || { echo "Missing required tool: $tool" >&2; exit 1; }
done
for input in "$app_env" "$pgpass" "$secret_file" "$binary"; do
  [[ -f $input && ! -L $input ]] || { echo 'Inputs must be regular files, not symlinks' >&2; exit 1; }
done
for input in "$app_env" "$pgpass" "$secret_file"; do
  mode=$(stat -c '%a' "$input")
  (( (8#$mode & 077) == 0 )) || { echo 'Configuration inputs must have mode 0600 or stricter' >&2; exit 1; }
done
[[ -x $binary ]]
"$binary" validate-env "$app_env"
[[ $(wc -c < "$secret_file") -le 257 ]]
secret=$(< "$secret_file")
[[ $secret =~ ^[A-Za-z0-9_-]{32,256}$ ]] || { echo 'Secret must contain 32–256 URL-safe characters' >&2; exit 1; }
unset secret

for unit in job-hunter.service job-hunter-webhook.service job-hunter-deploy.path job-hunter-deploy.service; do
  if systemctl is-active --quiet "$unit"; then
    echo "Refusing setup while $unit is active" >&2
    exit 1
  fi
done
for path in /opt/job-hunter /opt/job-hunter/releases /etc/job-hunter /etc/caddy /usr/local/libexec; do
  [[ ! -L $path && ( ! -e $path || -d $path ) ]] || { echo "Unsafe destination: $path" >&2; exit 1; }
done
temporary=$(mktemp -d)
trap 'rm -rf -- "$temporary"' EXIT
jq --rawfile secret "$secret_file" '
  .[0]."trigger-rule".and[0].match.secret = ($secret | rtrimstr("\n"))
  | if (.[0]."trigger-rule".and[0].match.secret | test("^[A-Za-z0-9_-]{32,256}$")) then . else error("Invalid webhook secret file") end
' "$source_dir/hooks.json" > "$temporary/hooks.json"
cat > "$temporary/job-hunter.caddy" <<EOF
$domain {
	handle /hooks/deploy-release {
		request_body {
			max_size 1MB
		}
		reverse_proxy 127.0.0.1:9091
	}
	handle {
		reverse_proxy 127.0.0.1:8080
	}
}
EOF
caddy validate --config "$temporary/job-hunter.caddy" --adapter caddyfile > /dev/null

for pair in "app.env:$app_env" "pgpass:$pgpass" "hooks.json:$temporary/hooks.json"; do
  name=${pair%%:*}
  input=${pair#*:}
  destination="/etc/job-hunter/$name"
  [[ ! -L $destination ]] || { echo 'Refusing symlink configuration' >&2; exit 1; }
  if [[ -e $destination ]] && ! cmp -s -- "$input" "$destination"; then
    echo "Existing $destination differs; rotate configuration explicitly" >&2
    exit 1
  fi
done
if [[ -e /etc/caddy/job-hunter.caddy ]] && ! cmp -s "$temporary/job-hunter.caddy" /etc/caddy/job-hunter.caddy; then
  echo 'Existing Job Hunter Caddy configuration differs; review it explicitly' >&2
  exit 1
fi
for path in /etc/caddy/job-hunter.caddy /usr/local/libexec/job-hunter-deploy; do
  [[ ! -L $path ]]
done
for unit in "$source_dir/"*.service "$source_dir/"*.path; do
  [[ ! -L /etc/systemd/system/$(basename "$unit") ]]
done

if ! getent passwd job-hunter > /dev/null; then
  useradd --system --user-group --home-dir /var/lib/job-hunter --no-create-home --shell /usr/sbin/nologin job-hunter
fi
[[ $(id -u job-hunter) != 0 ]]
[[ $(id -gn job-hunter) == job-hunter ]]
getent passwd job-hunter | awk -F: '$6 == "/var/lib/job-hunter" && $7 == "/usr/sbin/nologin" { found = 1 } END { exit !found }'
install -d -o root -g root -m 0755 /opt/job-hunter /opt/job-hunter/releases /usr/local/libexec
install -d -o root -g root -m 0700 /etc/job-hunter
install -d -o root -g root -m 0755 /etc/caddy
install -o root -g root -m 0600 "$app_env" /etc/job-hunter/app.env
install -o root -g root -m 0600 "$pgpass" /etc/job-hunter/pgpass
install -o root -g root -m 0600 "$temporary/hooks.json" /etc/job-hunter/hooks.json
install -o root -g root -m 0644 "$temporary/job-hunter.caddy" /etc/caddy/job-hunter.caddy
install -o root -g root -m 0755 "$binary" /usr/local/libexec/job-hunter-deploy
for unit in "$source_dir/"*.service "$source_dir/"*.path; do
  install -o root -g root -m 0644 "$unit" "/etc/systemd/system/$(basename "$unit")"
done
systemctl daemon-reload
echo 'Files installed. Services, Caddy routing and the GitHub webhook have not been activated.'
