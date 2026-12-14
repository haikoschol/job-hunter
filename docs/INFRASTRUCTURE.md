# Infrastructure

OpenTofu configuration lives in `infra/`. This is the foundation for
[issue #1: Launch a DigitalOcean Droplet with PostgreSQL](https://github.com/haikoschol/job-hunter/issues/1).
It describes the provider, state backend, and a 1 GB DigitalOcean Droplet
assigned to the existing Job Hunter project, including PostgreSQL installation
and automatic updates through cloud-init. `devenv.nix` provides local PostgreSQL
with the same major version as the Ubuntu server packages.

## Configuration files

- `infra/versions.tf` requires OpenTofu 1.13 or a newer 1.x release and declares
  the DigitalOcean provider version range.
- `infra/providers.tf` configures the DigitalOcean provider. It reads
  `DIGITALOCEAN_TOKEN` from the environment.
- `infra/backend.tf` configures the S3-compatible Cloudflare R2 state backend
  using the settings supplied in issue #1.
- `infra/droplet.tf` describes the Droplet, checks image and size availability
  in the selected region, passes cloud-init user data, and assigns the Droplet
  to the existing Job Hunter project.
- `infra/cloud-init.yaml` installs PostgreSQL and configures daily automatic
  package updates and required reboots at 03:00 UTC.
- `infra/variables.tf` declares the default region and registered SSH key IDs.
- `infra/outputs.tf` exposes the Droplet ID and public IPv4 address after creation.
- `infra/.terraform.lock.hcl` records the selected provider version and checksums
  so subsequent installations can use the same dependency.

## Credentials

Complete [developer onboarding](ONBOARDING.md) first. In an interactive shell
with the direnv hook enabled, entering the repository loads:

- `DIGITALOCEAN_TOKEN` for the DigitalOcean provider.
- `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` for the R2 backend.

The `AWS_` variable names are used because R2 supports the S3 API. Credentials
are supplied through the environment and are not stored in the `.tf` files.

## Droplet configuration

The Droplet is named `job-hunter-postgres` and uses size `s-1vcpu-1gb`
(1 vCPU, 1 GB RAM). The Ubuntu image slug is `ubuntu-26-04-x64`, the current
Ubuntu LTS release when this configuration was prepared. Review the image
choice when a newer LTS becomes available.

The project ID `bd4720f3-6687-43aa-8b01-02e911fc491e` comes from issue #1.
`digitalocean_project_resources` assigns the Droplet to this existing project;
the project itself is not created or managed by this configuration.

`region` defaults to `fra1` (Frankfurt, Germany), as selected by Peter.

`ssh_key_ids` defaults to the existing DigitalOcean entries `59771226`
(`plausible-ssh`, Peter's verified public key) and `704284` (`hs@hendrix.local`).
Peter selected both entries; ownership of the second key has not yet been
confirmed. These are login SSH keys, separate from the age key used to decrypt
SOPS files. Keep the matching private SSH keys locally.

The region and the two registered SSH key IDs are used automatically unless
overridden with input variables such as `TF_VAR_region` or `TF_VAR_ssh_key_ids`.

The configuration checks that the region is available, supports the 1 GB
Droplet size, and provides the selected Ubuntu image. Changing the region,
image, or SSH key selection can require replacing an existing Droplet; review
the plan before applying such changes.

## First-boot setup and updates

OpenTofu passes `infra/cloud-init.yaml` to DigitalOcean as the Droplet's
`user_data`. On the first boot, cloud-init updates the package lists, upgrades
installed packages, and installs `postgresql` and `unattended-upgrades` from
the Ubuntu image's configured repositories. The `postgresql` metapackage
selects the PostgreSQL version available in that Ubuntu release; no external
PostgreSQL repository is added. PostgreSQL is enabled and started with its
Ubuntu defaults, including listening on localhost rather than public interfaces.

Cloud-init writes `/etc/apt/apt.conf.d/99job-hunter-upgrades` on the server.
This enables daily package-list refreshes and unattended upgrades from all
configured repositories, including normal updates as well as security updates.
APT's usual package holds and dependency restrictions still apply. The standard
`apt-daily.timer` and `apt-daily-upgrade.timer` are enabled; their Ubuntu schedules
include randomized delays, so the updates themselves do not run at a fixed hour.

The server timezone is `Etc/UTC`. If a reboot is required, unattended-upgrades
schedules it for 03:00 UTC, including when users are logged in. This is 04:00
in Frankfurt during winter and 05:00 during summer. Cloud-init's immediate
package reboot option is disabled so that it does not bypass this schedule.

OpenTofu finishing creation does not mean first-boot setup has finished. After
deployment, connect over SSH and check:

```bash
sudo cloud-init status --wait --long
sudo -u postgres psql -c 'SHOW server_version;'
systemctl status postgresql.service apt-daily.timer apt-daily-upgrade.timer
sudo unattended-upgrade --dry-run --debug
```

Inspect `/var/log/cloud-init-output.log` if installation fails. The dry run
checks update selection without installing updates or scheduling a reboot.
Changing `user_data` requires replacing the Droplet; editing the local YAML
does not update an existing server in place. See the
[DigitalOcean provider documentation](https://registry.terraform.io/providers/digitalocean/digitalocean/latest/docs/resources/droplet).

## Local PostgreSQL

`devenv.nix` enables PostgreSQL using `pkgs.postgresql_18`, matching the major
version provided by [Ubuntu 26.04 LTS](https://packages.ubuntu.com/resolute/postgresql-18).
The current `devenv.lock` selects PostgreSQL 18.7. Ubuntu receives package
updates independently of the Nix lock file, so compare the actual server
versions before deployment and after dependency updates.

Loading the development environment makes PostgreSQL commands available;
it does not automatically start the database service. Run from the repository
root:

```bash
devenv up postgres
```

Nix downloads or builds any missing packages automatically. On the first
service start, devenv initializes a local PostgreSQL cluster and creates an
empty database named `job_hunter`. No application tables are created. Later
starts reuse the existing database. Keep this command running; Ctrl+C stops
the service without deleting its data.

In a second terminal, enter the repository so direnv loads its environment,
then run:

```bash
psql -d job_hunter
```

Inside `psql`, `SHOW server_version;` prints the running version and `\q`
exits. To check without opening an interactive session:

```bash
psql -d job_hunter -c 'SHOW server_version;'
```

Devenv sets `PGHOST`, `PGPORT`, and `PGDATA`. By default this service accepts
local Unix-socket connections and does not listen on a TCP network interface.
Its data lives in `.devenv/state/postgres`, which is ignored by Git. This is
the development database on your machine, separate from the future Droplet's
database. Do not delete the data directory unless you intend to reset it.

## Validate the configuration locally

Run these commands from the repository root with its development environment
active:

```bash
tofu -chdir=infra fmt -check
tofu -chdir=infra init -backend=false -input=false
tofu -chdir=infra validate
```

The initialization downloads the provider and creates or reuses its dependency
lock file. `-backend=false` skips connecting to the shared R2 backend. Validation
checks the configuration without accessing the provider API or remote state;
it does not verify cloud credentials or create resources.

Keep the dependency lock file with the infrastructure configuration. Downloaded
providers and initialization data in `.terraform/` are local working files and
are already ignored by Git.

## State storage

The backend uses bucket `job-hunter-tf-state` and object key `terraform.tfstate`
at the R2 endpoint specified in `infra/backend.tf`. `region = "auto"` and the
S3 compatibility options are taken from issue #1.

Remote backend initialization, planning, and deployment are separate steps.
The configuration now includes first-boot PostgreSQL installation and updates,
but it has not yet been applied to a real Droplet. Local PostgreSQL is configured
through devenv as described above; compare its running version with the server
when deployment is performed.

## Review the real deployment plan

From the repository root with direnv and the onboarding credentials loaded:

```bash
tofu -chdir=infra init -input=false -lockfile=readonly
tofu -chdir=infra plan -input=false
```

This initialization connects to the existing R2 bucket; it does not create
the bucket. If OpenTofu requests a state migration, stop and review the existing
state before proceeding. The plan reads the remote state and DigitalOcean data
and previews the changes without creating the server.

For the first deployment with no existing state, expect two additions: the
Droplet and its association with the existing Job Hunter project. The project
itself is not created. Verify Frankfurt (`fra1`), size `s-1vcpu-1gb`, Ubuntu
26.04 LTS, and both selected SSH key IDs before proceeding. Review any proposed
changes or deletions individually.

Applying the plan is a separate, explicitly authorized deployment step.
First-boot installation and the server's actual PostgreSQL version can only
be verified once a Droplet has been deployed.
