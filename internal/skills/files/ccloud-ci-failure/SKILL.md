---
name: ccloud-ci-failure
description: Explain and fix a failed or stuck CI run for an app in the cloud ccloud reaches. Finds the run with ccloud workflow, reads the failing step's logs, tells a flake from a real failure, reproduces it locally and fixes it. Use when a pull request's checks are red, a pipeline failed or hangs, or someone asks why CI broke.
argument-hint: "[run | --pr <number>]"
allowed-tools:
  - Bash(ccloud app:*)
  - Bash(ccloud logs:*)
  - Bash(ccloud workflow list:*)
  - Bash(ccloud workflow view:*)
  - Bash(ccloud workflow logs:*)
  - Bash(ccloud workflow watch:*)
hooks:
  PreToolUse:
    - matcher: "Bash|Read"
      hooks:
        - type: command
          command: 'sh "$HOME/.claude/skills/ccloud-guard/guard.sh"'
---

CI failure: $ARGUMENTS

## 1. Find the run
- **List runs.** `ccloud workflow list` shows the latest runs with status, flow, PR, branch, SHA
  and ID. Narrow it with `--pr <number>` or `--flow <flow>`. With no PR named, use the current
  branch's (`gh pr view --json number`).
- **Take every failed flow at the SHA.** Several flows often fail on the same commit, for example
  unit tests and system tests. Their causes can differ.
- **Check the SHA.** It must be the commit you think it is. An old run on a branch that has moved
  on proves nothing about its head.
- **Read the run.** `ccloud workflow view <run>` lists the steps in order with durations, and gives
  the failing step's message.
- **Read the failing logs.** `ccloud workflow logs <run> --failed` prints them as one
  `step<TAB>line` per line. They are long, so search them instead of reading them whole:

  ```
  ccloud workflow logs <run> --failed | grep -nE 'Error|ERROR|FAIL|Traceback|panic|exit code'
  ```

Inside the app's repo, `-a` and `-r` are found for you, even where `view` suggests them.

## 2. Read the failure
Find the first error, not the last. Later errors usually cascade from it. Decide which it is:
- **Real.** It follows from the code or config in this commit, and fails the same way every time.
- **Drift.** It also fails every time, but the cause is outside the commit. A dependency
  range resolved to a newer release on a fresh install, or a base image or remote API changed.
  Compare the versions the step's log shows installed with the ones you have locally.
- **Flake.** The code under test didn't change in a way that could cause it, and the error is
  about timing, ordering, shared state, a remote service or the network.
- **Infrastructure.** The step never ran its command: image pull, scheduling, out of memory, a
  timeout before the first line.

A step that tests a deployed environment, such as system or e2e tests against a feature
environment, often fails with the app's error, such as a 500, rather than the test's. Read the
app's side of it for the same window:
`ccloud logs -e <env> -l error --since-time <step start>`. If the cause is there, switch to the
`ccloud-diagnose` skill.

Suspect a flake only with a reason. If you do, rerun once and watch it, after the person approves
(the guard asks):

```
ccloud workflow rerun <run>
ccloud workflow watch <new run> --exit-status
```

A run that goes green on rerun is still a flake: report it with the test's name. Never rerun until
green. Infrastructure failures belong to whoever runs the platform. Report them with the run ID
and the step.

## 3. Reproduce locally
Run the command the failing step ran, from its logs, on the same commit. Match:
- the tool and library versions the log shows, not just what the lockfile allows;
- the same environment variables, by name;
- the same services.

If it still passes locally, look in this order:
1. the commit, when the run's SHA isn't yours;
2. tool, runtime and dependency versions;
3. environment variables and services the step had;
4. ordering, parallelism or test isolation;
5. architecture or filesystem.

Make the difference a failing local test before fixing it.

## 4. Fix and prove
Fix it and see it pass locally. Push, then watch the new run:

```
ccloud workflow list --pr <number>
ccloud workflow watch <run> --exit-status
```

When CI is green and the change deploys, prove it live with the `ccloud-prove-live` skill.
