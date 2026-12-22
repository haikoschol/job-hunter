#!/usr/bin/env bash
set -euo pipefail
umask 077

if [[ $# != 1 || $EUID != 0 ]]; then
  echo 'Usage (root): setup-pgconsole.sh MIGRATION_ROLE' >&2
  exit 1
fi
source_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../infra/pgconsole" && pwd)
config=/etc/job-hunter-pgconsole
account=job_hunter_pgconsole
psql=(runuser -u postgres -- /usr/lib/postgresql/18/bin/psql -X -qAt -v ON_ERROR_STOP=1 -h /var/run/postgresql -p 5432 -d job_hunter)
for tool in docker jq openssl flock runuser useradd getent caddy systemctl; do
  command -v "$tool" > /dev/null || { echo "Missing required tool: $tool" >&2; exit 1; }
done
exec 9>/run/job-hunter-pgconsole-setup.lock
flock -n 9 || { echo 'Another pgconsole setup is running' >&2; exit 1; }
docker compose version > /dev/null
[[ $(docker info --format '{{json .SecurityOptions}}') != *userns* ]]
[[ $(docker info --format '{{json .SecurityOptions}}') != *rootless* ]]
[[ $(printf '%s\n' "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname=:'migration_role' AND rolname <> 'job_hunter_pgconsole')" | "${psql[@]}" -v migration_role="$1") == t ]]

for path in "$config" /opt/job-hunter-pgconsole /etc/caddy; do
  [[ ! -L $path && ( ! -e $path || -d $path ) ]]
done
for path in "$config/login.json" "$config/pgconsole.toml" "$config/login" "$config/runtime.env" /etc/caddy/Caddyfile /etc/caddy/job-hunter-pgconsole.caddy; do
  [[ ! -L $path && ( ! -e $path || -f $path ) ]]
done
if [[ ! -f $config/login.json ]]; then
  [[ ! -e $config/pgconsole.toml ]]
  [[ $("${psql[@]}" -c "SELECT EXISTS (SELECT FROM pg_roles WHERE rolname='job_hunter_pgconsole')") == f ]]
fi
if ! getent passwd "$account" > /dev/null; then
  useradd --system --user-group --home-dir /nonexistent --no-create-home --shell /usr/sbin/nologin "$account"
fi
[[ $(id -u "$account") != 0 && $(id -gn "$account") == "$account" ]]
[[ $(id -G "$account") == "$(id -g "$account")" ]]
getent passwd "$account" | awk -F: '$6 == "/nonexistent" && $7 == "/usr/sbin/nologin" { found = 1 } END { exit !found }'
install -d -o root -g "$account" -m 0750 "$config"
install -d -o root -g root -m 0755 /opt/job-hunter-pgconsole
temporary=$(mktemp -d)
trap 'rm -rf -- "$temporary"' EXIT
if [[ ! -f $config/login.json ]]; then
  openssl rand -hex 32 > "$temporary/password"
  openssl rand -hex 32 > "$temporary/secret"
  jq -n --rawfile password "$temporary/password" --rawfile secret "$temporary/secret" \
    '{email: "admin@jh.zeropatience.net", password: ($password | rtrimstr("\n")), secret: ($secret | rtrimstr("\n"))}' > "$temporary/login.json"
  install -o root -g root -m 0600 "$temporary/login.json" "$config/login.json"
fi
[[ $(stat -c '%u:%a' "$config/login.json") == 0:600 ]]
jq -e '(.email | test("^[A-Za-z0-9._+-]+@[A-Za-z0-9.-]+$")) and
  (.password | test("^[A-Za-z0-9_-]{32,128}$")) and
  (.secret | test("^[A-Za-z0-9_-]{32,128}$"))' "$config/login.json" > /dev/null
jq -nr --rawfile template "$source_dir/pgconsole.toml.template" --slurpfile login "$config/login.json" '
  $template | gsub("@@EMAIL@@"; ($login[0].email | tojson))
  | gsub("@@PASSWORD@@"; ($login[0].password | tojson))
  | gsub("@@SECRET@@"; ($login[0].secret | tojson))
  | gsub("@@MEMBER@@"; ("user:" + $login[0].email | tojson))' > "$temporary/pgconsole.toml"
install -o root -g "$account" -m 0640 "$temporary/pgconsole.toml" "$config/pgconsole.toml"
jq -r '"URL: https://pgconsole.jh.zeropatience.net\nEmail: " + .email + "\nPassword: " + .password' "$config/login.json" > "$temporary/login"
install -o root -g root -m 0600 "$temporary/login" "$config/login"
printf 'PGCONSOLE_UID=%s\nPGCONSOLE_GID=%s\n' "$(id -u "$account")" "$(id -g "$account")" > "$temporary/runtime.env"
install -o root -g root -m 0600 "$temporary/runtime.env" "$config/runtime.env"
install -o root -g root -m 0644 "$source_dir/compose.yaml" /opt/job-hunter-pgconsole/compose.yaml
docker compose --project-name job-hunter-pgconsole --env-file "$config/runtime.env" -f /opt/job-hunter-pgconsole/compose.yaml config --quiet

hba=$("${psql[@]}" -c 'SHOW hba_file')
[[ -f $hba && ! -L $hba ]]
hba_rules=$(dirname -- "$hba")/pg_hba_pgconsole.conf
[[ ! -L $hba_rules && ( ! -e $hba_rules || -f $hba_rules ) ]]
backup=/var/backups/job-hunter-pgconsole/setup-$(date -u +%Y%m%dT%H%M%SZ)-$$
install -d -o root -g root -m 0700 "$backup"
cp -p -- "$hba" "$backup/pg_hba.conf"
if [[ -f $hba_rules ]]; then cp -p -- "$hba_rules" "$backup/pg_hba_pgconsole.conf"; fi
install -o postgres -g postgres -m 0640 "$source_dir/pg_hba.conf" "$hba_rules"
{
  printf 'include pg_hba_pgconsole.conf\n'
  grep -Fvx 'include pg_hba_pgconsole.conf' "$hba" || true
} > "$temporary/pg_hba.conf"
install -o postgres -g postgres -m 0640 "$temporary/pg_hba.conf" "$hba"
if [[ $("${psql[@]}" -c 'SELECT count(*) FROM pg_hba_file_rules WHERE error IS NOT NULL') != 0 ]]; then
  cp -p -- "$backup/pg_hba.conf" "$hba"
  if [[ -f $backup/pg_hba_pgconsole.conf ]]; then cp -p -- "$backup/pg_hba_pgconsole.conf" "$hba_rules"; else rm -f -- "$hba_rules"; fi
  echo 'Invalid authentication rules; previous files restored' >&2
  exit 1
fi
"${psql[@]}" -c 'SELECT pg_reload_conf()' > /dev/null
"${psql[@]}" -1 -v migration_role="$1" < "$source_dir/access.sql" > /dev/null

site=/etc/caddy/job-hunter-pgconsole.caddy
cp -p /etc/caddy/Caddyfile "$backup/Caddyfile"
if [[ -f $site ]]; then cp -p "$site" "$backup/pgconsole.caddy"; fi
install -o root -g root -m 0644 "$source_dir/pgconsole.caddy" "$site"
pending=$(mktemp /etc/caddy/.pgconsole.XXXXXX)
cat /etc/caddy/Caddyfile > "$pending"
if ! grep -Fxq "import $site" "$pending"; then printf '\nimport %s\n' "$site" >> "$pending"; fi
chmod 0644 "$pending"
if ! runuser -u caddy -- caddy validate --config "$pending" --adapter caddyfile; then
  if [[ -f $backup/pgconsole.caddy ]]; then cp -p "$backup/pgconsole.caddy" "$site"; else rm -f "$site"; fi
  rm -f "$pending"
  exit 1
fi
install -o root -g root -m 0644 "$pending" /etc/caddy/Caddyfile
rm -f "$pending"
if ! systemctl reload caddy; then
  cp -p "$backup/Caddyfile" /etc/caddy/Caddyfile
  if [[ -f $backup/pgconsole.caddy ]]; then cp -p "$backup/pgconsole.caddy" "$site"; else rm -f "$site"; fi
  systemctl reload caddy
  exit 1
fi
echo "pgconsole configured. Login: $config/login (root only). Configuration backup: $backup"
