---
name: ccloud-diagnose
description: Diagnose a problem in an app running in the cloud ccloud reaches - errors, crashes, restarts, slowness, timeouts, 5xx, a broken deploy, "it worked yesterday", or whether a warning is a real problem at all. Reads the app's logs, resource usage, traffic and CI history with ccloud, finds what changed, and ends with a failing local reproduction or evidence that nothing is wrong. Use when someone reports something wrong with a live or deployed environment (prod, stage or a feature environment).
argument-hint: "[symptom] [-e <env>]"
allowed-tools:
  - Bash(ccloud app *)
  - Bash(ccloud logs *)
  - Bash(ccloud top *)
  - Bash(ccloud net *)
  - Bash(ccloud workflow list *)
  - Bash(ccloud workflow view *)
  - Bash(ccloud workflow logs *)
  - Bash(kubectl get *)
  - Bash(kubectl describe *)
  - Bash(kubectl logs *)
---

Work from evidence, one hypothesis at a time. Read live environments; never change them. In
prod, only look: logs, `top`, `net`, `app`, `workflow list/view/logs`, and `kubectl` get,
describe or logs. Anything else in prod is the person's to do.

## 0. Where you are
Run `ccloud app`. Its first line on stderr names the app this repo belongs to, and the table
gives each environment's region and URL. If it asks "which app?", ask the person and pass
`--app <app>` from then on. State the app, environment and region before every step, so nobody
mistakes stage for prod.

Commands take `-e <env>`. ccloud finds the region itself, and says when it needs `-r <region>`.
A first command may open a browser to sign in. If it does, tell the person and wait; `ccloud auth login`
does every sign-in at once, so nothing later stops for one, and `ccloud auth status` exits non-zero
when one is missing, without opening a browser. If a command says you have not signed
in to a region, run `ccloud clusters auth --region <region>`.

Put the verb first in `kubectl` commands, then the context and namespace:

```
kubectl get events --context ccloud-<region> -n <env>-<app> --sort-by=.lastTimestamp
```

## 1. Scope the symptom
Write down, in one or two lines:
- what is expected and what happens instead;
- since when, and for whom (every request, one route, one tenant);
- whether it is still happening.

If the person can't say, find the onset in the logs (step 4) before going further.

If the question is whether something is a problem at all, such as a flag in `top` or one odd log
line, look for user impact:
- errors and 5xx (steps 4 and 6);
- latency (step 6);
- restarts (step 2);
- timeouts logged by callers.

If none of these shows up, say nothing is wrong, give the evidence, and stop.

## 2. Is it running?
`ccloud top -e <env> -v` shows every workload with its pods and flags what is wrong:
- not running, with its reason (CrashLoopBackOff, ImagePullBackOff);
- OOMKilled or restarted in the last 24 hours;
- memory close to its limit, CPU throttled;
- node pressure.

For scheduling or probe failures, read the events (step 0).

A crashing container's last words: `ccloud logs -e <env> -c <container> --since 1h`. For the
run before the latest restart, `kubectl logs <pod> -c <container> --previous` with the context
and namespace from step 0.

## 3. What changed?
Most incidents follow a change. Line up the onset against these:
- `ccloud app` shows each environment's deploy: `synced`, `deploying` with how long and what it
  waits on, or `failed` and why. An environment stuck deploying, for example retrying a migration,
  runs older code than you think; that is the cause to report, not the app's code.
- `ccloud workflow list` shows CI runs, with branch, SHA and age. `--flow release` shows when
  each release ran.
- `ccloud app --summary` shows open PRs with their feature environments, and totals of merges
  and prod deploys over recent weeks.
- The commit that is live now: find the endpoint in this repo's code that returns the build's
  commit (a version, health or info route, or a build-time variable such as `*_COMMIT`). Read it
  on the environment's URL from `ccloud app`. An empty commit means the build doesn't fill it in.
  In that case read the images the pods run, whose tags usually carry the commit:
  `kubectl get pods --context ccloud-<region> -n <env>-<app> -o jsonpath='{..image}'`. Read
  the pods, not the deployment: during a rollout the deployment already names the new image while
  old pods still serve.

If a deploy came just before the onset, the commits between the last good deploy and that one are
the suspects: `git log <good>..<bad>`.

## 4. Errors
- `ccloud logs -e <env> -l error --since 2h` gives the errors (`-l warn` adds warnings).
- Narrow with:
  - `--grep <text>` or `-E <regex>` for one signature;
  - `-c <container>` or `--pod <prefix>` for one workload;
  - `--since-time` with `--until` for the window around the onset.
- `ccloud logs containers -e <env>` lists the containers that logged in the last day. `-c` with
  a name not on that list prints nothing, just like no matches, so check the name first.
- Before trusting an empty result from `-E`, try the expression on a line you know is there.
- Logs come newest first, 200 lines unless you pass `--tail`. A note on stderr that it "showed
  the newest N lines" means the window was cut short: raise `--tail` or narrow the window.
- Count signatures with `-o json`. It prints one object per line with `time`, `namespace`,
  `pod`, `container`, `stream`, `level` and `line`, then a last `{"next": …}` line to skip.
  Compare a window before the onset with one after it.

## 5. Saturation
In `ccloud top -e <env>`:
- **throttled N%** is the share of CPU scheduling periods in the last 5 minutes in which the
  container hit its CPU limit. A container with no CPU limit is never throttled. A throttle share
  far above its CPU use means short bursts, not steady load. It matters only when latency,
  timeouts or errors line up with it.
- **Memory near its limit**, or restarts that climb under load, point at resources, not code.

Slowness with no errors usually lives here or in step 6.

## 6. Traffic and dependencies
`ccloud net -e <env> --since 1h` shows:
- traffic coming in through the ingress: requests per second, the 5xx share and p95 per host and
  service;
- connections to the internet: each destination, with unanswered and reset connections;
- connections the network policy dropped, to anywhere.

An internet dependency that stopped answering shows as unanswered egress, and a blocked call as
a drop. Calls to anything inside the cluster, such as the app's own database or cache, or a
service in another namespace, don't appear unless dropped. Read the caller's logs for their
timeouts and errors instead.

## 7. Data
If the evidence points at the database (slow queries, constraint errors, a migration), read it
through a tunnel only in stage or a feature environment, and only with the person's OK. Prod data
is the person's to look at.

## 8. Hypotheses
Keep a short list: each hypothesis, the check that tells it apart from the others, and the result.
- Test the most likely first.
- Prefer a check that rules a hypothesis out over one that merely agrees with it.
- Don't chase symptoms that started after the onset.
- Don't assume it is last time's cause.

When the code is the suspect and the window is wide, bisect. Write the check as a script that
exits 0 when good and 1 when bad, then run `git bisect run <script>` between the last good commit
and the first bad one.

## 9. Reproduce, fix, prove
1. Capture the live condition: the input, data shape, config and version that trigger it.
2. Shrink it to the smallest case at the lowest level the repo's tests can show. See that test
   fail locally for the right reason.
3. Fix it, and see the test pass.
4. Prove it live with the `ccloud-prove-live` skill.

Report as you go: the symptom, what you checked and found, the cause, the reproduction, and what
proves the fix live. Mention anything unrelated you noticed on the way, but don't chase it.
