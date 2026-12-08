# Scenarios

Each is what a developer is trying to find out, the commands they'd run, and what to check.
`$CC` is the binary under test; `<app>` and `<env>` are the app named for this run and one of its
environments.

## Am I signed in to everything?
The person runs `$CC auth login` themselves, since it signs in and writes their kubeconfig; note
`kubectl config current-context` before and after.
- A browser opens only for a sign-in they lack; a second run opens none and finishes in seconds.
- stderr names each region's gateway and cluster in turn, then Google; stdout is empty.
- Every region has a `ccloud-<region>` context, and the current context is the one from before.
- `$CC app list` and `$CC workflow list -a <app>` then answer without opening a browser.
- `$CC auth login --region <region>` names only that region.

`$CC auth status`, then `$CC auth status --region <region>`.
- The email is the person's own, every cell reads `signed in`, each context is `ccloud-<region>`, and it exits 0.
- It returns in a few seconds and no browser opens, even for a sign-in that has expired.
- A region whose kubeconfig context was removed reads `not signed in` with `-` for its context, and it exits non-zero.

The person runs `$CC auth logout --region <region>`, then `$CC auth logout`, themselves, since both
sign them out; `$CC auth status` after each, and `$CC auth login` at the end to sign back in.
- The first names that region's Access tokens, context and tunnel, and `auth status` shows only that region `not signed in`.
- The second adds kubelogin's token cache and Google, and `auth status` shows nothing signed in and opens no browser.
- `kubectl config get-contexts` has no `ccloud-` context left, and their other contexts are untouched.
- A second `auth logout --region <region>` says on stderr there was nothing to sign out of, and exits 0.

## Where does my app run?
`$CC app -a <app>`
- One row per environment, with its region and URL, sorted by name.
- The environments match the `<env>-<app>` namespaces on each `ccloud-<region>` context.
- Each row's deploy matches what the cloud's deployer shows for that environment. One that runs
  several deployments shows the one needing attention: failed, then deploying, then unhealthy.

## Did my pull request's CI pass, and how have the last weeks gone?
`$CC app -a <app> --summary`, then `$CC workflow list -a <app>`, then
`$CC workflow view <run> -a <app>` for a run from the list.
- The summary's checks agree with `workflow list` for the same pull request.
- Medians are in whole seconds; percentages and counts read naturally ("1 run", "2 runs").
- `view` lists steps in the order they ran, the same way every time, with a reason on a failed one.

## Why is my environment slow?
`$CC top -a <app>`, then `$CC top -a <app> -e <env> -v`, then
`$CC logs -a <app> -e <env> -l warn --since 1h`, then `$CC net -a <app> -e <env>`.
- `top` is a tree: the app, its environments (prod, stage, ci, then features in number order), and
  each one's workloads under their Deployment or StatefulSet, not one row per pod.
- Pod counts match `kubectl get pods`; a container that isn't running shows with its reason.
- Issues are colored by severity; "no limit" hints are grey, not red.
- `net` groups egress and drops under the workload that opened them, lists only hosts with
  traffic, and colors only values past their thresholds.

## Is prod erroring?
`$CC logs -a <app> -e prod -l error --since 6h`, `$CC logs containers -a <app> -e prod`, and
`$CC net -a <app>` for every environment at once.
- A note appears when `--tail` cut lines off.
- Following (`-f`) for a minute shows each line once.

## How is every app doing?
`$CC app list`, `$CC app --summary -A`, `$CC workflow list -A -L 15`, `$CC top -A >out 2>err`,
`$CC net -A -e prod`, then `$CC app -A`, `$CC app --summary -A -a <app>` and `$CC top -A -v`.
- `app list` lists each app once; its environments and regions match the `<env>-<app>` namespaces
  on each `ccloud-<region>` context.
- An app's `--summary -A` row agrees with `$CC app -a <app> --summary`: open and failing pull
  requests, merges, deploys, and first try as the run-weighted share of its flows.
- `workflow list -A` is newest first across apps, and its newest runs match
  `kubectl get workflows -n ci-<app> --sort-by=.metadata.creationTimestamp`.
