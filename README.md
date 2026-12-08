# ccloud

The developer CLI for your apps in CloudWalk Cloud, or your own Custom Cloud.

```sh
curl -fsSL https://cloudwalksolutions.dev/ccloud | sh
```

The script installs the latest release, checked against its published checksums, into
`~/.local/bin` (`CCLOUD_INSTALL_DIR` to change it). ccloud also needs `kubectl`, `cloudflared` and
kubelogin on your `PATH`, and `ccloud auth login` names whichever is missing. On macOS, the cask
brings all three with it:

```sh
brew install --cask cloudwalksolutions/tap/ccloud
```

`ccloud --version` says when a newer release is out, and any command says so at most once a day.
`CCLOUD_NO_UPDATE_CHECK=1` turns that off.

What a command is waiting on goes to stderr, so its output on stdout stays clean to pipe or parse.

## Sign in

```sh
ccloud auth login
ccloud auth login --region us-central1
ccloud auth status
ccloud auth logout
```

`auth login` signs you in to everything ccloud reaches, once, so no later command stops to open
your browser: each region's gateway and cluster, through your cloud's Cloudflare Access and its OIDC
provider, and Google for `secrets`. A sign-in that still works is left as it is. It adds a
`ccloud-<region>` context to your kubeconfig for every region and leaves kubectl on the context it
was using. Without `gcloud` on your `PATH` it skips Google and says so. `--region` signs in to one
region instead of all of them.

`auth status` says which of those sign-ins still work, and never opens a browser. It prints who you
are, then for each region whether its gateway and its cluster still accept you and the kubeconfig
context you reach it by, then Google. A cell reads `signed in`, `not signed in` when you hold no
token for it, or `failed` when you hold one the cloud turned down, with the reason on stderr. It
exits non-zero unless everything is signed in, so a script or an agent can check before it starts.
Google without `gcloud` installed is reported and does not count against you.

`auth logout` drops all of it and prints a line for each thing it dropped: every region's Cloudflare
Access tokens, its `ccloud-<region>` context in your kubeconfig and the tunnel kubectl opened to its
cluster, then your sign-in to the cloud's OIDC provider and your Google application default
credentials. `--region` drops one region's tokens, context and tunnel and keeps the last two, which
belong to the whole cloud. Three things reach past ccloud: kubelogin keeps one token cache for
every cluster you reach through it, so those ask you to sign in again too; Google's application
default credentials are shared with every tool on your machine that uses them; and your browser's
own Cloudflare session is not ccloud's to end, so the next sign-in there may need only a click. A
tunnel opened by a ccloud older than this command is not known to it and exits on its own.

## Clusters

```sh
ccloud clusters auth --region us-central1
kubectl get pods -n prod-<app>
ccloud clusters set-context --region us-east1 --namespace ci-<app>
```

`clusters auth` signs you in through your cloud's Cloudflare Access and its OIDC provider in your
browser, then adds a `ccloud-<region>` context to your kubeconfig and switches you to it. What you
may do is decided by the cluster, never by ccloud.

`clusters set-context` switches between regions you have signed in to, and with `--namespace` sets
the namespace kubectl uses there.

## Inside an app repo

An app repo names its app in `.ccloud/app.yaml` (CloudWalk's repos use `.cloudwalk/app.yaml`):

```yaml
app: acme
```

Anywhere inside the repo, `--app` defaults to it, and the region is found for you: ccloud asks each
region's gateway which of the app's environments it hosts, and uses the one hosting `ci` for
workflows and the `-e` environment for logs. `clusters auth` with no `--region` signs in to every
region hosting the app. `-a` and `-r` still win when given.

`ccloud app list` lists every app you may read. `-A` (`--all-apps`) reads all of them instead of
one, for `app --summary`, `workflow list`, `top` and `net`. An app or region it cannot read is named
on stderr and the rest still print.

## Workflows

```sh
ccloud workflow list --pr 105
ccloud workflow list -A
ccloud workflow list --branch feat/search -o json
ccloud workflow view api-tests-x7k2p
ccloud workflow watch api-tests-x7k2p --exit-status
ccloud workflow logs api-tests-x7k2p --failed
ccloud workflow rerun api-tests-x7k2p
ccloud workflow cancel build-images-q9w1z
```

`workflow list -o json` prints the runs as one JSON array, newest first, and `[]` when there are
none. Each run has `app`, `region`, `id`, `flow`, `status`, `pr`, `branch`, `sha` and `createdAt`, with
`startedAt` and `finishedAt` once it has started and finished. `status` is `pending`, `running`,
`succeeded`, `failed` or `error`, and empty until the cluster picks the run up.

Your app's CI runs, read through the cluster you signed in to with `clusters auth`. `list` shows
each run's result, flow, pull request, branch and timing, newest first, and with `-A` every app's
runs in one table that names each run's app and region, `--flow`, `--pr` and `--limit` applying to it whole; `view` shows a run's steps
in the order they ran, how long each took, and why one failed. `watch` redraws that view until the
run ends, and with `--exit-status` exits non-zero unless it succeeded. `logs` prints each step's
log as `step<TAB>line`, from its pod while it exists and from the region's gateway once it is gone.
`rerun` starts the whole run again for the same pull request and commit; `cancel` stops a run still
going, and its exit handlers still report.

## Logs

```sh
ccloud logs -e prod -l error --since 6h
ccloud logs -e stage -f -c api -c nginx
ccloud logs containers -e stage
ccloud logs -e prod -l error --since 10m -o json --fail-on-match
```

An app's logs in one environment (`prod`, `stage`, `ci`, or a feature environment's name), kept
for years, so a pod long gone still has them. The region's gateway ([docs/gateway.md](docs/gateway.md)) reads them as you: it asks
the cluster whether you may read that environment's pod logs, exactly as `kubectl logs` would.

