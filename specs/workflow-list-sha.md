# `workflow list` shows the commit of runs on main

`ccloud workflow list` fills its SHA column from a run's `sha` label. Runs on `main`, such as a
release or a scheduled system-tests run, carry no such label, so the column is empty, and
`workflow view` doesn't name the commit either. Matching one of those runs to a commit is then a
guess from timing.

Show the commit for every run. If the label is absent, take it from the run's revision parameter
when that is a commit. When it is a branch, resolving the branch to a commit is a CI change,
outside ccloud, and belongs with the platform.

Found in battle-testing the skills (#63): `ccloud-prove-live` could not find the release run for
a merge commit except by time.
