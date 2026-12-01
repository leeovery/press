# `.press.toml`: what a project builds and ships

The project's config file, at the top of its repository. It says what press builds, where the
release ships, and which process the project takes. This page covers schema 2, and schema 1 in a
short last section.

## Example

A command-line tool, shipped in a Homebrew formula:

```toml
schema = 2
name = "widget"
process = "go-tool"
tag = "v{version}"
bookkeeping = [
  "CHANGELOG.md",
  { path = "app.yml", line = "version: {version}" },
]

[binary]
kind = "go"
identifier = "com.acme.widget"
targets = ["darwin/arm64", "darwin/amd64"]
build = """
go build -trimpath \
  -ldflags "-X main.version={version}" \
  -o {out} ./cmd/widget"""
version = "widget version {version}"

[package]
name = "widget_{version}_{os}_{arch}.tar.gz"
checksums = "widget_{version}_checksums.txt"

[output.formula]
```

press reads `.press.toml` from the commit it builds, so commit each change before a release.
press reads the file strictly: it refuses an unknown key, or a value of the wrong type, and
names the key. A string, when given, can't be empty.

## Top-level keys

| Key | Type | Default | Meaning |
|---|---|---|---|
| `schema` | integer | none: schema 1 | `2` |
| `name` | string | required | Names the project |
| `process` | string | none | A process in `processes.toml` |
| `[workflows]` | table | none | The project's own process |
| `tag` | string | `v{version}` | The tag pattern |
| `bookkeeping` | list | none | Files your release tool may change |
| `worktree_include` | list of strings | none | Untracked files the build needs |

`name` takes letters, digits, `.`, `_` and `-`, starting with a letter or digit. It can't be
`taps`, in any case, because that folder in the cache holds press's clones of the taps. The name
names:

- the project's folder in the cache, and the project's logs;
- the binary the project builds;
- the formula or cask, unless `token` gives another name.

A project takes `process` or `[workflows]`, never both: press refuses a file that holds both.
`[workflows]` take the same shape and rules as a process in
[`processes.toml`](processes-toml.md). A project with neither runs each block alone, and
`press run` refuses it.

`tag` holds `{version}` exactly once, for example `release/v{version}`. Beside `{version}`, it
takes only letters, digits, `.`, `_`, `/` and `-`, and it must make a tag git accepts. Your release
tool must tag the same way.

`worktree_include` lists files that git ignores, such as a local settings file. press copies each
from your checkout into the worktree before the build. Each is a path inside the repository,
listed once, with no `..`, glob or backslash. When press builds or checks, it refuses a path:

- that isn't in the checkout;
- that git tracks;
- that git doesn't ignore.

## Bookkeeping entries

Each entry in `bookkeeping` takes one of two forms:

| Entry | What may change |
|---|---|
| A path, such as `"CHANGELOG.md"` | The whole file, or a whole folder |
| `{ path, line }` | Only the lines the pattern matches |

A line pattern is the text of the line with `{version}` once where the version stands. It needs
text beside `{version}`, because `{version}` alone would match every number in the file. It fits
on one line.

A tag may change a whole path freely since the build. It may change a line only to the
release's version. Other rules for the list:

- Each path is inside the repository and listed once, with no `..`, glob or backslash.
- A folder counts with all it holds, written with or without a `/` at the end. A line names a
  file, never a folder.
- A file with a line can't sit inside a folder listed whole.
- `.press.toml` can't be listed, because a change to it changes what's built.

## Apps and their parts

```toml
# In .press.toml: schema, name and
# [package] are left out here
[[app]]
path = "Widget.app"
identifier = "com.acme.widget"
entitlements = "app/Widget.entitlements"
build = ["scripts/bundle {dir} {version}"]

[[app.inside]]
path = "Contents/Frameworks/WidgetKit.framework"
identifier = "com.acme.widget.kit"
```

Each `[[app]]` is a Mac app the project builds:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `path` | string | required | The bundle, such as `Widget.app` |
| `identifier` | string | required | The bundle ID it's signed as |
| `entitlements` | string | none | A file in the repository |
| `build` | list of strings | required | Commands that build it, in turn |
| `embed` | string | none | Where its zip goes in the tree |
| `[[app.inside]]` | array of tables | none | Parts signed before it |

