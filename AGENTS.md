# AGENTS.md

Guidance for coding agents (Claude Code, pi, Gemini CLI) when working in ccloud.
`CLAUDE.md` imports this file; edit here only.

## Project Overview

ccloud is the developer CLI for apps running in CloudWalk Cloud, or anyone's Custom Cloud: the one
tool a developer, or their coding agent, uses to see and work with an app once it runs in the
cloud. It is not a sign-in tool with extras, and not an admin tool for the datacenter.

| Group | What it gives a developer | Reads through |
|---|---|---|
| `auth login` | one sign-in to every region's gateway and cluster, and to Google for secrets | Cloudflare Access + OIDC, then gcloud |
| `auth status` | which of those sign-ins still work, per region, without opening a browser | the gateway and the cluster |
| `auth logout` | every sign-in dropped: Access tokens, kubeconfig contexts, tunnels, the OIDC cache, Google's credentials | nothing; local files, kubelogin and gcloud |
| `clusters` | sign-in to a region, a `ccloud-<region>` kubeconfig context | Cloudflare Access + OIDC |
| `app` | the app's environments, URLs, regions and deploy state; `--summary` of PRs and delivery | the gateway |
| `workflow` | the app's CI runs: list, view, logs, watch, rerun, cancel | the cluster (`ci-<app>`) |
| `logs`, `top`, `net` | an environment's logs, resource use and traffic | the gateway |
| `db` | tunnel, backup, restore and reset of an environment's database | the cluster |
| `secrets pull` | an environment's secrets in the local env file, or for stage and prod a file you name | the cluster, then Secret Manager |
| `secrets push` | new versions of the secrets an environment declares, from the local env file, for the keys named | the cluster, then Secret Manager |
| `skills install` | skills that teach Claude Code and pi to use all of the above | nothing; embedded |

Inside an app repo, the cloud's repo directory (`.ccloud` unless the cloud says otherwise) names the
app, and the region is found from the gateway, so `-a` and `-r` are rarely typed. The gateway's
contract is [docs/gateway.md](docs/gateway.md). What comes next is in `specs/`.

## How it fits the platform

- **The cluster decides, ccloud never does.** A command does what the person's own sign-in
  allows and no more. Limits on prod, secrets or CI belong in the cloud's RBAC and admission
  policies, not in ccloud or its skills. An earlier guard hook in the skills tried to block prod
  writes by pattern-matching commands; it missed real writes, blocked harmless reads, and was
  removed. Prompting is guidance, not a guardrail.
- **Custom Cloud first.** Everything ccloud needs from a cloud comes through the versioned gateway
  contract or the `Cloud` value. CloudWalk's hosts, issuer and repo directory live only in
  `internal/cloud/cloudwalk`. Never teach ccloud a platform's naming that the gateway could answer.
- **CloudWalk's cloud is defined in its platform repo.** The gateway (the dev gateway image), the
  CI pipelines, namespaces (`<env>-<app>`, `ci-<app>`) and the RBAC behind `ccloud-<region>` all
  live there. A change to what ccloud shows often starts as a gateway change there, then a ccloud
  change that reads it.
- **Developers and agents read the same output.** The skills in `internal/skills/files` tell an
  agent what each command prints. When a command's output changes, change the skill text in the
  same PR. A spec parses every `ccloud …` line in the skills against the real command tree.

## Lessons this repo learned

- Live QA is not optional: `net` once shipped broken to prod because only `top` was checked
  against real clusters. Run the scenarios a change touches, against a real app.
- ccloud is public. Examples, help, specs and PR text use made-up apps, environments and
  domains, never real ones, and never name internal hosts or addresses.
- `--region` stays on every command, even where it is inferred, for admins working across regions.
- Data goes to stdout, progress to stderr. An agent pipes ccloud's output, so a color code or a
  progress line on stdout breaks a `grep`.
- A command that finds nothing says why on stderr. "No output, exit 0" for a misspelled name is a
  bug, because an agent reads it as "nothing is wrong".

## Development Philosophy

- Strict outside-in TDD: one failing test, red, minimal green, refactor.
- Simplest change that works; no speculative abstractions.
- Comments are for users, tests are for maintainers: names and tests carry intent, and there are no explanatory comments.

## The Agent's Role and Constraints

- Land work as small, focused pull requests; CI proves validity. Every merge to `main` releases.
- Edit files only with the Edit/Write tools; never stream edits.
- Verify behavior with tests, not by hand.
- Before a PR merges, run `/live-qa local <app>` against the real clusters; after it releases,
  `/live-qa brew <app>`. The skill is `.claude/skills/live-qa`.
- Progress goes to stderr, data to stdout: a wait gets a `step`, and specs give stdout and stderr
  separate buffers.
- Every table goes through `newTable` (`cmd/table.go`), never `text/tabwriter`, which counts color
  codes as width and misaligns colored cells.

## Commands

```
make check
```

Always use the project's canonical targets above, never raw tooling.

## Architecture

- `cmd/` — Cobra commands, one file per command, taking the cloud from `cmd.Run`.
- `internal/cloud` — the `Cloud` and `Region` values every command reads.
- `internal/cloud/cloudwalk` — the only package that knows a real datacenter.
- `internal/kubeconfig` — writing and switching `ccloud-<region>` contexts.
- `internal/gateway` — the client for the gateway contract (`logs`, `top`, `net`, `app`).
- `internal/app` — environments, usage and traffic as `app`, `top` and `net` show them.
- `internal/workflows`, `internal/database` — what `workflow` and `db` do, below their commands.
- `internal/dotenv`, `internal/externalsecrets`, `internal/secretmanager` — `secrets pull` and `push`: which
  keys an environment has, where their values live, and the local env file.
- `internal/repo` — finding the app from the repo directory.
- `internal/skills` — the skills `ccloud skills install` embeds and writes.

Nothing outside `internal/cloud/cloudwalk` may name a CloudWalk host, region, issuer or domain.

## Testing and Verification

Ginkgo specs run commands through `cmd.Run` against the `example` cloud in `cmd/cmd_suite_test.go`,
with fake `kubectl`, `cloudflared` and `kubectl-oidc_login` on `PATH`. Coverage is gated
at 100% with nothing ignored: anything a user can meet, a spec can make happen, and a branch no
spec can reach is restructured away.

## Configuration and Secrets

The OIDC client is stamped in at release from Actions secrets, and by `make build` from
`GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` in the environment ([docs/releasing.md](docs/releasing.md)),
never committed. `make build` does not echo them.

## Maintaining This File

Capture user preferences and corrections here as they come up so they are not repeated.
