# Troubleshooting: config files and processes

These failures come from the four config files, and from the process a project picks. press reads
each file strictly and refuses it whole, so a typing slip stops press before it does anything. A
config failure exits 3. Every key is on the [Configuration](../configuration.md) pages.

A config failure starts with the path of the file, then what's wrong in it:

```text
press: ~/.config/press/account.toml: unknown key apple.teams
```

press names `.press.toml` by where it read it. `press check` and `press run` read it from the
commit HEAD names, as `HEAD:.press.toml`. `press run` given a ref reads that ref's, such as
`main:.press.toml`.
Publishing after the tag reads it from the tag, as `v1.4.0:.press.toml`. A block that runs alone
on your checkout gives the full path of the file.

## No account config

```text
press: press has no account config at ~/.config/press/account.toml
```

Every command but `press agent`, `press version` and `press help` needs `account.toml`. press looks in
`~/.config/press`, or in the folder `PRESS_CONFIG_DIR` names.

Write the file with `schema = 2`, your team under `[apple]`, and your key under
`[app_store_connect]`. [`account.toml`](../reference/account-toml.md) shows a whole one. If you
keep your config somewhere else, set `PRESS_CONFIG_DIR` to that folder.

## An unknown key

```text
press: ~/.config/press/account.toml: unknown key apple.teams
```

press refuses any key it doesn't know, rather than ignore a misspelt one. Check the spelling, and
the table the key sits under, against the reference page for the file. If the key is from a newer
press, run `brew upgrade leeovery/tools/press`.

## A value of the wrong type

```text
press: HEAD:.press.toml: binary.targets must be a list of strings
```

Each key takes one type of value, such as a string in quotes or a list in brackets. Correct the
value as the message says. A message such as
`apple.team must be a team ID, as ABCDE12345` gives the shape press expects.

## The file isn't TOML

```text
press: HEAD:.press.toml: isn't TOML: line 4: …
```

The file doesn't parse, so press reads none of it. The line number and the words after it say
where the parser stopped. A missing quote, or a key given twice, are the usual causes.

## schema is required

```text
press: ~/.config/press/machine.toml: schema is required
fix: add schema = 2 at the top of machine.toml
```

`account.toml`, `machine.toml` and `processes.toml` must each start with `schema = 2`. Add the
line at the top of the file.

`.press.toml` needs the line too, and press words its refusal differently, as the next problem
shows.

## press reads schema 2 only

```text
press: HEAD:.press.toml: schema is missing, and press reads schema 2 only
fix: rewrite it in schema 2, as press agent project shows (https://github.com/leeovery/press/blob/main/docs/reference/press-toml.md)
```

`.press.toml` has no `schema = 2` line, or names an older schema. press reads schema 2 only. A
`.press.toml` written for an older press gets this refusal, once the file parses as TOML.

The fix depends on the file:

| If the file | Do this |
|---|---|
| Has no `schema` line | Add `schema = 2` at the top |
| Says `schema = 1` | Change that line to `schema = 2` |

Then fix each key press refuses next. [`.press.toml`](../reference/press-toml.md) lists every key
schema 2 takes, and `press agent project` prints a whole file for each kind of project.

## A tag's config is older than schema 2

```text
press: v1.4.0:.press.toml: schema is missing, and press reads schema 2 only, so this press can't build or publish v1.4.0
fix: release the project's next version on schema 2, as press agent project shows (https://github.com/leeovery/press/blob/main/docs/reference/press-toml.md)
```

A tag holds the `.press.toml` it was released with, and a tag can't change. If that file is older
than schema 2, this press can't build or publish the tag. Move the project to schema 2 at HEAD,
and release the next version, such as `1.4.1`.

## The project has no process

```text
press: HEAD:.press.toml has no process, so press run has nothing to run
```

`.press.toml` names no process and writes no `[workflows]`. Add a line such as
`process = "go-tool"`, naming a process in `processes.toml`, or write the workflows in
`.press.toml` itself.

## The process isn't there

```text
press: ~/.config/press/processes.toml has no process go-tool, which HEAD:.press.toml names
fix: it has mac-app, ios-app: name one of them, or add [go-tool] to it
```

`.press.toml` names a process that `processes.toml` doesn't hold. If `processes.toml` is missing
altogether, press says so, and names the folder it looked in.

| If | Then |
|---|---|
| The name is misspelt | Correct `process` in `.press.toml` |
| This Mac lacks the process | Copy `processes.toml` from the Mac that has it |
| No Mac has it yet | Add it, as [`processes.toml`](../reference/processes-toml.md) shows |

`processes.toml` is the same on every Mac that releases, so copy it with `account.toml`.

## A process and its own workflows

```text
press: HEAD:.press.toml: process names go-tool, and [workflows] writes the project's own: a project takes one or the other
```

A project takes a named process whole, or writes its own workflows. Neither wins, so press refuses
the file. Keep `process`, or keep `[workflows]`.

## An embedded app with no binary

```text
press: HEAD:.press.toml: app[0] is embedded, and there's no [binary] to ship it inside
fix: give a [binary] to embed it in, or take app[0].embed out
```

An app with `embed` ships only inside a binary, so the project needs a `[binary]` too. The number
counts the `[[app]]` tables from 0, in the order the file gives them. Add the `[binary]` that
ships the app, or take `embed` out so the app ships as itself.

## A process breaks an order rule

```text
press: ~/.config/press/processes.toml: go-tool.prepare builds, so notarise needs sign before it
```

press checks the order of the blocks in each workflow at `press check`, at `press run`, and when a
publishing block runs alone. Each refusal names the rule it broke and how to fix it. The messages
take these shapes:

- `… builds and publishes, but a workflow that builds runs before the tag`
- `… builds, so <block> needs <block> before it`
- `… runs <block> before <block>`
- `… holds archive, an App Store block, and widget is a Developer ID project …`
- `… publishes, and no workflow builds and keeps`
- `… ships a formula, and no workflow of … holds tap to push it`
- `… holds tap, and widget has no formula or cask for it to push`

[`processes.toml`](../reference/processes-toml.md) lists every rule. If the process serves other
projects too, the fix may suggest naming another process rather than changing this one.

## The workflow isn't in the process

```text
press: widget's process has no workflow publsh
fix: name one it has: prepare, publish
```

`press run` takes a workflow name from the process. The name is misspelt, or the process doesn't
hold it. This is a usage error, so press exits 2 and prints the help for `press run`.

## The version came first

```text
press: 1.4.0 is a version, and press run takes a workflow first
fix: name the workflow first, as press run prepare 1.4.0
```

The workflow comes before the version: `press run prepare 1.4.0`. This is a usage error too.

## --dry-run or a ref the workflow doesn't take

```text
press: --dry-run is for a workflow of publishing blocks alone, and prepare holds build
press: a ref is for a workflow that builds, and publish doesn't
```

`--dry-run` sends nothing, so it suits only a workflow made of publishing blocks. A ref names what
to build, so only a workflow that builds takes one. Both exit 2. Leave out the flag or the ref.
To see what a publishing block would send, run it alone, such as `press tap 1.4.0 --dry-run`.

## Related

- [Processes: your release steps, named once in config](../processes.md)
- [`processes.toml`](../reference/processes-toml.md)
- [Troubleshooting](../troubleshooting.md)