Each line shows its time (with the date when not today), container and pod. JSON lines print as
`LEVEL message key=value`, and a line that runs over several is indented under its first. `-c`
picks containers and repeats; `ccloud logs containers` lists an environment's. `--since`,
`--since-time` and `--until` set the window, and a note says when `--tail` cut lines off.

`-f` follows the gateway's live stream until Ctrl-C, reconnecting on its own after a drop and
printing each line once. `-o raw` gives each line as stored; `-o json` gives one entry per line, with
its stream and level, then a `{"next": …}` line to resume from with `--since-time`.
`--fail-on-match` exits non-zero when any line matched, for scripts and agents. The first time,
`cloudflared` opens your browser to sign in to Cloudflare Access.

## Top

```sh
ccloud top
ccloud top -e prod
ccloud top -A
```

What an app uses. With no `-e`, one row per environment in every region: pods, CPU used against
requested, memory used against its limits, and how many containers and nodes are flagged. With
`-e`, one row per container, its node, and why it is flagged: throttled by its CPU limit 25% of the
time or more, at 90% of its memory limit, OOMKilled or restarted 3 times in 24 hours, or no CPU or
memory limit at all. A node under pressure is named apart, since that is the node, not the
container's limits. `-A` shows every app with its environments beneath, counting the containers and
nodes flagged yellow or red rather than naming them.

## Net

```sh
ccloud net -e prod
ccloud net -e ci --since 24h
ccloud net -A -e prod
```

One environment's traffic over `--since` (an hour unless asked): its requests per second, share
of 5xx and p95; every internet host it connected to, by name where the cloud saw the lookup, with
how many connections got no answer or were reset; and every connection the network refused. A host
that leaves 10% or more unanswered, or resets any, is flagged. With no `-e`, one row per
environment; `-A` gives those rows for every app.

## App

```sh
ccloud app
ccloud app --summary --weeks 2
ccloud app list
ccloud app --summary -A
```

`ccloud app` lists the app's environments, the region each runs in, where it serves and its
deploy: `synced, healthy`, `deploying 12m ago:` with what it waits on, `failed:` with why, or
`out-of-sync`. With
`--summary`, from the region running its CI: every open pull request with its age, review state,
each flow's result on its latest commit and the environment it deployed to; then, over `--weeks`
(4 unless asked), pull requests merged and how long they took to merge and to get a first review,
prod deploys and how long a merge took to reach prod, and per CI flow its runs, median duration,
share passing first time and reruns.

`ccloud app list` lists every app you may read: its kind, tenant, repository, regions and
environments. `ccloud app --summary -A` gives one row per app running CI: open pull requests, how
many have a failing check, merges, prod deploys and the share of CI runs passing first time.

## Database

```sh
ccloud db tunnel -e stage
ccloud db tunnel -e stage --background
ccloud db tunnel -e stage --stop
```

Opens a local port to an environment's database primary, by default 5432 or the next free port, and
prints the host, port, database, user, password and URL a client needs. The password is cut to its
first characters unless you pass `-s`. Developers may tunnel into stage and feature environments;
only admins may tunnel into prod, and prod is always preceded by a caution. `--background` keeps
the tunnel open after the command returns, until `--stop`, and tells any AI agent reading the
output to review writes and sensitive reads with you first.

```sh
ccloud db reset -e feat-new-checkout
ccloud db reset -e feat-new-checkout --dangerously-reset
```

Drops every table in an environment's database, then migrates and seeds it from scratch and restarts
its API, following the run until it ends. It asks you to type the environment's name first;
`--dangerously-reset` skips that, and without a terminal it is required. Developers may reset feature environments; only
admins may reset stage, and no one can reset prod.

```sh
ccloud db backup -e stage --note "before the migration"
```

Backs an environment's database up in full, now, copies the backup off-site, and shows the backup
it took: its label, when it finished, its size and your note. Only admins may back up stage and
prod, and prod is preceded by a caution; feature environments keep no backups.

```sh
ccloud db backups -e stage
ccloud db backups -e stage --from south1
```

Lists an environment's backups, newest first, with each one's label, type, age, size, note, and
whether it is off-site yet. `--from` lists the backups another region copied off-site, fetching
them into this region first, such as before moving the environment here. Only admins may list
stage's and prod's backups.

