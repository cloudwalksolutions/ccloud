# The gateway contract

Each region of a cloud serves one HTTPS gateway (`Region.Gateway`) that ccloud asks for whatever
the Kubernetes API does not hold. Any cloud implements this contract; ccloud knows nothing else
about it. Every call carries `Authorization: Bearer <the caller's cluster ID token>`, and the
gateway answers as that caller, exactly as the cluster's RBAC would.

## `GET /v1/logs`

Query: `namespace` (one or more, required), `start`, `end` (RFC 3339), `limit` (1 to 5000),
`direction` (`forward` or `backward`), `pod` (prefix), `container` (one or more), `contains`,
`regex`, `level` (`error` or `warn`).

```json
{"entries": [{"time": "2026-10-26T07:33:21Z", "namespace": "prod-acme", "pod": "api-7f9c", "container": "api",
  "stream": "stderr", "level": "error", "line": "db query failed"}], "truncated": false}
```

Entries come oldest first. `stream` is `stdout` or `stderr`. `level` is `error`, `warn` or empty, by
the same patterns `level` filters on. `truncated` is true when `limit` cut the answer short. 403
when the caller may not read pod logs in every namespace named; 400 for a parameter it cannot use.

## `GET /v1/logs/containers`

Query: `namespace` (one or more, required), `start`. The containers those namespaces have logged
since `start`.

```json
{"containers": ["api", "nginx"]}
```

## `GET /v1/logs/stream`

