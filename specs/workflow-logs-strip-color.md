# `workflow logs` drops a step's own color codes when piped

`ccloud logs` strips an app's ANSI color codes from piped output (#61). `ccloud workflow logs`
does not: a step's own colored output reaches stdout as `step<TAB>\x1b[31mFAILED\x1b[0m …`, and
`grep -E 'FAILED'` patterns anchored on the text around it miss.

The `ccloud-ci-failure` skill greps these logs for the first error, so this is where an agent first
notices. Piped `workflow logs` should strip color codes the same way `logs` does, and keep them on
a terminal.

Found in battle-testing the skills (#63).
