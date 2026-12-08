# Developer onboarding

A new developer starts by asking their coding agent to follow this guide. Run commands from the repository root. The project admin encrypts each developer’s secrets file for two age recipients so the developer and the admin can each decrypt it with their own key.

## Set up the admin age key once

The project admin runs the following in `devenv shell -- bash`. Share the public recipient printed by `age-keygen -y` with onboarding agents. Keep the private key on the admin’s machine.

```bash
(
  set -eu
  umask 077
  admin_key_file="$HOME/.config/sops/age/job-hunter-admin-keys.txt"
  mkdir -p "$(dirname "$admin_key_file")"
  if [[ ! -e "$admin_key_file" ]]; then
    age-keygen -o "$admin_key_file"
  fi
  age-keygen -y "$admin_key_file"
)
```

Use the admin identity only for individual SOPS commands. Keep it separate from the identity used by direnv, which expects exactly one decryptable `secrets.*.enc.env` file.

## Developer’s coding agent

### Choose a name and create the branch

Ask the developer what name to use for both the secrets filename and the onboarding branch. For example, `alice` gives `secrets.alice.enc.env`, branch `onboarding-alice`, and PR title `Onboard alice`.

Create `onboarding-<name>` from the repository’s current default branch. Preserve any unrelated local changes and check that the chosen filename does not already have a rule in [`.sops.yaml`](../.sops.yaml).

### Set up tools and generate the age key

