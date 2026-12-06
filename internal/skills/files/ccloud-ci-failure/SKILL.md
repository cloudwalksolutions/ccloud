---
name: ccloud-ci-failure
description: Explain and fix a failed or stuck CI run for an app in the cloud ccloud reaches. Finds the run with ccloud workflow, reads the failing step's logs, tells a flake from a real failure, reproduces it locally and fixes it. Use when a pull request's checks are red, a pipeline failed or hangs, or someone asks why CI broke.
argument-hint: "[run | --pr <number>]"
allowed-tools:
  - Bash(ccloud app *)
  - Bash(ccloud logs *)
  - Bash(ccloud workflow list *)
  - Bash(ccloud workflow view *)
  - Bash(ccloud workflow logs *)
  - Bash(ccloud workflow watch *)
---

## 1. Find the run
- **List runs.** `ccloud workflow list` shows the latest runs with status, flow, PR, branch, SHA,
  ID, elapsed time and age. Narrow it with `--pr <number>`, `--branch <branch>` or `--flow <flow>`.
  With no PR named, use the current branch's (`gh pr view --json number`). `workflow` commands
  always read the app's CI; they take no `-e`.
- **Read runs in a script.** `ccloud workflow list -o json` prints one JSON array, newest first,
  and `[]` when there are none. Each run has `app`, `region`, `id`, `flow`, `status`, `pr`, `branch`, `sha`,
  `createdAt`, and `startedAt` and `finishedAt` once it has them. `status` is `pending`,
  `running`, `succeeded`, `failed` or `error`, and empty until the cluster picks the run up.
- **Take every failed flow at the SHA.** Several flows often fail on the same commit, for example
  unit tests and system tests. Their causes can differ.
- **Check the SHA.** It must be the commit you think it is. An old run on a branch that has moved
  on proves nothing about its head.
- **Read the run.** `ccloud workflow view <run>` lists the steps in order, with how long ago each
  started and how long it took, and gives the failing step's message.
- **Read the failing logs.** `ccloud workflow logs <run> --failed` prints them as one
  `step<TAB>line` per line. They are long, so search them instead of reading them whole:

  ```
  ccloud workflow logs <run> --failed | grep -nE 'Error|ERROR|FAIL|Traceback|panic|exit code'
  ```

Inside the app's repo, `-a` and `-r` are found for you, even where `view` suggests them. If a
command says you have not signed in to a region, run `ccloud clusters auth --region <region>`
and wait while the person signs in.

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

A step that tests a deployed environment, such as system tests against a feature environment,
often fails with the app's error, such as a 500, rather than the test's. Read the app's side for
the step's window. Work out its start and end from `workflow view`'s ages, and pass both, because
`--since-time` alone returns the newest lines up to now:

```
ccloud logs -e <env> -l error --since-time <start> --until <end>
```

If the cause is there, switch to the `ccloud-diagnose` skill.

Suspect a flake only with a reason. If you do, ask the person, then rerun once and watch it:

```
ccloud workflow rerun <run>
ccloud workflow watch <new-run> --exit-status
```

Rerun only a pull request's runs, never a `release` run: a release run deploys. A run that goes
green on rerun is still a flake: report it with the test's name. Never rerun until green.
Infrastructure failures belong to whoever runs the platform. Report them with the run ID and the
step.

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