`path` ends in `.app` and holds no `/`. Two apps can't share one. A build command writes the app
at `{out}`, which is `{dir}/Widget.app`. The built app's bundle ID must be `identifier`, and its
`CFBundleShortVersionString` the version, less any pre-release suffix.

An app with `embed` ships only inside the binary. press signs it once it's built, then zips it
into the worktree at the `embed` path before the binary builds. `embed` is a path in the
repository. press refuses an app with `embed` in a project with no `[binary]` to ship it inside.

Keep the `embed` path untracked and ignored by git, with an ignored local copy for your own
builds. A placeholder zip committed there is a change once press overwrites it, which stops a Go
binary's build.

Each `[[app.inside]]` is a part of the app. press signs the parts in the order listed and doesn't
sort them, so list the deepest first:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `path` | string | required | The part, inside the app |
| `identifier` | string | required | What it's signed as |
| `entitlements` | string | none | A file in the repository |

## Binary keys

`[binary]` is a command-line program, built once for each target:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `kind` | string | required | `go` or `other` |
| `identifier` | string | required | What each Mac binary is signed as |
| `targets` | list of strings | required | Systems and chips to build for |
| `build` | string | required | The one build command |
| `version` | string | required | What the binary prints |
| `version_flags` | string | `--version` | Flags that make it print that |
| `tags` | list of strings | none | A go build's tags |
| `cgo` | boolean | `false` | Build go with cgo on |

`targets` holds at least one of `darwin/arm64`, `darwin/amd64`, `linux/arm64` and `linux/amd64`,
each once. press signs and notarises only the `darwin` binaries. The build writes the binary at
`{out}`, a file named after `name`.

`version` may hold `{version}`. If a target is `darwin` on the chip of this Mac, press runs that
binary with `version_flags`. It splits the flags into words as a shell would, with nothing
expanded. The binary must print `version`, filled with the release's version.

`tags` lists exactly the build tags the binary's build info must show. `tags` and `cgo` are for
`kind = "go"` only: with `kind = "other"`, press refuses `tags`, or `cgo = true`.

## Build placeholders

press fills these in a build command, each quoted as one shell word:

| Placeholder | Filled with | In |
|---|---|---|
| `{version}` | The release's version | `build` of both |
| `{out}` | Where the build writes what it makes | `build` of both |
| `{dir}` | The folder holding `{out}` | `build` of both |
| `{temp}` | A scratch folder, emptied after each build | `build` of both |
| `{team}` | The team ID in `account.toml` | `build` of both |
| `{os}`, `{arch}` | The target, such as `darwin` and `arm64` | `[binary] build` |

press refuses any other text in braces in a build command, including a shell's `${VAR}`: write
`$VAR`. Each command runs with `sh -c` in the
worktree. [Environment](environment.md) lists the variables press sets for it.

## Package keys

`[package]` names the archives a release ships in, and the file of their sums:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `name` | string | required | The archive, ending `.tar.gz` or `.zip` |
| `checksums` | string | none | The sums file |

A project with apps or a binary needs `[package]`. `name` takes `{version}`. With `{os}` and
`{arch}` both, press makes an archive for each target, which needs a `[binary]`. Without them,
press makes one archive that holds the binary and every app that ships as itself. One archive
can't hold a binary for more than one target.

`checksums` takes `{version}`, and press uploads the file beside the archives. Without it, each
archive gets a `.sha256` file of its own, which press keeps but never uploads.

## Formula and cask

`[output.formula]` ships a Homebrew formula, and `[output.cask]` a cask. Each takes the same keys:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `token` | string | `name` | Names the file in the tap |
| `template` | string | `packaging/homebrew/<token>.rb` | The file press fills |

A token takes lower-case letters, digits and `-`, starting with a letter or digit. If `name`
holds a capital, a `.` or a `_`, such as `Widget`, give `token`.