The same query as `/v1/logs` but `start` alone, answering NDJSON (`application/x-ndjson`): one
entry per line as it arrives, each sent once, from `start` on (a few seconds ago when absent). A
quiet stream sends `{}` now and then so proxies keep it open. A stream ends with one line naming
why: `{"end": "max duration"}` (reconnect from the last entry's time), `{"end": "access revoked"}`,
or another reason. 429 when the caller already follows as many streams as the gateway allows.

## `GET /v1/me`

Who the caller is: their email, their GitHub login when the cloud knows it, and their `roles`, so a
client shows each person what is theirs. A role is `developer` (their email domain develops an
app), `customer` (an app names them and they develop none), `member` (they are at the host's own
email domain), `admin` (an app's admin, or the organization's), or `guest` alone when none applies. `billingAccount` is the organization's cloud
billing account, for anyone but a guest, when the cloud has one.

```json
{"email": "dev@acme.example", "github": "dev-gh", "roles": ["developer", "admin"], "billingAccount": "000000-111111-222222"}
```

## `GET /v1/me/apps`

Every app the caller develops, in every region, from the cloud's own configuration, so it answers
at once and the same in each region. `page` is the app's own page, `stage` and `prod` its live
addresses. `tools` are where its work lives, each with a `role` (`repository`, `board`) and a
`kind` naming the product (`github`, `jira`), so a client shows the kinds it knows and the name of
any other. Every field but `name` is absent when the cloud has none.

```json
{"apps": [{"name": "acme", "tenant": "acme-co", "page": "https://acme.dev", "stage": "https://app.acme.dev", "prod": "https://app.acme.example",
   "tools": [{"role": "repository", "kind": "github", "name": "acme-co/acme", "url": "https://github.com/acme-co/acme"},
             {"role": "board", "kind": "jira", "name": "ACME", "url": "https://acme-co.atlassian.net/browse/ACME"}]}]}
```

## `GET /v1/apps`

Every app this region hosts that the caller may read, each with its repository, its `kind`, its
`tenant` and the environments `/v1/apps/{app}` would list. Apps the caller can see no environment of
are left out. `kind` is `app`, `website` for a site with no backend of its own, or `platform` for a
service the platform runs for everyone. `tenant` names the customer the app belongs to; a platform
service has none. `page` is the app's own page, as in `/v1/me/apps`, for the app's developers alone.
`billingAccount` is the app's own cloud billing account, for its admins alone, when it bills itself.

```json
{"apps": [{"name": "acme", "repo": "acme-co/acme", "kind": "app", "tenant": "acme-co", "page": "https://acme.dev", "environments": [{"name": "prod", "namespace": "prod-acme", "url": "https://acme.example"}]}]}
```

## `GET /v1/apps/{app}`

The environments this region hosts for the app that the caller may read.

```json
{"environments": [{"name": "ci", "namespace": "ci-acme"}, {"name": "prod", "namespace": "prod-acme", "url": "https://acme.example"}]}
```

`url` is absent when the environment serves nothing. An empty list means this region hosts none the
caller can see.

An environment the cloud deploys may carry `deploy`, its rollout:

```json
{"name": "prod", "namespace": "prod-acme", "deploy": {"state": "deploying", "health": "progressing",
  "message": "waiting for the migration", "since": "2026-12-05T00:05:00Z", "images": ["registry.example/acme/api:3f9a2c4"]}}
```

`state` is `synced`, `deploying`, `failed` or `out-of-sync`. `message` and `since` say what a
deploy is waiting on or why it failed, and when it started; they are absent otherwise. `health`
is `healthy` or whatever the cloud calls anything else, such as `progressing` or `degraded`. An
environment deployed in several parts reports the part that most needs attention: failed, then
deploying, then out of sync, and among equals an unhealthy one. A cloud that cannot tell leaves
`deploy` out.

## `GET /v1/apps/{app}/resources`

Query: `env` (optional, one environment). What each container of those environments uses, and the
pressure on the nodes they run on. Raw numbers; the client decides what to flag.

```json
{"environments": [{"name": "prod", "namespace": "prod-acme",
  "containers": [{"pod": "api-7f9c", "container": "api", "node": "node02",
    "cpu": {"used": 0.31, "request": 0.25, "limit": 1}, "memory": {"used": 412000000, "limit": 1073741824},
    "throttled": 0.02, "restarts": 0, "oomKills": 0}],
  "nodes": [{"name": "node02", "cpuWait": 0.22, "memoryStall": 0.01, "conditions": ["DiskPressure"]}]}]}
```

CPU is in cores and memory in bytes. `request` and `limit` are absent when unset, `throttled` (the
share of CPU periods held back) when there is no CPU limit. `restarts` and `oomKills` count the last
24 hours. `cpuWait` and `memoryStall` are the share of time the node's tasks waited.

## `GET /v1/apps/{app}/network`

Query: `env` (required), `since` (a Go duration, default `1h`). One environment's traffic over that
window. 400 without `env`; 404 when this region hosts no such environment the caller may read.

```json
{"ingress": {"requestsPerSecond": 3.2, "serverErrors": 0.005, "p95Seconds": 0.21},
 "egress": [{"destination": "hydro.nationalmap.gov", "port": 443, "connections": 412, "unanswered": 398, "reset": 3}],
 "drops": [{"destination": "10.0.4.9", "port": 5432, "reason": "POLICY_DENIED", "count": 12}]}
```

`serverErrors` is the share of requests answered 5xx. `egress` lists internet destinations by DNS
name where the cloud saw the lookup, else by IP: `connections` opened, `unanswered` of them with no
SYN-ACK back, and `reset` by the far end. `drops` are connections the network refused.

## `GET /v1/apps/{app}/usage`

What the app used in this region over the last 30 days, for each environment the caller may read,
and the storage buckets the app owns here. 404 when the caller may read none of its environments.

```json
{"environments": [{"name": "prod", "uptime": 0.999, "requests": 120000, "serverErrors": 0.005,
  "p95Seconds": 0.25, "bytesServed": 5000000, "cpuCores": 0.4, "memoryBytes": 300000000,
  "databaseBytes": 800000, "volumeBytes": 2000000}],
 "buckets": [{"name": "acme", "bytes": 3000, "objects": 12}]}
```

`uptime` is the share of uptime probes that succeeded, `requests` and `bytesServed` are totals over
the 30 days, `serverErrors` is the share of requests answered 5xx, and `cpuCores` and `memoryBytes`
are what it uses now. `buckets` holds the app's own bucket and its database backups.

## `GET /v1/apps/{app}/summary`

Query: `weeks` (default 4). Served by the region running the app's `ci` environment; 404 there for a
caller who may not read it.

```json
{"pulls": [{"number": 105, "url": "https://github.com/acme-co/acme/pull/105", "title": "Search by lake", "author": "dev", "branch": "feat/BOAT-105/search",
   "openedHoursAgo": 72, "draft": false, "reviewed": true, "environment": "https://boat-105.acme.dev",
   "checks": [{"flow": "api-tests", "status": "Succeeded", "run": "api-tests-x1"}]}],
 "flow": {"merged": 2, "openToMergeHours": 12, "firstReviewHours": 1.5},
 "delivery": {"deploys": 1, "mergeToProdHours": 1},
 "ci": [{"flow": "api-tests", "runs": 3, "medianSeconds": 700, "firstTryPassRate": 0.5, "reruns": 1}]}
```

`checks` are each flow's latest run on the pull request's head commit. `flow`, `delivery` and `ci`
cover the last `weeks`: medians in hours, one prod deploy per commit deployed, and a commit's first
CI run per flow as its first try.

## `GET /v1/apps/{app}/state`

How an app is doing at a glance, for an app the caller develops; 404 otherwise. Any region answers
for every region, when the caller comes through the cloud's sign-in rather than a cluster token.
`pulls` counts its open pull requests. `prod` says whether prod is up now, and over 30 days its
`uptime` and `serverErrors` as shares and its `requests` as a total. `alerts` counts the app's
alerts firing now, in any environment, with their titles; it is absent when the cloud cannot read
them. Each region's part is kept for a minute.

```json
{"pulls": {"open": 3}, "prod": {"up": true, "uptime": 0.9991, "requests": 12400, "serverErrors": 0.002},
 "alerts": {"firing": 1, "titles": ["App down"]}}
```

## `GET /v1/apps/{app}/pulls`

The app's open pull requests, each with the feature environment built from it and its checks, as in
`/summary`, without the weeks of history. Read from the region running the app's `ci` environment;
any region answers for it, as `/state` does. 404 for a caller who may not read it.

```json
{"pulls": [{"number": 105, "url": "https://github.com/acme-co/acme/pull/105", "title": "Search by lake", "author": "dev", "branch": "feat/search",
   "draft": false, "environment": "https://acme-105.acme.dev", "checks": [{"flow": "api-tests", "status": "Succeeded", "run": "api-tests-x1"}]}]}
```
