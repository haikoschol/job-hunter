#!/usr/bin/env bash

set +x
set -euo pipefail
umask 077

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

cd "$(dirname "${BASH_SOURCE[0]}")/.."

admin_key_file="$HOME/.config/sops/age/job-hunter-admin-keys.txt"
[[ -r "$admin_key_file" ]] || fail "Cannot read the admin age key at $admin_key_file."
for tool in sops direnv; do
  command -v "$tool" >/dev/null || fail "$tool is required. Run this from a devenv shell."
done

shopt -s nullglob
set -- secrets.*.enc.env
(( $# > 0 )) || fail "No secrets.*.enc.env files found."

IFS= read -r -p 'Secret name: ' secret_name
if [[ ! "$secret_name" =~ ^[a-zA-Z_][a-zA-Z0-9_]*$ || "$secret_name" == sops_* ]]; then
  fail "Enter a valid environment variable name outside the reserved sops_ prefix."
fi

unset SOPS_AGE_KEY SOPS_AGE_KEY_CMD SOPS_AGE_SSH_PRIVATE_KEY_FILE SOPS_AGE_SSH_PRIVATE_KEY_CMD
export SOPS_AGE_KEY_FILE="$admin_key_file"
for file; do
  [[ -f "$file" && ! -L "$file" && -r "$file" && -w "$file" ]] ||
    fail "Expected a readable, writable encrypted file at $file."
  if grep -q "^${secret_name}=" "$file"; then
    fail "$secret_name already exists in $file."
  fi
  sops decrypt "$file" >/dev/null
done

unset secret_value encoded_value
IFS= read -r -s -p 'Secret value: ' secret_value
printf '\n' >&2
[[ -n "$secret_value" ]] || fail "The secret value cannot be empty."

# Check that the existing dotenv loader can read the value without changing it.
if ! (
  exports=$(printf '%s=%s\n' "$secret_name" "$secret_value" | direnv dotenv bash /dev/stdin 2>/dev/null) || exit 1
  set -- "$secret_name" "$secret_value"
  eval "$exports" 2>/dev/null || exit 1
  [[ "${!1-}" == "$2" ]]
); then
  fail "Direnv cannot load this value unchanged from a dotenv file."
fi

# Escape the characters that JSON strings cannot contain literally.
encoded_value=${secret_value//\\/\\\\}
encoded_value=${encoded_value//\"/\\\"}
encoded_value=${encoded_value//$'\t'/\\t}
encoded_value=${encoded_value//$'\r'/\\r}
encoded_value=${encoded_value//$'\b'/\\b}
encoded_value=${encoded_value//$'\f'/\\f}
[[ ! "$encoded_value" =~ [[:cntrl:]] ]] || fail "The value contains an unsupported control character."
for file; do
  printf '"%s"\n' "$encoded_value" |
    sops set --value-stdin "$file" "[\"$secret_name\"]" ||
    fail "Could not update $file. Earlier files may already contain $secret_name."
done
printf 'Added %s to %s encrypted file(s).\n' "$secret_name" "$#"
