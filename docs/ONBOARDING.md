# Developer onboarding

A new developer starts by asking their coding agent to follow this guide. Run commands from the repository root. The project admin encrypts each developer’s secrets file for two age recipients so the developer and the admin can each decrypt it with their own key.

## Set up the admin age key once

The project admin runs the following in `devenv shell -- bash`. Keep the private key on the admin’s machine.

```bash
(
  set -eu
  umask 077
  admin_key_file="/absolute/path/to/admin-age-key.txt"
  mkdir -p "$(dirname "$admin_key_file")"
  if [[ ! -e "$admin_key_file" ]]; then
    age-keygen -o "$admin_key_file"
  fi
)
```

Use the admin identity only for individual SOPS commands. Keep it separate from the identity used by direnv, which expects exactly one decryptable `secrets.*.enc.env` file.

To make the admin key available to the secrets scripts, add its absolute path to your gitignored `devenv.local.nix` once per checkout.

```nix
{
  env.SOPS_ADMIN_AGE_KEY_FILE = "/absolute/path/to/admin-age-key.txt";
}
```

## Developer’s coding agent

### Choose a name and create the branch

Ask the developer what name to use for both the secrets filename and the onboarding branch. For example, `alice` gives `secrets.alice.enc.env`, branch `onboarding-alice`, and PR title `Onboard alice`.

Create `onboarding-<name>` from the repository’s current default branch. Preserve any unrelated local changes and check that the chosen filename does not already have a rule in [`.sops.yaml`](../.sops.yaml).

### Set up tools and generate the age key

