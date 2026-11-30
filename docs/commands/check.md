# `press check`: proves a release can run, before it starts

Run `press check` to learn whether this Mac can sign and notarise, and whether a project is
ready to release. It changes nothing, so your release tool can call it
before anything else.

## Example

In a command-line tool's checkout, before the tag:

```bash
# Check this Mac, and the release of 1.4.0
press check 1.4.0
```

```text
the Mac
  signing keychain  opens, first on the search list
  Developer ID      Acme Ltd (A1B2C3D4E5)
  codesign          signs with it, asking nothing
  notarytool        signs in with App Store Connect key ABC123DEFG
widget
  config            schema 2 from HEAD, 1a2b3c4: widget for darwin/arm64, darwin/amd64; formula
  process           go-tool, from ~/.config/press/processes.toml
    prepare         build, sign, notarise, staple, verify, package, sum, keep
    publish         github-release, tap
  tag               v1.4.0
  bookkeeping       CHANGELOG.md
  checkout          clean at 1a2b3c4, but for the bookkeeping; v1.4.0 is free
  github            acme/widget, from origin
  tap               git@github.com:acme/homebrew-tap.git, Formula/widget.rb from packaging/homebrew/widget.rb
```

It stops at the first problem. The `press:` line says what's wrong, and the `fix:` line how to put
it right.

## Synopsis

```text
Usage: press check [<version>]
```

| Argument | Meaning |
|---|---|
| `<version>` | The release to check, such as `1.4.0`. Optional |

`press check` takes no flags.

## What each line says

Under `the Mac`:

| Line | What press proved |
|---|---|
| `signing keychain` | The keychain unlocks, and is first on the search list |
| `Developer ID` | The keychain holds one Developer ID identity, of your team |
| `codesign` | A trial signing with it asks nothing |
| `notarytool` | Apple accepts your App Store Connect key |

Under the project name:

| Line | What press proved |
|---|---|
| `config` | `.press.toml` at HEAD reads, and what it builds and ships |
| `process` | The process, where it came from, and each workflow |
| `tag` | The tag the version takes |
| `bookkeeping` | The files your release tool may change |
| `checkout` | HEAD has no other changes, and the tag isn't made yet |
| `worktree files` | Each file in `worktree_include` can be copied in |
| `github` | `origin` names the GitHub repository |
| `tap` | The tap answers, and your template fills |

press also checks that each tool the blocks run is on your `PATH`. For a go build, it refuses
`GOFLAGS`, or another setting a release builds without, if `go env -w` set it. Neither check
prints a line unless it fails.

## Details

press checks only what the process runs. A process with no `tap` block gets no `tap` line, and
one with no `notarise` block gets no `notarytool` line. For a pre-release, such as `1.4.1-rc.1`,
the `tap` line says the tap isn't told of it.

| Where you run it | What press checks |
|---|---|
| Outside a project | The Mac, as a Developer ID release needs it |
| In an App Store project | Xcode, the App Store key and the app in App Store Connect |
| A schema 1 project | Its blocks, but not the tap |
| A schema 2 project with no process | The config and the checkout |

The process must keep the order rules on [`processes.toml`](../reference/processes-toml.md). If
it doesn't, `press check` refuses it as a config error, as `press run` would.

Run it before the tag. Once `v1.4.0` is made, `press check 1.4.0` in a Developer ID project
refuses the checkout, because HEAD is no longer what's to be tagged.

`press check` writes a log, but doesn't say so on the screen. With a version, it's the log of
that release. [Commands](../commands.md) lists the logs. The exit code says how the check went:

| Code | Meaning |
|---|---|
| 0 | Every check passed |
| 1 | A check failed |
| 2 | The version is malformed |
| 3 | A config file, or the process, is wrong |

## Related

- [Before the tag: problems found while they're cheap](../before-the-tag.md)
- [Signing keychain: sign with no dialog, at the desk or over SSH](../signing-keychain.md)
- [App Store Connect key: one key to notarise and upload](../app-store-connect-key.md)
