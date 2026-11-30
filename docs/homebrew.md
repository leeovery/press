# Homebrew: your tap updated on every release

On every release, press fills your formula or cask with the new version and the sums GitHub serves.
Then it pushes the file to your tap. The tap needs no workflow of its own, and press needs no GitHub
token for it. You'd want this for a command-line tool or a Mac app your users install with `brew`.

## Try it

Name your tap once, in `~/.config/press/account.toml`:

```toml
schema = 2
# with [apple] and [app_store_connect],
# left out here

[tap]
url = "git@github.com:acme/homebrew-tap.git"
```

The tap repository must exist with a first commit, because press refuses an empty one.

Ship a formula from the project's `.press.toml`:

```toml
schema = 2
name = "widget"
process = "go-tool"
# with [binary] and [package], left out here

[output.formula]
```

Commit the formula's template at `packaging/homebrew/widget.rb`. Placeholders take double braces,
so Ruby's own `#{version}` passes through untouched:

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

Then check it before the tag. After the tag, the tap block runs once the GitHub release is up:

```bash
# Fill the template, and ask the tap if git
# can reach it
press check 1.4.1
# After the tag, upload the GitHub release
press github-release 1.4.1
# Show what the push would change in the tap
press tap 1.4.1 --dry-run
# Push it
press tap 1.4.1
```

The dry run prints the change as git shows it. This excerpt leaves out most of the context lines,
and shortens the sums:

```text
Would push Formula/widget.rb at 1.4.1 to the tap, git@github.com:acme/homebrew-tap.git, changing:
    diff --git a/Formula/widget.rb b/Formula/widget.rb
    …
       homepage "https://github.com/acme/widget"
    -  version "1.4.0"
    +  version "1.4.1"
    …
    -    sha256 "3b1f…"
    +    sha256 "9c07…"
    …
```

In a workflow, `publish = ["github-release", "tap"]` runs the tap block straight after the GitHub
release, so you seldom run it yourself.

## What happens

- press keeps its own clone of the tap in the cache, and never touches a checkout of yours.
- Before each push, press fetches the tap and resets the clone to the default branch.
- press writes the whole file from your template, and leaves the rest of the tap as it is.
- It commits as `Update widget formula to 1.4.1`, and pushes as this Mac's git user, with the keys git already uses.
- If the tap moved on and rejects the push, press tries again from the fresh tip, 5 tries in all, never merging or forcing.
- In a workflow, the tap takes the sums `github-release` published; run alone, it reads the sums the tag's GitHub release serves.

## Good to know

- The template needs the line `  version "{{version}}"`, two spaces in, and the line `class Widget < Formula`. A cask needs `cask "widget" do` in its place. press checks those lines, but not your Ruby.
- A pre-release, such as `1.4.1-rc.1`, doesn't change the tap, so your users stay on the latest release. If the tap holds a newer version already, press leaves that too.
- A formula takes an archive for each Mac chip, `darwin/arm64` and `darwin/amd64`. A cask takes one archive, holding the app.
- If the push fails once the GitHub release is up, `press tap 1.4.1`, run again, finishes the release.

## Reference

| Key | File | Meaning |
|---|---|---|
| `[tap] url` | `account.toml` | The git URL of the tap |
| `[tap] formula` | `account.toml` | `Formula/{token}.rb` unless given |
| `[tap] cask` | `account.toml` | `Casks/{token}.rb` unless given |
| `[output.formula]` | `.press.toml` | Ship a formula |
| `[output.cask]` | `.press.toml` | Ship a cask |
| `token` | either output | The file name: the project name unless given |
| `template` | either output | `packaging/homebrew/<token>.rb` unless given |

The template fills `{{version}}`. It fills `{{sha256}}` for a single archive, or
`{{sha256_darwin_arm64}}` and `{{sha256_darwin_amd64}}` for one a chip. Every key is on
[`account.toml`](reference/account-toml.md) and [`.press.toml`](reference/press-toml.md), and the
flags on [`press tap`](commands/tap.md).

## Related

- [Command-line tools: signed, notarised and packaged](command-line-tools.md)
- [Mac apps: every part signed, the whole app notarised](mac-apps.md)
- [Finishing a release: rerun only what failed](finishing-a-release.md)
