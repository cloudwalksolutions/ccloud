---
name: ccloud-feature-env
description: Work on a feature locally against its pull request's feature environment in the cloud ccloud reaches - pull its env vars, open a tunnel to its database - then take the feature live. Use only when the person asks to set up or work in a feature environment.
argument-hint: "[-e <feature-env>]"
disable-model-invocation: true
allowed-tools:
  - Bash(ccloud app *)
---

Feature environments are the only ones you set your machine up from. Never point this at stage or
prod. The commands below write local files or open a tunnel to the environment's database, so
tell the person what each one does before you run it.

## 1. Which environment
`ccloud app --summary` lists open PRs with the feature environment each deployed to. Pick the
current branch's (`gh pr view --json number`). Say the app, environment and region before going
on.

If the PR has none, check its CI with `ccloud workflow list --pr <number>`. An environment comes
only after the PR's images build, and only for the branches the platform deploys. When the
images built and there is still no environment, report it to whoever runs the platform.

## 2. Set up the machine
- `ccloud secrets pull -e <feature-env>` writes the environment's secrets into the repo's local
  env file and names each key it added or changed. If a value differs from what's local, it
  stops and shows the start of both values. Don't repeat that output. Tell the person which keys
  differ and let them decide on `--force`.
- `ccloud db tunnel -e <feature-env> --background` opens a tunnel to its database and prints
  host, port, database, user and a shortened password. `--stop` closes it. Never ask for the
  password whole.
- When the environment needs a secret the local env file already holds, such as a new
  provider's key, `ccloud secrets push -e <feature-env> --dry-run <KEY>` shows, per key, whether the
  environment's secret would get its first version, change or stay as it is, with only the
  start of each value. It pushes only the keys named, only to secrets the environment already
  declares, and refuses a key the environment does not declare, a secret the platform
  publishes itself, and a live key going anywhere but prod. Pushing is the person's to type:
  give them `ccloud secrets push -e <feature-env> <KEY>` and stop. Never pass `--yes` or `--force`.

## 3. Before risky data work
A feature environment keeps no backups. Its database goes with the environment, and the only way
back is a reset to its starting data. Resetting is the person's to type. Give them the command
and stop:

```
ccloud db reset -e <feature-env>
```

## 4. Build it
Build the feature until it works locally, proven however this repo proves things: its tests, e2e
suite, or a script. When it is green locally, commit and push, then prove it live with the
`ccloud-prove-live` skill. That is the end of this loop, and the end of any bug fix made in it.

Close a background tunnel when done: `ccloud db tunnel -e <feature-env> --stop`.