1. Check that `nix`, `devenv`, and `direnv` are on the developer’s `PATH`. Install any missing tools using the platform instructions. [Nix and devenv installation](https://devenv.sh/getting-started/#installation) · [direnv installation](https://direnv.net/docs/installation.html)
2. Enable the direnv hook in the developer’s interactive shell and restart the shell. For zsh, put `eval "$(direnv hook zsh)"` at the end of `~/.zshrc`. For Bash, use `eval "$(direnv hook bash)"` at the end of `~/.bashrc`. Wait until the PR is merged before authorizing the repository’s `.envrc`. [direnv shell hooks](https://direnv.net/docs/hook.html)
3. Run `devenv shell -- bash` to get `age-keygen` before direnv can load the secrets. Replace the example path with the developer’s chosen absolute path and run the block on their machine. It reuses an existing key at that path and prints only the public recipient.

```bash
(
  set -eu
  umask 077
  key_file="/absolute/path/to/developer-age-key.txt"
  mkdir -p "$(dirname "$key_file")"
  if [[ ! -e "$key_file" ]]; then
    age-keygen -o "$key_file"
  fi
  age-keygen -y "$key_file"
)
```

Add the same absolute path to the developer’s gitignored `devenv.local.nix` in the repository root. If the file already exists, add the setting to it.

```nix
{
  env.SOPS_AGE_KEY_FILE = "/absolute/path/to/developer-age-key.txt";
}
```

### Open the onboarding PR

Append a rule under the existing `creation_rules` in `.sops.yaml`. Replace `alice` with the chosen name and use the developer’s public recipient from `age-keygen -y`. Escape any regex metacharacters in the filename so the rule matches only that file.

```yaml
  - path_regex: '^secrets\.alice\.enc\.env$'
    age: age1...developer
```

Commit the new `.sops.yaml` rule, push `onboarding-<name>`, and open a PR against the default branch titled `Onboard <name>`. Name the expected secrets file in the PR description and note that the admin will add their own public recipient and the encrypted file before merging. Keep the private age key on the developer’s machine.

## Project admin

Check that the PR’s new rule matches the developer’s filename and contains the developer’s public recipient. Check out the PR branch so your changes land in the same PR.

Create S3 credentials for the developer with **Object Read & Write** permission scoped to `job-hunter-tf-state`. OpenTofu uses these credentials and the bucket’s S3 endpoint to store state. Use the cf CLI for Cloudflare operations unless the project has a Wrangler configuration file. [Cloudflare R2 credentials](https://developers.cloudflare.com/r2/get-started/s3/#2-generate-api-credentials)

Create a DigitalOcean personal access token for the developer in the team that owns the infrastructure. Select **Custom Scopes** and grant the resource permissions OpenTofu needs, including any read permissions for data sources and delete permissions for resources it must replace or destroy. Store the token as `DIGITALOCEAN_TOKEN` so the DigitalOcean provider picks it up from the environment. [Create a DigitalOcean token](https://docs.digitalocean.com/reference/api/create-personal-access-token/) · [Token scopes](https://docs.digitalocean.com/reference/api/scopes/) · [Provider reference](https://docs.digitalocean.com/reference/terraform/reference/)

Before creating the encrypted file, derive your public recipient from the admin key configured in `devenv.local.nix`:

```bash
devenv shell -- bash -euc 'age-keygen -y "$SOPS_ADMIN_AGE_KEY_FILE"'
```

Append the admin public recipient to the `age` field of the developer’s new rule in `.sops.yaml`, separated by a comma. The rule for `alice` should now look like this:

```yaml
  - path_regex: '^secrets\.alice\.enc\.env$'
    age: age1...developer,age1...admin
```

From the repository root on the PR branch, run [`scripts/create-secrets-file.sh`](../scripts/create-secrets-file.sh) with the developer name from the SOPS rule. Replace `alice` with that name.

```bash
devenv shell -- bash scripts/create-secrets-file.sh alice
```

Enter the R2 access key ID, R2 secret access key, and DigitalOcean token at the hidden prompts in your local terminal.

The script encrypts `secrets.<name>.enc.env` for both age recipients in `.sops.yaml` and verifies that the admin key configured in `devenv.local.nix` can decrypt it before saving the file.

Commit the updated `.sops.yaml` and the new `secrets.<name>.enc.env` file together, then push the commit to the PR branch. Verify the rule contains both public recipients and merge once the required reviews and checks pass. Keep plaintext credentials and private keys out of the PR, logs, and repository.

## Developer’s coding agent after merge

Update the developer’s checkout to the merged default branch. Confirm that `env.SOPS_AGE_KEY_FILE` in the gitignored `devenv.local.nix` points to the developer’s personal age key. Review [`.envrc`](../.envrc) and run `direnv allow` from the repository root so direnv can load the encrypted credentials with that key.

Run this check to verify that direnv loads the key path and the three credentials without printing them.

```bash
(
  unset SOPS_AGE_KEY_FILE AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY DIGITALOCEAN_TOKEN
  direnv exec . bash -euc '
    test -r "$SOPS_AGE_KEY_FILE"
    test -n "$AWS_ACCESS_KEY_ID"
    test -n "$AWS_SECRET_ACCESS_KEY"
    test -n "$DIGITALOCEAN_TOKEN"
    test ! -e .env && test ! -L .env
  '
)
```

With the shell hook active, direnv loads the matching file when the developer enters the repository.

## Add or rotate a secret for each developer

Run [`scripts/add-secret.sh`](../scripts/add-secret.sh) from the repository root on the admin’s machine. Devenv supplies the admin key path from the gitignored `devenv.local.nix`.

```bash
devenv shell -- bash scripts/add-secret.sh
```

Enter the variable name once, then enter a value for each `secrets.*.enc.env` file as it is named in the prompt. Value input is hidden. The script checks that direnv can load all values unchanged before updating the files. It adds the variable where it is missing and replaces it where it already exists. SOPS preserves the other entries and age recipients.

For a rotation, issue the replacement credentials at the provider first. Run the script with the existing variable name and enter each developer’s replacement value at their file’s prompt. Commit the updated encrypted files. After developers pull the update, have them verify that direnv loads their credential without printing it and confirm that it works. Then revoke the old credentials at the provider.
