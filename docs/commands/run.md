# `press run`: runs one workflow of your process

Run `press run` to run a workflow's blocks in order, with one command: `prepare` before your
release tool tags, and `publish` after it. Your release tool's hooks call it, and you call it
yourself to finish a release.

## Example

```bash
# Build, sign, notarise and keep 1.4.0
press run prepare 1.4.0
```

Among other lines, a command-line tool prints these:

```text
== press run prepare 1.4.0, Mon Nov 30 10:15:04 2026, logged to /Users/someone/Library/Logs/press/widget-1.4.0.log
Building widget 1.4.0 from 1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b
Built widget for darwin/arm64
Signed widget for darwin/arm64
Sending it to Apple's notary service…
Submission 11111111-2222-3333-4444-555555555555: waiting on Apple's answer…
Submission 11111111-2222-3333-4444-555555555555: Accepted
Verified widget for darwin/arm64
Packaged widget_1.4.0_darwin_arm64.tar.gz
Summed into widget_1.4.0_checksums.txt
Kept in /Users/someone/Library/Caches/press/widget/1.4.0:
```

After the tag, the same command runs the publishing workflow:

```bash
# Say what publish would send, and send nothing
press run publish 1.4.0 --dry-run
# Upload the release, and tell the tap
press run publish 1.4.0
```

## Synopsis

```text
Usage: press run <workflow> <version> [<ref>] [--dry-run]
```

| Argument or flag | Meaning |
|---|---|
| `<workflow>` | A workflow of the project's process, such as `prepare` |
| `<version>` | The release, such as `1.4.0`. Required |
| `<ref>` | A branch, tag or commit to build in place of HEAD |
| `--dry-run` | Say what each block would send, and send nothing |

A ref is only for a workflow that builds, such as `press run prepare 1.4.0 main`. `--dry-run` is
only for a workflow made only of publishing blocks. Anything else exits 2.

A publish dry run needs the release `prepare` kept. Before `prepare`, it refuses with a message
that starts `nothing kept to`, and [`press check 1.4.0`](check.md) is the check.

## Details

`press run` needs a schema 2 `.press.toml` with a process: one it names in `processes.toml`, or
its own `[workflows]`. A schema 1 file, or one with no process, is refused with exit 3. A
workflow the process doesn't have exits 2, and the `fix:` line lists the ones it has.

Before the first block, press checks what the blocks need, quietly. The build workflow, the one
that builds and keeps, runs before the tag. So it checks what every workflow of the process
needs, publishing included. Any other workflow checks only what its own blocks need.

What press works on depends on the workflow:

| The workflow | What it works on |
|---|---|
| Builds | The commit the ref names, or HEAD, and its config |
| Only publishes | The tag, its config and the kept release |
| Neither | What's built, which must be this version |

A workflow that builds runs in a fresh worktree of that commit, in the work folder, and holds the
folder until it ends. A build of HEAD refuses a checkout with changes beyond the bookkeeping. In a
Developer ID project, it also refuses a tag already made. If a block fails once the build has
begun, press removes what that run built.

A workflow that doesn't build may end in publishing blocks, which work on the tag. A workflow
that publishes reads the tag's `.press.toml`, and is checked against it before anything uploads.
If the kept release doesn't fit the tag, press builds the tag again with the build workflow
first. The order rules each process keeps are on [`processes.toml`](../reference/processes-toml.md).

The run logs to the release's log, such as `widget-1.4.0.log`. [Commands](../commands.md) lists
the exit codes. If Apple doesn't answer a `notarise` or `testflight` block in time, the run exits 4.

## Related

- [Processes: your release steps, named once in config](../processes.md)
- [Your release tool: two hooks run the whole release](../release-tool.md)
- [Finishing a release: rerun only what failed](../finishing-a-release.md)
