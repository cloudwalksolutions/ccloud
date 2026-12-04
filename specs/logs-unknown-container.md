# `logs -c` names a container that never logged

`ccloud logs -e <env> -c <name>` prints nothing, and exits 0, both when the container logged
nothing in the window and when no container by that name ever logged. The second is a mistake
the user can't see. Some containers' logs are not collected at all, and those look the same.

When no container in the environment by that name logged in the last 24 hours, `logs` should say
so on stderr and list the ones that did, as `logs containers` does, and exit non-zero.

Found in battle-testing the skills (#63): `ccloud-diagnose` asked for a cache's logs and took the
empty result for a quiet cache.