- `top -A`: each app's pods are the sum of its environments', running pods only, and an
  environment's "N flagged" matches the yellow and red containers and nodes in `$CC top -a <app> -e <env>`.
- stdout has no `\x1b`; stderr has only progress lines, plus a `Skipped <name>: <why>` line for each
  app or region it could not read.
- The last three exit non-zero and print nothing on stdout: `app -A` points to `app list`, and
  the others say which flag to leave out.

## Back up before a risky change
`$CC db backup -a <app> -e stage --note "live qa"` (stage only; it adds a backup and changes
nothing else).
- Progress goes to stderr, and stdout ends with the backup's label, "just now", a size with its
  unit, and the note.
- The label is the newest in `pgbackrest info --stanza=db` run in the stage primary's `database`
  container, with the note as its annotation.
- A note with a quote in it is refused before anything is submitted.

## Which backups can I restore?
`$CC db backups -a <app> -e stage`, then `$CC db backups -a <app> -e stage --from <region>` naming
the region stage runs in (it only copies the off-site backups back into that region's S3).
- stdout is the table alone, newest first; the fetch's progress goes to stderr.
- The labels and notes match `pgbackrest info --stanza=db` in the stage primary's `database`
  container; a backup taken with `db backup` is off-site at once.
- `--from` lists the same backups as the region's own, all off-site.

## Put stage back the way it was
`$CC db backup -a <app> -e stage --note "live qa restore"`, then
`$CC db restore -a <app> -e stage --dangerously-restore` (stage only; backing up first means the
restore loses nothing).
- The restore names the backup just taken, and every step succeeds: restore, restored, settle,
  restart.
- The app's API pod becomes ready again, and `$CC db backups -a <app> -e stage` still lists the
  history.
- Without `--dangerously-restore` and no terminal, it refuses and changes nothing.

## Set a secret the environment needs
In `<app>`'s repo, with its local env file holding a key its feature environment declares:
`$CC secrets push -e <env> --dry-run <KEY>`, then the same with a key the file lacks, with a key the
environment does not declare, and with `-e prod` as a developer. Only `--dry-run`: nothing is
pushed.
- The plan names the project, each key's secret, and `changed`, `first version` or `unchanged`,
  with at most the first four characters of a value, and ends with "Nothing was pushed".
- The missing and undeclared keys are refused before Secret Manager is asked, each naming the
  key and what to do.
- Prod prints its caution on stderr first, then a developer is refused by Google as "you may not
  read", and stdout stays empty.
- Each refusal exits non-zero and prints nothing on stdout.

## Can my agent use ccloud?
`$CC skills install`, then a new Claude Code session and a new pi session in `<app>`'s repo.
- Install prints each `~/.claude/skills/ccloud-*` and `~/.agents/skills/ccloud-*` path, and
  replaces an older copy.
- Both agents list the skills, and each skill runs on a real case in each:
  - `ccloud-diagnose` on a symptom in `<env>`;
  - `ccloud-ci-failure` on a failed run;
  - `ccloud-feature-env` on a PR's feature environment;
  - `ccloud-prove-live` on a pushed commit.
- What each skill says a command prints matches what it prints.
- Reading prod (`logs`, `top`, `net`) runs without a prompt; nothing changes prod.

## Scripts and pipes
`$CC top -a <app> >out 2>err`, `$CC net -a <app> | cat`,
`$CC logs -a <app> -e prod --since 10m -o json`.
- stdout has no `\x1b` and no spinner frames; stderr has the plain progress lines.
- Every JSON line parses, and the last one is `{"next": …}`.

## Color off and on
`NO_COLOR=1 script -q /dev/null $CC top -a <app>` and `CLICOLOR_FORCE=1 $CC top -a <app> | cat -v`.
- The first has no color codes, the second has them, and both line up.

## Errors a developer will hit
- Outside an app repo without `-a`: says to pass `--app`.
- An app no region runs: says so, with no crash.
- An environment that doesn't exist: lists the ones that do.
- An unknown region: names the valid ones.
- A gateway the laptop can't reach, after the person runs `$CC auth logout` and turns the network off: names each region's host and why, and opens no browser.
- Each exits non-zero and prints nothing on stdout.
