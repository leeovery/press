# Processes: your release steps, named once in config

A process names the blocks your release runs, in order, once in `processes.toml`. Every project
that ships the same way picks it by name, so no project needs a release script of its own. You'd
write one before your first `press run`, and a second project then picks it unchanged.

## Try it

Write the process once, in `~/.config/press/processes.toml`:

```toml
schema = 2

# A command-line tool: built and kept before
# the tag, published after it.
[go-tool]
prepare = [
  "build", "sign", "notarise", "staple",
  "verify", "package", "sum", "keep",
]
publish = ["github-release", "tap"]
```

Pick it in the project's `.press.toml`:

```toml
schema = 2
name = "widget"
process = "go-tool"
# with [binary], [package] and
# [output.formula], left out here
```

This page leaves out the tables that say what the project builds and ships.
[`.press.toml`](reference/press-toml.md) has them.

Then check it, and run each workflow:

```bash
# Show the process, and check what it needs
press check 1.4.0
# Build, sign, notarise and keep 1.4.0
press run prepare 1.4.0
# After the tag, say what publish would send
press run publish 1.4.0 --dry-run
```

Among other lines, `press check` prints these for the process:

```text
widget
  process           go-tool, from ~/.config/press/processes.toml
    prepare         build, sign, notarise, staple, verify, package, sum, keep
    publish         github-release, tap
```

## What happens

- Each block is a command that also runs alone, so `press tap 1.4.0` runs only the tap block.
- `press run` runs one workflow, the blocks in the order you listed them, and stops at the first block that fails.
- Before `prepare` builds, press checks what every workflow needs, so a GitHub or tap problem stops the release before the tag.
- `prepare` builds HEAD in a fresh worktree, or the ref you give after the version, for example `press run prepare 1.4.0 main`.
- `publish` reads the tag's `.press.toml` and sends the kept release, building the tag again first if the kept release doesn't fit it.
- `--dry-run` says what each publishing block would send, and sends nothing. It needs the release `prepare` kept: before then, `press check 1.4.0` is the check.

Blocks run in this order:

```text
build → sign → notarise → staple → verify →
package → sum → keep → github-release → tap
```

An App Store project has three blocks, in this order:

```text
archive → keep → testflight
```

A workflow may leave any of them out, but one that builds holds each block the others need. For
example, a workflow with `notarise` and `build` holds `sign` too.

## Good to know

- Your release tool calls `press run prepare "$VERSION"` before the tag, and `press run publish "$VERSION"` after it. The names `prepare` and `publish` are yours: press has no `press prepare` command.
- press refuses a process that breaks the order rules, at `press check`, at `press run`, and when a publishing block runs alone. [`processes.toml`](reference/processes-toml.md) lists the rules.
- A project that ships differently can write its own `[workflows]` in `.press.toml`, in the same shape. A change to a named process reaches every project that picks it.
- A process holds blocks only. press has no block for a step of your own, such as writing a changelog, so that step belongs in your release tool.

## Reference

| Page | What it covers |
|---|---|
| [`processes.toml`](reference/processes-toml.md) | Every key and rule |
| [`.press.toml`](reference/press-toml.md) | `process` and `[workflows]` |
| [`press run`](commands/run.md) | The arguments and `--dry-run` |
| [Troubleshooting](troubleshooting.md) | What each refusal means |

## Related

- [Your release tool: two hooks run the whole release](release-tool.md)
- [Before the tag: problems found while they're cheap](before-the-tag.md)
- [Finishing a release: rerun only what failed](finishing-a-release.md)
