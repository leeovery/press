# Mac apps: every part signed, the whole app notarised

press signs every part of your Mac app from the inside out: frameworks, helper apps and tools,
then the app. Apple notarises the whole app, press staples the ticket to it, and Gatekeeper judges
a copy marked as downloaded before anything ships. You'd want this for an app you ship outside the
App Store, as a download or a Homebrew cask.

## Try it

Name the blocks once, in `~/.config/press/processes.toml`:

```toml
schema = 2

# A Mac app: built and kept before the tag,
# published after it.
[mac-app]
prepare = [
  "build", "sign", "notarise", "staple",
  "verify", "package", "sum", "keep",
]
publish = ["github-release", "tap"]
```

Say how the app is built, and what's inside it, in `.press.toml`. press signs the parts in the
order you list them, so list the deepest first:

```toml
schema = 2
name = "widget"
process = "mac-app"

[[app]]
path = "Widget.app"
identifier = "com.acme.widget"
entitlements = "app/Widget.entitlements"
build = ["scripts/bundle {dir} {version}"]

[[app.inside]]
path = "Contents/Frameworks/WidgetCore.framework"
identifier = "com.acme.widget.core"

[[app.inside]]
path = "Contents/Resources/bin/widget"
identifier = "com.acme.widget.cli"
entitlements = "app/CLI.entitlements"

[package]
name = "Widget-{version}.zip"

[output.cask]
```

The cask's template goes at `packaging/homebrew/widget.rb`:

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

Then check it, and build the release:

```bash
# Check this Mac and the project are ready
press check 1.4.0
# Build, sign, notarise and keep 1.4.0
press run prepare 1.4.0
```

Among other lines, the run prints these:

```text
Built Widget.app
Signed Widget.app
Stapled Widget.app
Verified Widget.app
Packaged Widget-1.4.0.zip
```

## What happens

- press runs each command in `build` in turn, in a fresh worktree, and checks the app lands at `{dir}/Widget.app`.
- press refuses the app unless `CFBundleShortVersionString` is the version, less any pre-release suffix, and the bundle ID is `identifier`.
- `sign` signs the parts in the order listed, then the app, each with the hardened runtime, a secure timestamp and the entitlements it names.
- A part already signed as asked is left as it is, but if press signs a part again, it signs the app again too.
- `notarise` sends the app to Apple and waits up to about an hour, then `staple` attaches the ticket so Gatekeeper accepts the app offline.
- `verify` checks each signature, the version, the bundle ID and the ticket, then asks Gatekeeper about a copy marked as downloaded.

## Good to know

- An app with `embed = "<path>"` ships only inside your binary. press signs it once it's built, and zips it into the worktree at that path before the binary builds. Apple notarises it beside the binary, and nothing staples it.
- Keep the `embed` path untracked, and have git ignore it. Never commit a placeholder zip there: press overwrites it, and a changed tracked file stops a Go binary's build. Keep an ignored local copy for your own builds and tests.
- A tool and an app can ship in one formula. Give a `[binary]` beside the `[[app]]`, and each archive holds both. The formula then installs the app, for example with `prefix.install "Widget.app"`.
- A cask takes one archive, so the archive name holds no `{os}` or `{arch}`. The archive must hold an app that isn't embedded.
- The Mac App Store isn't supported yet: press refuses `[output.mac_app_store]`.

## Reference

| Key | Meaning |
|---|---|
| `path` | The app, such as `Widget.app` |
| `identifier` | The bundle ID it's signed as |
| `entitlements` | A file in the repository, or none |
| `build` | Your commands, with `{dir}`, `{out}`, `{version}` |
| `embed` | Where the zip of an embedded app goes |
| `[[app.inside]]` | A part: `path`, `identifier`, `entitlements` |
| `[package] name` | The archive, `.zip` or `.tar.gz` |
| `[output.cask]` | Ship a cask: `token` and `template` |

Every key, and the rest of the placeholders, are on [`.press.toml`](reference/press-toml.md).

## Related

- [Homebrew: your tap updated on every release](homebrew.md)
- [Command-line tools: signed, notarised and packaged](command-line-tools.md)
- [Signing keychain: sign with no dialog, at the desk or over SSH](signing-keychain.md)