`template` is a path in the repository. The file must be in the commit built, holding the
placeholders press fills. [Homebrew](../homebrew.md) shows one.

| Output | Needs |
|---|---|
| Formula | An archive for each target, with `darwin/arm64` and `darwin/amd64` among them |
| Cask | One archive, holding an app that isn't embedded |

So a project ships a formula or a cask, never both. Either needs `[tap]` in
[`account.toml`](account-toml.md), which says where the file lives in the tap. A workflow that
holds `tap` needs one of them.

## TestFlight keys

```toml
schema = 2
name = "Widget"
process = "ios-app"

[xcode]
project = "Widget.xcodeproj"
scheme = "Widget"

[output.testflight]
internal_only = true
```

`[xcode]` is the Xcode project press archives:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `project` | string | required | The `.xcodeproj`, in the repository |
| `scheme` | string | required | The scheme to archive |
| `platform` | string | `iOS` | `iOS`, the one platform press archives for |

`[output.testflight]` uploads the archive to TestFlight:

| Key | Type | Default | Meaning |
|---|---|---|---|
| `internal_only` | boolean | `false` | For internal testing only |

Each of `[xcode]` and `[output.testflight]` needs the other. press refuses
`[output.mac_app_store]`: the Mac App Store isn't supported yet.

## Developer ID or App Store

A project is a Developer ID project or an App Store project, never both:

| Project | Its tables |
|---|---|
| Developer ID | `[[app]]`, `[binary]`, `[package]`, `[output.formula]`, `[output.cask]` |
| App Store | `[xcode]`, `[output.testflight]` |

press refuses a file with tables from both rows. A Developer ID project needs an `[[app]]` or a
`[binary]`, and `[package]`. A GitHub release needs no table: any Developer ID project can upload
one with `github-release`.

press checks the keys and tables on this page as it reads the file. It checks the process
later, at `press check`, `press run` or a publishing block run alone, by the rules on
[`processes.toml`](processes-toml.md).

## Schema 1

A `.press.toml` with no `schema` key is schema 1, the layout press read before processes. press
still reads it, so an old tag builds again:

- It has no process: each block runs alone, and `press run` needs schema 2.
- Its tag is always `v{version}`, and it has no `bookkeeping` or `worktree_include`.
- It takes `name`, `[[app]]`, `[binary]` and `[package]`. Its `[binary]` is always a go build,
  with no `kind` or `cgo`.
- `[tap]` takes the place of an output. Its `kind` is `formula` or `cask`. press reads its `repo`
  but doesn't use it.
- Its formula or cask has no template: press updates the version and sums in the file the tap
  already holds.
- An App Store project writes `[appstore]`, which holds `project`, `scheme` and
  `internal_only`. press archives it in your checkout rather than a worktree.

To move a project to schema 2:

- Add `schema = 2` at the top.
- Add `kind = "go"` to `[binary]`, where schema 2 requires it. Its `tags` and `version_flags`
  carry over as they are.
- List `bookkeeping`, which schema 1 had no key for: the files your release tool commits between
  `prepare` and the tag. [Your release tool](../release-tool.md) says which files mint commits.
- Turn `[tap]` into `[output.formula]` or `[output.cask]`. Commit its template at
  `packaging/homebrew/<token>.rb`, because schema 2 fills a template rather than the tap's file.
- Make each `entitlements` and `embed` a path in the repository.
- List in `worktree_include` each ignored file the build reads, such as a local `.xcconfig`.
  Schema 2 builds in a fresh worktree, not in your checkout.
- Check the tap. The Python press used the `repo` of a schema 1 `[tap]`, and press no longer
  uses it. The tap is `[tap]` in `account.toml`, which serves every project on the Mac.
- Turn `[appstore]` into `[xcode]` and `[output.testflight]`.
- To use `press run`, add `process` or `[workflows]`. Without either, each block still runs
  alone.

## Related

- [Configuration](../configuration.md)
- [`processes.toml`](processes-toml.md)
- [`account.toml`](account-toml.md)
- [Homebrew: your tap updated on every release](../homebrew.md)