1. Check that `nix`, `devenv`, and `direnv` are on the developer’s `PATH`. Install any missing tools using the platform instructions. [Nix and devenv installation](https://devenv.sh/getting-started/#installation) · [direnv installation](https://direnv.net/docs/installation.html)
2. Enable the direnv hook in the developer’s interactive shell and restart the shell. For zsh, put `eval "$(direnv hook zsh)"` at the end of `~/.zshrc`. For Bash, use `eval "$(direnv hook bash)"` at the end of `~/.bashrc`. Wait until the PR is merged before authorizing the repository’s `.envrc`. [direnv shell hooks](https://direnv.net/docs/hook.html)
3. Run `devenv shell -- bash` to get `age-keygen` before direnv can load the secrets. Run the following block on the developer’s machine. It reuses an existing key at the selected path and prints only the public recipient.

```bash
(
  set -eu
  umask 077
  key_file="${SOPS_AGE_KEY_FILE:-$HOME/.config/sops/age/job-hunter-keys.txt}"
  mkdir -p "$(dirname "$key_file")"
  if [[ ! -e "$key_file" ]]; then
    age-keygen -o "$key_file"
  fi
  age-keygen -y "$key_file"
)
```

If the developer keeps the key elsewhere, set `SOPS_AGE_KEY_FILE` to its absolute path in their local shell configuration before the direnv hook.

### Open the onboarding PR

Append a rule under the existing `creation_rules` in `.sops.yaml`. Replace `alice` with the chosen name and use the developer’s and admin’s public recipients as a comma-separated list. Get the admin recipient from the project admin. Escape any regex metacharacters in the filename so the rule matches only that file.

```yaml
  - path_regex: '^secrets\.alice\.enc\.env$'
    age: >-
      age1...developer,
      age1...admin
```

Commit the new `.sops.yaml` rule, push `onboarding-<name>`, and open a PR against the default branch titled `Onboard <name>`. Name the expected secrets file in the PR description and note that the admin will add it before merging. Keep the private age key on the developer’s machine.

## Project admin

Review and approve the PR after checking that the new rule matches the developer’s filename and includes both expected public recipients. Check out the PR branch so your commit lands in the same PR.

Create S3 credentials for the developer with **Object Read & Write** permission scoped to `job-hunter-tf-state`. OpenTofu uses these credentials and the bucket’s S3 endpoint to store state. Use the cf CLI for Cloudflare operations unless the project has a Wrangler configuration file. [Cloudflare R2 credentials](https://developers.cloudflare.com/r2/get-started/s3/#2-generate-api-credentials)

Create a DigitalOcean personal access token for the developer in the team that owns the infrastructure. Select **Custom Scopes** and grant the resource permissions OpenTofu needs, including any read permissions for data sources and delete permissions for resources it must replace or destroy. Store the token as `DIGITALOCEAN_TOKEN` so the DigitalOcean provider picks it up from the environment. [Create a DigitalOcean token](https://docs.digitalocean.com/reference/api/create-personal-access-token/) · [Token scopes](https://docs.digitalocean.com/reference/api/scopes/) · [Provider reference](https://docs.digitalocean.com/reference/terraform/reference/)

Run `devenv shell -- bash` on the PR branch and run the following block after changing `alice` to match the new rule. Enter the credentials in the local terminal. The pipe sends the values to SOPS, which encrypts them for both recipients from `.sops.yaml`. Only the encrypted output is written to disk. [SOPS stdin workflow](https://getsops.io/docs/usage/advanced/#encrypting-and-decrypting-from-other-programs)

```bash
(
  set +x
  set -euo pipefail
  set -o noclobber
  umask 077
  secrets_file=secrets.alice.enc.env
  if [[ -e "$secrets_file" || -L "$secrets_file" ]]; then
    printf 'Already exists: %s\n' "$secrets_file" >&2
    exit 1
  fi

  IFS= read -r -s -p 'R2 access key ID: ' access_key
  printf '\n' >&2
  IFS= read -r -s -p 'R2 secret access key: ' secret_key
  printf '\n' >&2
  IFS= read -r -p 'R2 S3 endpoint URL: ' endpoint
  IFS= read -r -s -p 'DigitalOcean token: ' digitalocean_token
  printf '\n' >&2
  if [[ -z "$access_key" || -z "$secret_key" || -z "$endpoint" || -z "$digitalocean_token" ]]; then
    printf 'The R2 settings and DigitalOcean token are required.\n' >&2
    exit 1
  fi

  encrypted=$(
    printf '%s\n' \
      "AWS_ACCESS_KEY_ID=$access_key" \
      "AWS_SECRET_ACCESS_KEY=$secret_key" \
      'AWS_REGION=auto' \
      "AWS_ENDPOINT_URL_S3=$endpoint" \
      "DIGITALOCEAN_TOKEN=$digitalocean_token" |
      sops --config .sops.yaml encrypt --filename-override "$secrets_file" \
        --input-type dotenv --output-type dotenv
  )
  printf '%s\n' "$encrypted" >"$secrets_file"
)
```

Include any other settings for that developer in the same dotenv stream. Verify admin access with `SOPS_AGE_KEY_FILE="$HOME/.config/sops/age/job-hunter-admin-keys.txt" sops decrypt secrets.alice.enc.env >/dev/null`, using the actual filename. Commit only the new `secrets.<name>.enc.env` file, push the commit to the PR branch, and merge the PR once the required checks pass. Keep plaintext values and private keys out of the PR, logs, and repository.

## Developer’s coding agent after merge

Update the developer’s checkout to the merged default branch. Review [`.envrc`](../.envrc), run `direnv allow` from the repository root, and verify that a fresh direnv invocation exports the expected values without printing them.

```bash
(
  unset AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_REGION AWS_ENDPOINT_URL_S3 DIGITALOCEAN_TOKEN
  direnv exec . bash -euc '
    test -n "$AWS_ACCESS_KEY_ID"
    test -n "$AWS_SECRET_ACCESS_KEY"
    test "$AWS_REGION" = auto
    test -n "$AWS_ENDPOINT_URL_S3"
    test -n "$DIGITALOCEAN_TOKEN"
    test ! -e .env && test ! -L .env
  '
)
```

With the shell hook active, direnv loads the matching file when the developer enters the repository.

## Add or rotate credentials in an existing file

Run the following in a devenv Bash shell on the admin’s machine. Change the filename and `OPENAI_API_KEY` to the file and variable you’re updating. The example handles API tokens made of letters, digits, underscores, and hyphens. For other values, pass a JSON-encoded string directly from the secret manager to `sops set --value-stdin`. SOPS adds or replaces the selected field and preserves the other entries and recipients.

```bash
(
  set +x
  set -euo pipefail
  secrets_file=secrets.alice.enc.env
  admin_key_file="$HOME/.config/sops/age/job-hunter-admin-keys.txt"
  IFS= read -r -s -p 'New credential value: ' credential
  printf '\n' >&2
  [[ "$credential" =~ ^[A-Za-z0-9_-]+$ ]] || exit 1

  printf '"%s"\n' "$credential" |
    SOPS_AGE_KEY_FILE="$admin_key_file" \
      sops set --value-stdin "$secrets_file" '["OPENAI_API_KEY"]'
  SOPS_AGE_KEY_FILE="$admin_key_file" sops decrypt "$secrets_file" >/dev/null
)
```

For a rotation, issue the replacement credential at the provider first. Update related values together, such as the R2 access key ID and secret access key, and commit the resulting encrypted file. After the developer pulls the update, have them verify direnv loads the expected variable without printing its value and confirm the new credential works. Then revoke the old credential at the provider.
