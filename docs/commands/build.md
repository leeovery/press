# `press build`: builds a release in a fresh worktree

Run `press build` to build the apps and binaries of a Developer ID project from one commit, away
from your own checkout. A workflow runs it first; run it alone to try a build, or to work through a
release one block at a time.

## Example

```bash
# Build HEAD as release 1.4.0
press build 1.4.0
```

```text
== press build 1.4.0, Mon Nov 30 10:15:04 2026, logged to /Users/someone/Library/Logs/press/widget-1.4.0.log
Building widget 1.4.0 from 1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b
Built widget for darwin/arm64
Built widget for darwin/amd64
```

A Mac app prints `Built Widget.app`. An embedded app prints a line that says it was signed, and
where it went in the worktree.

## Synopsis

```text
Usage: press build <version> [<ref>]
```

| Argument | Meaning |
|---|---|
| `<version>` | The release, such as `1.4.0`. Required |
| `<ref>` | A branch, tag or commit to build in place of HEAD |

`press build` takes no flags. A ref comes after the version, for example `press build 1.4.0 main`.

## Details

press reads `.press.toml` from the commit it builds, HEAD or the ref, not from your checkout. It
builds that commit in a fresh [worktree](../glossary.md), in the project's work folder in the
cache. Each app builds first, then the binary for each target, with your `build` command and its
placeholders filled.

Each part is checked as it's built:

- An app's version must be the release's, less any pre-release suffix. Its bundle ID must be
  the `identifier` you gave.
- A go binary must carry the commit it was built from, with no changes beside it.
- The binary for this Mac's chip runs, and must print the version you gave.

Before it builds HEAD, press refuses a checkout with changes beyond the bookkeeping, and a tag
already made for the version. It checks again after the build that HEAD hasn't moved. A ref skips
both checks. Each file in `worktree_include` must be in your checkout, and ignored by git.

`press build` clears the work folder first, so it replaces any build that isn't kept. If it fails,
what it built stays in the work folder, for you to look at. It holds the work folder while it
runs. Until it ends, press refuses another command of the project that needs the work folder.
`press check` still runs, and so does a publishing block run alone, unless it builds the tag again.

An App Store project has no `build` block: [`press archive`](archive.md) builds it. `press build`
needs no process, so a project with none can run it too. It logs to the release's
log. [Commands](../commands.md) lists the exit codes: a missing or malformed version exits 2.

## Related

- [`press sign`](sign.md): the block after `build`.
- [Command-line tools: signed, notarised and packaged](../command-line-tools.md)
- [Mac apps: every part signed, the whole app notarised](../mac-apps.md)
