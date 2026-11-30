# `processes.toml`: named processes for every project

`processes.toml` holds your named processes. Each process is a set of workflows, and each
workflow is an ordered list of blocks. A project picks a process by name in `.press.toml`.

The file lives in the config folder: `~/.config/press/processes.toml`, or the folder
`PRESS_CONFIG_DIR` names. It's optional, and only a project that names a process needs it.

## Example

```toml
schema = 2

# A command-line tool
[go-tool]
prepare = [
  "build", "sign", "notarise", "staple",
  "verify", "package", "sum", "keep",
]
publish = ["github-release", "tap"]

# An iPhone app
[ios-app]
prepare = ["archive", "keep"]
publish = ["testflight"]
```

A project takes the first with `process = "go-tool"` in `.press.toml`.

## Keys

| Key | Type | Meaning |
|---|---|---|
| `schema` | integer | Required, and `2` |
| `[<process>]` | table | A process, named in lower-case letters, digits and `-` |
| `<workflow>` | list of strings | A workflow in that process: its blocks, in order |

Each process holds at least one workflow. A workflow name takes lower-case letters, digits and
`-`, such as `prepare`. Each workflow holds at least one block, each a block press has, and
each only once. press reads the file strictly: it refuses any other key, or a value of the wrong
type.

A project's own `[workflows]` in `.press.toml` take the same shape and rules. press refuses a
`.press.toml` that holds both `process` and `[workflows]`, when it reads the file.

## Order rules

Once a project picks a process, press holds the process to these rules for that project:

| If a workflow | For example |
|---|---|
| holds a block of the other kind of project | `archive` beside `build` |
| runs blocks out of order | `sign` before `build` |
| builds and also publishes | `build` with `tap` |
| builds, and leaves out a block another needs | `notarise` with no `sign` |
| holds `tap`, and the project ships no formula or cask | `tap` in a Mac app with no cask |

Two more rules cover the whole process:

- If any workflow publishes, exactly one workflow builds and keeps. press runs that one again to
  build a tag afresh.
- If the project ships a formula or cask, a workflow holds `tap`.

Blocks run in this order. A workflow may leave any of them out, but one that builds holds each
block the others need. The next section lists them.

```text
build → sign → notarise → staple → verify →
package → sum → keep → github-release → tap
```

An App Store project runs `archive`, then `keep`, then `testflight`.

## Blocks a building workflow needs

A workflow that builds holds each block that the blocks after it need:

| Block | Needs before it |
|---|---|
| `sign` | `build` |
| `notarise` | `sign` |
| `staple` | `notarise` |
| `verify`, `package` | `sign`; `staple` too if an app ships as itself |
| `sum` | `package` |
| `keep` | `sum`; `notarise` if anything is notarised |
| `keep`, in an App Store project | `archive` |

A workflow that doesn't build has no such need: it works on what's already built.

## When press checks

| When | What press checks | Exit code |
|---|---|---|
| press reads the file | The keys, names and blocks above | 3 |
| a project picks the process | That the process is there, and the order rules | 3 |
| a publishing workflow meets the tag | The order rules, against the tag's `.press.toml` | 1 |

press reads `processes.toml` at `press check` and `press run`, and when a publishing block runs
alone. No other command reads it, so a broken file never stops `press sign --dev`.

Each refusal names what broke the rule and how to fix it. Before anything is published, a
publishing workflow is checked against the `.press.toml` in the tag, because the tag may ship
differently from HEAD.

## Related

- [Processes: your release steps, named once in config](../processes.md)
- [`.press.toml`](press-toml.md)
- [Configuration](../configuration.md)
