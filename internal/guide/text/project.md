# .press.toml: what a project builds and ships

.press.toml sits at the top of the project's repository, committed: press
reads it from the commit it builds. It's read strictly: an unknown key, a
missing one or a value of the wrong type is refused, with the key named.
Each example here is whole, and press accepts it as written; each picks a
process from the processes.toml in press agent process.

A project is a Developer ID project, with [[app]], [binary], [package],
[output.formula] or [output.cask]; or an App Store project, with [xcode]
and [output.testflight]. Never both.

## A Go tool, to a formula

```toml .press.toml
schema = 2
name = "widget"
process = "go-tool"
bookkeeping = ["CHANGELOG.md"]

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

- build runs once a target, with `sh -c`, in a fresh worktree; a go build
  gets GOOS, GOARCH and CGO_ENABLED. It fills {version}, {out}, {dir},
  {temp} and {team}, as an app's build does, and {os} and {arch}; any
  other braces are refused, so write $VAR, never ${VAR}.
- version is exactly what `widget --version` prints on stdout, so the
  build must stamp the version in, as -ldflags does here; version_flags
  names other flags. press runs the binary for this Mac's chip to check
  it, and refuses one that prints anything else.
- targets also take linux/arm64 and linux/amd64, shipped unsigned on the
  GitHub release. kind = "other" builds in any language; tags and cgo are
  for kind = "go" alone.
- A formula needs {os} and {arch} in the archive's name, an archive a
  target, with both darwin targets.

The template, committed at packaging/homebrew/widget.rb. press fills the
double braces, so Ruby's own #{version} passes through:

```ruby
class Widget < Formula
  desc "Widgets from the command line"
  homepage "https://github.com/acme/widget"
  version "{{version}}"

  on_arm do
    url "https://github.com/acme/widget/" \
        "releases/download/v#{version}/" \
        "widget_#{version}_darwin_arm64.tar.gz"
    sha256 "{{sha256_darwin_arm64}}"
  end
  on_intel do
    url "https://github.com/acme/widget/" \
        "releases/download/v#{version}/" \
        "widget_#{version}_darwin_amd64.tar.gz"
    sha256 "{{sha256_darwin_amd64}}"
  end

  def install
    bin.install "widget"
  end
end
```

The template needs the line `  version "{{version}}"`, two spaces in, and
`class Widget < Formula`, or for a cask `cask "widget" do`. It fills
{{version}}, and {{sha256}} for one archive or {{sha256_<os>_<arch>}} for
an archive a target; each Mac archive's sum must be used. `token` under
the output names the tap's file, the project's name unless given, and
`template` the file, packaging/homebrew/<token>.rb unless given.

## A Mac app, as a cask

```toml .press.toml
schema = 2
name = "widget"
process = "mac-app"
bookkeeping = ["CHANGELOG.md"]

[[app]]
path = "Widget.app"
identifier = "com.acme.widget"
entitlements = "app/Widget.entitlements"
build = ["scripts/bundle {dir} {version}"]

[[app.inside]]
path = "Contents/Frameworks/WidgetCore.framework"
identifier = "com.acme.widget.core"

[package]
name = "Widget-{version}.zip"

[output.cask]
```

- build is a list of commands, run in turn; the app must land at {out},
  {dir}/Widget.app, its CFBundleShortVersionString the version, less any
  pre-release suffix, and its bundle ID identifier.
- [[app.inside]] are the parts signed before the app, in the order
  listed: press doesn't sort them, so list the deepest first. entitlements
  is a file in the repository.
- A cask takes one archive, holding an app that isn't embedded: no {os} or
  {arch} in its name. Without checksums, each archive gets a .sha256 of its
  own, kept and never uploaded.

The cask's template, at packaging/homebrew/widget.rb:

```ruby
cask "widget" do
  version "{{version}}"
  sha256 "{{sha256}}"

  url "https://github.com/acme/widget/" \
      "releases/download/v#{version}/" \
      "Widget-#{version}.zip"
  name "Widget"
  homepage "https://github.com/acme/widget"

  app "Widget.app"
end
```

## A tool with an embedded app

An app with `embed` ships only inside the binary, as a Go tool embeds a
helper app. press builds and signs the app first, zips it into the
worktree at the embed path, then builds the binary; Apple notarises it
beside the binaries, and nothing staples it.

```toml .press.toml
schema = 2
name = "widget"
process = "go-tool"

[[app]]
path = "WidgetHelper.app"
identifier = "com.acme.widget.helper"
build = ["scripts/helper-app {dir} {version}"]
embed = "internal/helper/WidgetHelper.app.zip"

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

Keep the embed path untracked, and have git ignore it: the zip appears
there during the build, and a go binary built beside a change git sees is
refused. Never commit a placeholder zip there, as overwriting a tracked
file is a change too; keep a local copy, ignored, for your own go build
and go test. The formula's template is the Go tool's.

