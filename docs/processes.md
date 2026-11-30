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

Pick it in the project's `.press.toml`, beside what the project builds and ships:

```toml
schema = 2
name = "widget"
process = "go-tool"
```

Then check it, and run each workflow:

```bash
# Show the process, and check what it needs
press check 1.4.0
# Build, sign, notarise and keep 1.4.0
press run prepare 1.4.0
# After the tag, say what publish would send
press run publish 1.4.0 --dry-run
```

Among its lines, `press check` names the process, the file it came from, and each workflow:

```text
widget
  process           go-tool, from ~/.config/press/processes.toml
    prepare         build, sign, notarise, staple, verify, package, sum, keep
    publish         github-release, tap
```

## What happens

- Each block is a command that also runs alone, so `press tap 1.4.0` runs only the tap block.
- `press run` runs one workflow, its blocks in the order you listed them, and stops at the first that fails.
- Before `prepare` builds, press checks what every workflow needs, so a GitHub or tap problem stops the release before the tag.
- `prepare` builds HEAD in a fresh worktree, or the ref you give after the version, for example `press run prepare 1.4.0 main`.
- `publish` reads the tag's `.press.toml` and sends the kept release, building the tag again first if the kept release doesn't fit it.
- `--dry-run` says what each publishing block would send, and sends nothing.

## Order rules press holds you to

A process that breaks a rule is refused with exit code 3. The error names the workflow and how to
fix it. press checks the first and last rows as it reads the file. The rest depend on what the
project builds, so press checks them once a project picks the process. That's at `press check`
and `press run`, and when a publishing block runs alone.

| If a workflow | The fix says |
|---|---|
| names a block press doesn't have, or one twice | the blocks press has |
| runs blocks out of order, such as `sign` before `build` | the order to use |
| holds a block of the other kind of project, such as `archive` beside `build` | to take it out |
| builds and also publishes | to publish in a workflow of its own |
| builds, and leaves out a block another needs, such as `sign` before `notarise` | the block to add |
| publishes, and not exactly one workflow builds and keeps | to build and keep in one |
| holds `tap`, and the project ships no formula or cask | to take `tap` out, or add one |
| is written in `.press.toml` beside `process` | to keep one or the other |

A project that ships a formula or cask is refused too, if no workflow holds `tap`.

Blocks run in this order, and a workflow may leave out any of them:

```text
build → sign → notarise → staple → verify →
package → sum → keep → github-release → tap
```

An App Store project has three blocks, in this order:

```text
archive → keep → testflight
```

## Good to know

- Your release tool calls `press run prepare "$VERSION"` before its tag, and `press run publish "$VERSION"` after it. [Your release tool](release-tool.md) shows the hooks.
- The names `prepare` and `publish` are yours: press knows no workflow by name, and has no `press prepare` command.
- A project that ships differently can write its own `[workflows]` in `.press.toml`, in the same shape. A change to a named process reaches every project that picks it.
- A process holds blocks only. press has no block that runs a command of your own, so a step press doesn't have belongs in your release tool.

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
