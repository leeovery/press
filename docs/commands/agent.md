# `press agent`: everything an agent needs to work with press

Run `press agent`, or have your agent run it, before an agent sets press up on a Mac or changes a
release. It prints the config press reads on this Mac, then a guide written for an agent. The
guide says how press works, which rules an agent keeps, and what to check after each change.

## Example

```bash
# Print the facts, then the guide
press agent
# Print one topic, found by its first letters
press agent fail
```

In the checkout of a command-line tool, the facts come first:

```text
press agent: how an agent sets up and changes a release through press

This Mac
  press             0.2.0
  config folder     ~/.config/press, the default
  account.toml      schema 2: team A1B2C3D4E5, App Store Connect key ABC123DEFG,
                    tap git@github.com:acme/homebrew-tap.git
  key file          ~/.appstoreconnect/private_keys/AuthKey_ABC123DEFG.p8, there
  machine.toml      schema 2
  keychain          ~/Library/Keychains/signing.keychain-db, there
  password          the variable APPLE_SIGNING_PASSWORD, else the file
                    ~/.config/press/signing.zsh, there
  logs              ~/Library/Logs/press
  processes.toml    schema 2
    go-tool
      prepare       build, sign, notarise, staple, verify, package, sum, keep
      publish       github-release, tap

This project
  name              widget
  config            schema 2 from HEAD, 1a2b3c4: widget for darwin/arm64,
                    darwin/amd64; formula
  route             Developer ID
  process           go-tool, from ~/.config/press/processes.toml
    prepare         build, sign, notarise, staple, verify, package, sum, keep
    publish         github-release, tap
  order rules       kept
  tag               v{version}
  bookkeeping       CHANGELOG.md
  outputs           formula widget, from packaging/homebrew/widget.rb
```

The guide follows the facts, and ends with the list of topics.

## Synopsis

```text
Usage: press agent [<topic>]
```

| Argument | Meaning |
|---|---|
| `<topic>` | One topic, or the start of its name. Optional |

`press agent` takes no flags.

## Details

With a topic, `press agent` prints only that topic, and no facts:

| Topic | What it covers |
|---|---|
| `setup` | The App Store Connect key, `account.toml` and the signing keychain |
| `project` | `.press.toml` for each kind of project, and the formula or cask template |
| `process` | `processes.toml`, `[workflows]` and the order rules |
| `release` | The hooks, `prepare` and `publish`, and pre-releases |
| `failures` | Exit codes, logs, waits on Apple, and what to run again |

Without a topic, press reads the config and changes nothing:

- It writes no log, runs no `security` command, and never reads the keychain password or the key
  file. For the password, it names only the variable.
- A file press refuses shows the refusal and its `fix:` line, and the other facts still print.
- In a project, press reads `.press.toml` from HEAD, as `press check` does. It then checks the
  process against the order rules.
- It needs no config, so it runs on a Mac that press isn't set up on yet.

Each config example in the guide is a whole file. A test proves that press accepts each one as
written, and that each formula or cask template fills. The guide ships inside press, so it
describes the press you have installed.

If you give a topic that matches no name, or matches more than one, `press agent` exits 2. The
`fix:` line then lists the topics. Otherwise `press agent` exits 0, even when the facts show a
refusal.

## Related

- [`press check`](check.md) checks this Mac and the project, as the guide asks after each change.
- [Configuration](../configuration.md)
- [First release: set up a project and ship it](../first-release.md)