```sh
ccloud db restore -e stage
ccloud db restore -e stage --backup 20261126-175333F
ccloud db restore -e stage --from south1
```

Replaces an environment's database with one of its backups, the newest unless `--backup` names
one, then restarts the app on it. Everything written since that backup is lost, so it asks you
to type the environment's name first; `--dangerously-restore` skips that. `--from` restores a
backup another region copied off-site, which is how an environment's data moves with it. Only
admins may restore stage and prod, and prod is preceded by a caution.

## Secrets

```sh
ccloud secrets pull
ccloud secrets pull -e feat-new-checkout --force
```

Run inside an app repo. It writes the secrets a feature environment's API gets into your local env
file, under the names the API reads them by, with the values from the dev project's Secret Manager.
It uses your own Google sign-in, so you need to be one of the app's developers; when you have none,
it runs `gcloud auth application-default login` for you and carries on. Without `-e` it copies the
app's one running feature environment. It only adds what your file lacks. Where a value differs it
changes nothing and shows the start of each value, unless you pass `--force`. `--file` writes
another env file, from the repo's root. Your own settings, such as the database and Redis, are never
touched. It names each key it added or changed, never a value.

```sh
ccloud secrets pull -e dev
```

`-e dev` copies the dev project's secrets with no feature environment running, into your local env
file as usual. It takes only the list of secrets from a lasting environment's declaration, and reads
every value from the dev project, so it needs no access to that environment's own secrets.

```sh
ccloud secrets pull -e prod --file prod.env
```

`-e stage`, `-e prod` or `-e ci` copies that environment instead, for whoever its project lets read
them, and only into a file you name with `--file`, so your local API's env file never gets them by
accident. To keep a machine or an app to dev secrets, the ones feature environments get, set
`devSecretsOnly: true`. ccloud takes the first of these that sets it:

1. `CCLOUD_DEV_SECRETS_ONLY` in your shell, `true` or `false`;
2. `devSecretsOnly:` in the app's `app.yaml`, beside `app:`;
3. `devSecretsOnly:` in `~/.config/ccloud/config.yaml`, for every app on the machine.

```sh
ccloud secrets push -e feat-new-checkout --dry-run STRIPE_KEY
ccloud secrets push -e stage STRIPE_KEY STRIPE_PUBLIC_KEY
```

The careful opposite: it adds a new version of an environment's secrets from your env file, only
for the keys you name, and only to the secrets the environment already declares. It never creates
a secret. A key the chart declares but the API does not read yet is matched by name
(`STRIPE_SECRET_KEY` to `stripe-secret-key`), so a new secret can get its first value before the
deploy that reads it. It first reads each secret's latest version and shows what each would become: its first
version, changed, or unchanged, with only the start of each value, then asks you to type the
environment's name. `--dry-run` stops after showing; `--yes` pushes without asking. A value that is
already the latest version adds nothing, so re-running piles nothing up. A live key going anywhere
but prod, or a test key going to prod, is refused unless you pass `--force`, and a secret the
platform publishes itself is always refused. Prod is preceded by a caution, and whether you may
push to it at all is the project's to decide. Afterwards it says when the environment reads the
new value.

## Skills for your coding agent

```sh
ccloud skills install
```

This installs skills for the coding agents it finds: Claude Code's into `~/.claude/skills`, and
pi's into `~/.agents/skills`. It replaces the copies an older ccloud installed. Run it again after
each upgrade.

- `ccloud-diagnose` triages a problem in a live environment and ends with a failing local
  reproduction.
- `ccloud-ci-failure` explains a red CI run and fixes it.
- `ccloud-prove-live` runs your repo's own end-to-end or smoke tests locally, waits until the
  environment serves that commit, then runs the same tests against it.
- `ccloud-feature-env` sets your machine up from a pull request's feature environment. It runs only
  when you ask for it.

The skills tell an agent to only read prod, and to leave database resets to you. What it can
actually change is what your own sign-in allows, so the cloud's access rules are the real limit.

## Your cloud

A build of ccloud serves one cloud. Its regions, their Access hostnames, gateways and pinned CAs,
the OIDC issuer, the API server's name, the app repo directory and where each environment's
database is are one `cloud.Cloud` value; `internal/cloud/cloudwalk` is
CloudWalk's. The OIDC client is stamped in from `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET`:
at release from Actions secrets, and by `make build` from your environment, so a plain `go build`
cannot sign in.

## Developing

```sh
make check   # lint, build, race tests, coverage gate
```

To try a branch against your cloud before it releases, put `GOOGLE_CLIENT_ID` and
`GOOGLE_CLIENT_SECRET` (the client in [docs/releasing.md](docs/releasing.md)) in a git-ignored
`.env`, then `make build` and run `./ccloud`. It signs you in as the released ccloud does.

Every merge to `main` releases: see [docs/releasing.md](docs/releasing.md).

## License

[Apache-2.0](LICENSE). See [NOTICE](NOTICE).

## Contributors

- [Walker O'Brien](https://github.com/walkerobrien-cw)
