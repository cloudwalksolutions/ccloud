---
name: ccloud-prove-live
description: Prove a change that works locally also works live, in an app deployed to the cloud ccloud reaches. Runs the repo's own end-to-end, acceptance or smoke tests locally, waits until the environment serves the tested commit, then runs the same tests against the environment's URL, and explains any difference. Use after a feature or fix passes locally, when someone asks "is it working in stage/prod/the feature environment", or to finish ccloud-diagnose, ccloud-ci-failure or ccloud-feature-env.
argument-hint: "[-e <env>]"
allowed-tools:
  - Bash(ccloud app *)
  - Bash(ccloud workflow list *)
  - Bash(ccloud workflow view *)
  - Bash(ccloud workflow watch *)
  - Bash(ccloud workflow logs *)
  - Bash(ccloud logs *)
  - Bash(ccloud top *)
  - Bash(ccloud net *)
  - Bash(git rev-parse *)
  - Bash(git status *)
  - Bash(git fetch *)
---

The goal never changes: get it working locally, then show the same thing working live. Use
whatever proof this repo already has. Don't impose a test style.

## 1. The proof
Find every suite that exercises the running app from the outside. Kinds to look for:
- Playwright or Cypress;
- a Cucumber, Behave or Godog suite;
- an e2e script or `make` target;
- an HTTP smoke script.

For each suite, learn the following from its config and setup code:
- **The target.** Every variable or option that picks its target. One suite may read several:
  the UI's base URL, an API URL, or an environment name the suite turns into a host.
- **Local overrides.** Whether a local env file loaded at startup can override those variables.
- **Selection.** How it selects scenarios: tags, `grep`, specs or projects.
- **Prod refusal.** Whether it refuses some targets itself, such as prod, and whether that
  refusal covers every way of choosing a target. A suite may refuse the name `prod` but accept
  prod's URL. The refusal is the repo's decision: report it, report any way around it as a gap,
  and never use that way.

If a suite can't be pointed at another URL, say so. Making the target configurable is a change to
the repo, and the person's to approve.

## 2. Green locally
Run the suites locally the way the repo does and see them pass. If they don't, that is the work to
do first. Then record the commit with `git rev-parse HEAD`. It must be pushed: `git status -sb`
shows nothing ahead.

## 3. The target
`ccloud app` lists each environment with its URL; an environment with no URL serves nothing.
Choose:
- **A feature environment** (the PR's, from `ccloud app --summary`) **or stage**: run the full
  suites.
- **Prod**: run only scenarios the repo marks read-only, such as `@smoke` or `@readonly` tags or
  a smoke project. Before running them, ask the person with a form that names prod, the URL and
  every scenario that will run. If nothing is marked read-only, don't run anything against prod.
  Say so, and suggest which scenarios could be marked.

Point each suite at the environment's URL from `ccloud app`. A suite may take only a name. Its
name for an environment can differ from ccloud's: ccloud's `stage` may be a host the suite calls
something else. In that case, pick the name that resolves to that URL, and check it in the suite's
config.

Before blaming a change, check whether the environment is already red. Look in
`ccloud workflow list` for the latest run that tests it, such as the system tests a release runs
against stage. If it is red, a live run starts red for reasons that have nothing to do with this
change. Say so first.

## 4. Is the tested commit live?
**Find the endpoint.** Look in this repo's code for what returns the running build's commit: a
version, health or info route, or wherever a build-time variable such as `*_COMMIT` is served.
Check that the build actually fills it in. Follow the variable to the Dockerfile and to the CI
step that builds the image. When a shared build template outside the repo passes it, other
evidence is enough: a CI step that waits for the endpoint to show the commit, or a non-empty value
live. If you can't find an endpoint, ask the person. Never assume what is live.

**Wait for the deploy.**
1. Find the CI run for the recorded commit in `ccloud workflow list`:
   - for a feature environment, the PR's runs (`--pr <number>`);
   - for stage or prod, the release (`--flow release`) on the branch they release from.

   Match by the SHA column. When it is empty, match by time: the first run that started after the
   merge. To compare against a branch's head rather than your own commit, run `git fetch` first.
2. Wait for it: `ccloud workflow watch <run> --exit-status`. If it fails, switch to the
   `ccloud-ci-failure` skill. A green build can mean only that the image was built and tagged; a
   rollout may come later. `ccloud app` shows the environment's deploy: while it says
   `deploying`, it says what it waits on, and `failed` says why. A deploy that has been deploying
   for many minutes is stuck; report its message rather than waiting longer.
3. Look in the repo's CI definitions for a step that waits until the environment serves the
   commit, often the first step of a system-tests flow. If one ran for this commit, watch that run:
   when the step passes, the commit is live, and that is the proof.
4. Otherwise, and always for prod, read the endpoint on the environment's URL every 10 seconds,
   for up to 10 minutes, until it returns the recorded SHA. A short SHA in an image tag or
   endpoint matches by prefix.
   - **Empty commit.** The build doesn't fill it in, so what is live is unknown, not different.
     Say so and ask the person how to proceed.
   - **No match after 10 minutes.** Report what is live and stop.

Never run the suites against a commit you didn't test.

## 5. Run it live
Print each suite's resolved target before it runs. A local env file can override a variable, and a
"stage" run that hits localhost proves nothing. Then run the same suites against the environment.
For prod, run only the scenarios the person approved, with the suite's read-only filter.

## 6. If live fails
1. Rerun only the failing scenarios once. If they pass, report a flake with its name. Don't retry
   until green.
2. If they fail again, find what differs from local, in this order:
   1. **Version:** the endpoint still shows the tested SHA.
   2. **Config:** variable names the code reads that live lacks or sets differently. Compare
      names, never values.
   3. **Data:** records, volume or migrations the scenario assumes.
   4. **Network:** `ccloud net -e <env>` for 5xx, drops, and internet calls that went unanswered.
   5. **Dependencies:** versions of the services and database it calls.
   6. **Platform:** `ccloud top -e <env>` for restarts, OOM and throttling; replicas and
      concurrency.
3. Read the app's logs for the run's window:
   `ccloud logs -e <env> -l warn --since-time <start> --until <end>`. A 500 in a test usually has
   its cause there.
4. Turn the difference into a test that fails locally, fix it, and start again from step 2.

## 7. Report
- **Local:** each suite, and that it passed.
- **Commit:** the SHA, and that the environment serves it.
- **Live:** the environment, its URL, which scenarios ran, and the result.
- **Skipped:** anything that didn't run, such as prod, and why.