An app without embed beside a [binary] ships as itself in each archive
instead; the formula installs it only if its template says so, as with
`prefix.install "Widget.app"`.

## An iPhone app, to TestFlight

```toml .press.toml
schema = 2
name = "Widget"
process = "ios-app"

[xcode]
project = "Widget.xcodeproj"
scheme = "Widget"

[output.testflight]
internal_only = true

[[bookkeeping]]
path = "Widget.xcodeproj/project.pbxproj"
line = "MARKETING_VERSION = {version}"
```

- archive builds the Release configuration in a fresh worktree, with
  MARKETING_VERSION set to the version less any pre-release suffix, and
  the build number the minute it began in UTC. Xcode signs with the Apple
  Development identity and the App Store Connect key.
- The project's DEVELOPMENT_TEAM must be account.toml's apple.team.
- The person creates the app's record in App Store Connect, under its
  bundle ID, before the first release: press creates no app.
  press submits nothing for review, and sets no tester groups.
- internal_only marks the build for internal testing only.
- [xcode] and [output.testflight] each need the other. No [package] or
  tap: an App Store project needs no GitHub release.

## Tag, bookkeeping and worktree files

```toml .press.toml
schema = 2
name = "widget"
process = "mac-app"
tag = "release/v{version}"
worktree_include = ["Config/Local.xcconfig"]
bookkeeping = [
  "CHANGELOG.md",
  ".mint.toml",
  { path = "app.yml", line = "version: {version}" },
]

[[app]]
path = "Widget.app"
identifier = "com.acme.widget"
build = ["scripts/bundle {dir} {version}"]

[package]
name = "Widget-{version}.zip"

[output.cask]
```

- tag is the tag pattern, `v{version}` unless given: {version} once, and
  letters, digits, `.`, `_`, `/` and `-` beside it. The release tool must
  tag the same way.
- bookkeeping lists what the release tool changes between prepare and the
  tag: a path whole, file or folder, or `{ path, line }`, a file that may
  change only on the lines the pattern matches, and only to the version.
  A line pattern holds {version} once with text beside it, and the file
  holds a version there at the commit built. .press.toml can't be listed.
- worktree_include lists files git ignores that the build needs, such as
  a local settings file, copied from the checkout into the worktree. Each
  must be in the checkout, untracked and ignored.
- name names the cache folder and the logs, and the binary: letters,
  digits, `.`, `_` and `-`, starting with a letter or digit. A token, which
  names the tap's file, is lower-case letters, digits and `-`: give
  `token` if name isn't one. A formula's token starts with a letter, with
  no dash last and no two together, as Homebrew's class for it must.

## Schema 1 to schema 2

A .press.toml with no schema is schema 1, the old layout: no process, its
blocks run alone, its tag always v{version}, and press run refuses it.
press still reads it, so an old tag builds again. This one:

```toml .press.toml
name = "widget"

[binary]
identifier = "com.acme.widget"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -ldflags "-X main.version={version}" -o {out} ./cmd/widget'
version = "{version}"

[package]
name = "widget_{version}_{os}_{arch}.tar.gz"
checksums = "widget_{version}_checksums.txt"

[tap]
kind = "formula"
```

becomes:

```toml .press.toml
schema = 2
name = "widget"
process = "go-tool"

[binary]
kind = "go"
identifier = "com.acme.widget"
targets = ["darwin/arm64", "darwin/amd64"]
build = 'go build -ldflags "-X main.version={version}" -o {out} ./cmd/widget'
version = "{version}"

[package]
name = "widget_{version}_{os}_{arch}.tar.gz"
checksums = "widget_{version}_checksums.txt"

[output.formula]
```

- Add `schema = 2`, and `kind = "go"` to [binary]. Its tags and
  version_flags carry over as they are.
- List bookkeeping, which schema 1 had no key for: the files the release
  tool commits between prepare and the tag. press agent release says
  which, for mint .mint.toml among them.
- Turn [tap] into [output.formula] or [output.cask], and commit the tap's
  current file, its version and sums made placeholders, as the template
  at packaging/homebrew/<token>.rb: schema 1 patched the tap's file, and
  schema 2 fills a template.
- Make each entitlements and embed a path in the repository.
- Schema 2 builds in a fresh worktree, not the checkout: list each file
  git ignores that the build reads, as a local .xcconfig, under
  worktree_include.
- Schema 1's `repo` under [tap] named the tap the Python press used;
  press no longer uses it: the tap is account.toml's [tap], which serves
  every project on the Mac. If this project's tap is another, ask the
  person before you change account.toml.
- Turn [appstore], with project, scheme and internal_only, into [xcode]
  and [output.testflight].
- Add process, or [workflows], for press run, and the hooks of press
  agent release in place of press prepare and press upload.

Every key, and the template, in depth:
https://github.com/leeovery/press/blob/main/docs/reference/press-toml.md
https://github.com/leeovery/press/blob/main/docs/homebrew.md
