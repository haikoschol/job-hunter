#!/usr/bin/env bash
set +x
set -euo pipefail
umask 077

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

[[ $# -eq 1 && $1 =~ ^[[:alnum:]_.-]+$ ]] ||
  fail "Usage: bash scripts/create-secrets-file.sh <developer-name> (letters, digits, dots, underscores, or hyphens)"

developer_name=$1
secrets_file="secrets.${developer_name}.enc.env"
admin_key_file="${SOPS_ADMIN_AGE_KEY_FILE:-}"
[[ -f .sops.yaml ]] || fail "Run this from the job-hunter repository root."
[[ ! -e "$secrets_file" && ! -L "$secrets_file" ]] || fail "$secrets_file already exists."
[[ -n "$admin_key_file" ]] || fail "Configure SOPS_ADMIN_AGE_KEY_FILE in devenv.local.nix and run this script through devenv."
[[ -r "$admin_key_file" ]] || fail "Cannot read the admin age key file."
command -v sops >/dev/null || fail "Enter the devenv shell to use SOPS."

unset secret_value secret_entries
secret_entries=()
for secret_name in AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY DIGITALOCEAN_TOKEN; do
  IFS= read -r -s -p "$secret_name: " secret_value
  printf '\n' >&2
  [[ -n "$secret_value" ]] || fail "$secret_name is required."
  secret_entries+=("$secret_name=$secret_value")
done
unset secret_value

temp_dir=$(mktemp -d ./.create-secrets.XXXXXXXX)
trap 'rm -f "$temp_dir/$secrets_file"; rmdir "$temp_dir"' EXIT
encrypted_file="$temp_dir/$secrets_file"

printf '%s\n' "${secret_entries[@]}" |
  sops --config .sops.yaml encrypt --filename-override "$secrets_file" \
    --input-type dotenv --output-type dotenv >"$encrypted_file"

unset secret_entries
unset SOPS_AGE_KEY SOPS_AGE_KEY_CMD SOPS_AGE_SSH_PRIVATE_KEY_FILE SOPS_AGE_SSH_PRIVATE_KEY_CMD
export SOPS_AGE_KEY_FILE="$admin_key_file"
sops decrypt "$encrypted_file" >/dev/null
ln "$encrypted_file" "$secrets_file"
printf 'Created %s and verified admin decryption.\n' "$secrets_file"
