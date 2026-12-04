# The commit an environment serves

`ccloud-prove-live` must know an environment serves the tested commit before it runs anything
against it. Apps already serve their build's commit from an endpoint of their own, but ccloud
can't read it. So the skill finds the endpoint in the app's code and reads it with `curl`, polling
by hand until the commit shows. That is the one step of the skill that isn't a ccloud command.

Wanted:
- `ccloud app` shows the commit each environment serves.
- A way to wait until an environment serves a given commit, with a time limit, exiting non-zero
  on timeout, like `workflow watch --exit-status`.

Open: where ccloud learns an app's endpoint and the field that holds the commit. Options:
- a key in the repo's `app.yaml`;
- a convention every app follows;
- the gateway reading the running image's commit instead, which needs no endpoint at all.

Found in battle-testing the skills (#63).
