---
name: ccloud-feature-env
description: Work on a feature locally against its pull request's feature environment in the cloud ccloud reaches - pull its env vars, open a tunnel to its database, back it up before risky data work - then take the feature live. Use only when the person asks to set up or work in a feature environment.
argument-hint: "[-e <feature env>]"
disable-model-invocation: true
allowed-tools:
  - Bash(ccloud app:*)
  - Bash(ccloud db backups:*)
hooks:
  PreToolUse:
    - matcher: "Bash|Read"
      hooks:
        - type: command
          command: 'sh "$HOME/.claude/skills/ccloud-guard/guard.sh"'
---

Feature environment: $ARGUMENTS

Feature environments are the only ones you set your machine up from. Never point this at stage or
prod. The commands below write local files or touch the environment's database, so the guard asks
before each one.

## 1. Which environment
`ccloud app --summary` lists open PRs with the feature environment each deployed to. Pick the
current branch's (`gh pr view --json number`). If the PR has none yet, it comes from pushing the
branch and opening the PR. Say the app, environment and region before going on.

## 2. Set up the machine
- `ccloud env pull -e <feature env>` writes the environment's variables into the repo's local env
  file and prints only the key names it added or changed. If a value differs from what's local,
  it stops. Show the person the key names and let them decide on `--force`. Never open the env
  file; the config's shape is in the code that reads it.
- `ccloud db tunnel -e <feature env> --background` opens a tunnel to its database and prints
  host, port, database, user and a shortened password. `--stop` closes it. Never ask for the
  password whole.

## 3. Before risky data work
Back the database up first, with a note saying why:

```
ccloud db backup -e <feature env> --note "before <what you are about to try>"
```

`ccloud db backups -e <feature env>` lists the backups. Restoring or resetting is the person's
to type. Give them the exact command and stop:

```
ccloud db restore -e <feature env> --backup <label>
ccloud db reset -e <feature env>
```

## 4. Build it
Build the feature until it works locally, proven however this repo proves things: its tests, e2e
suite, or a script. When it is green locally, commit and push, then prove it live with the
`ccloud-prove-live` skill. That is the end of this loop, and the end of any bug fix made in it.

Close a background tunnel when done: `ccloud db tunnel -e <feature env> --stop`.
