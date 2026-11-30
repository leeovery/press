# Processes: processes.toml and [workflows]

A process is a project's workflows, each an ordered list of blocks. Write
it once in processes.toml, in the config folder, and each project that
ships the same way picks it by name. This one serves a Go tool, a Mac app
and an iPhone app, and every example in press agent project:

```toml processes.toml
schema = 2

# A command-line tool: built and kept before
# the tag, published after it.
[go-tool]
prepare = [
  "build", "sign", "notarise", "staple",
  "verify", "package", "sum", "keep",
]
publish = ["github-release", "tap"]

# A Mac app shipped as a cask: the same
# blocks, apart so either can change alone.
[mac-app]
prepare = [
  "build", "sign", "notarise", "staple",
  "verify", "package", "sum", "keep",
]
publish = ["github-release", "tap"]

# An iPhone app: archived and kept before
# the tag, sent to TestFlight after it.
[ios-app]
prepare = ["archive", "keep"]
publish = ["testflight"]
```

A project picks one with `process = "go-tool"` in .press.toml. Process
and workflow names are lower-case letters, digits and `-`; each workflow
holds at least one block press has, each once.

## A project's own workflows

A project that ships differently writes `[workflows]` in .press.toml, in
the same shape, in place of `process`: never both. This one ships a Go tool
to a GitHub release alone, with no tap:

```toml .press.toml
schema = 2
name = "widget"

[workflows]
prepare = [
  "build", "sign", "notarise", "staple",
  "verify", "package", "sum", "keep",
]
publish = ["github-release"]

[binary]
kind = "go"
identifier = "com.acme.widget"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -ldflags "-X main.version={version}" -o {out} ./cmd/widget'
version = "{version}"

[package]
name = "widget_{version}_{os}_{arch}.tar.gz"
checksums = "widget_{version}_checksums.txt"
```

A project with neither has no process: each block runs alone, and
press run refuses it.

## Choosing: a shared process or the project's own

processes.toml serves every project that picks from it, on every Mac it's
copied to, so a change there changes their releases too.

- The project ships as a process already does: pick it.
- It ships the same way as others will: add a new process, and pick it.
- It's the only one that ships this way: give it its own [workflows].
- Change an existing process only once the person says which projects
  pick it, and that each should change.

## What each block needs

The blocks, in the order they run:

    build, sign, notarise, staple, verify, package, sum, keep,
    github-release, tap        (a Developer ID project)
    archive, keep, testflight  (an App Store project)

- build: what .press.toml says to build, committed; a clean checkout.
- sign: the signing keychain, and its one Developer ID identity.
- notarise, and archive and testflight: the App Store Connect key.
- staple: Apple's ticket; it staples each app that ships as itself, and
  nothing else.
- keep: what's built, notarised since it was signed where anything is.
- github-release: origin naming the GitHub repository, gh signed in,
  and the tag's GitHub release, made by the release tool.
- tap: [tap] in account.toml, an [output.formula] or [output.cask], and
  its template committed.
- archive: Xcode, the Apple Development identity in the keychain, and the
  project's DEVELOPMENT_TEAM set to account.toml's team.
- testflight: the app in App Store Connect, under its bundle ID.

A workflow that builds holds, before each block, the blocks it needs:

    sign                  build
    notarise              sign
    staple                notarise
    verify, package       sign; staple too if an app ships as itself
    sum                   package
    keep (Developer ID)   sum; notarise if anything is notarised
    keep (App Store)      archive

A workflow that doesn't build works on what's already built or kept, and
needs none of these.

## The order rules

press refuses a process that breaks them, for the project that takes it.
A workflow:

- holds only blocks of the project's kind: no archive beside build;
- runs its blocks in the order above, any left out;
- doesn't both build and publish: building runs before the tag, and
  publishing after it;
- holds tap only if the project ships a formula or cask.

And the whole process:

- If any workflow publishes, exactly one workflow builds and keeps: press
  runs it again to build a tag whose kept release doesn't fit it.
- If the project ships a formula or cask, a workflow holds tap.

## When press checks

- As it reads the file, at any command that reads it: the keys, names
  and blocks. Exit 3.
- At press check, press run, and a publishing block run alone: that the
  process is there, and the order rules. Exit 3.
- As a publishing workflow meets the tag: that workflow, against the
  tag's .press.toml. Exit 1. If it must build the tag again, HEAD's build
  workflow too, the same way.

Only press check, press run, the publishing blocks and press agent read
processes.toml, so a broken one never stops press sign --dev. Each refusal
names the rule broken and how to fix it.

In depth:
https://github.com/leeovery/press/blob/main/docs/reference/processes-toml.md
https://github.com/leeovery/press/blob/main/docs/processes.md
