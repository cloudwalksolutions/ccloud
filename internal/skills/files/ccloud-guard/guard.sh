#!/bin/sh
input=$(cat)

has() { printf '%s' "$input" | grep -Eq -- "$1"; }

deny() {
	printf 'ccloud guard: %s\n' "$1" >&2
	exit 2
}

ask() {
	printf '{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"ask","permissionDecisionReason":"ccloud guard: %s"}}\n' "$1"
	exit 0
}

prod='(-e|--env)[ =]+prod([^a-zA-Z0-9_-]|$)'
changes='ccloud .*(workflow +(rerun|cancel)|db +(reset|restore|backup|backups +[^|;&]*--from|tunnel)|env +pull)'
kubectl_writes='kubectl .*[ "](apply|create|delete|edit|patch|replace|scale|set|label|annotate|exec|port-forward|cp|attach|run|debug|drain|cordon|uncordon|taint|rollout +(restart|undo|pause|resume))( |$|\\")'

if has "$changes" && has "$prod"; then
	deny "nothing an agent runs may change prod. If prod needs this, give the person the exact command and let them type it."
fi
if has '--dangerously-'; then
	deny "--dangerously-* flags are for a person to type. Give them the exact command instead."
fi
if has 'ccloud .*db +tunnel' && has '(^|[ "])(-s|--sensitive)([ "=]|$)'; then
	deny "this prints the database password whole. Run the tunnel without --sensitive."
fi
if has "$kubectl_writes" && has 'prod-'; then
	deny "kubectl may only read prod namespaces (get, describe, logs, top, events)."
fi
if has 'kubectl .*(get|describe) +(secrets?|secret/)'; then
	deny "secrets are never read into the session."
fi
if has '"file_path" *: *"[^"]*/\.env(\.[^"/]*)?"' || has '(cat|less|more|head|tail|bat|source) +[^|;&]*\.env([ .]|$|\\")'; then
	deny "env files hold secrets and are never read into the session. Learn the config from the code that reads it."
fi
if has 'CCLOUD_LIVE_ENV=prod'; then
	ask "this runs tests against prod. Approve only if every scenario in it is read-only."
fi
if has "$changes"; then
	ask "this changes a live environment (a CI run, a database or a local env file)."
fi
exit 0
