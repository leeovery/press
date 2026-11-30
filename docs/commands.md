# Commands

Every press command, grouped as `press help` groups them, with a page each. At the end of this
page are the facts every command shares: where the version comes from, the log, the config folder
and the exit codes.

```bash
# Every command, a line each
press help
# One command: its arguments and flags
press help run
```

## Check and run

- [`press check`](commands/check.md): checks this Mac can sign and notarise, and that a project is
  ready to release. It changes nothing.
- [`press run`](commands/run.md): runs one workflow of the project's process, its blocks in
  order, such as `press run prepare 1.4.0`.

## Developer ID blocks

The blocks of a project that ships a command-line tool or a Mac app outside the App Store, in the
order a process runs them. Each one also runs alone.

- [`press build`](commands/build.md): builds HEAD, or a ref, in a fresh worktree.
- [`press sign`](commands/sign.md): signs each part of what was built, from the inside out.
- [`press notarise`](commands/notarise.md): sends what ships to Apple, and waits for the verdict.
- [`press staple`](commands/staple.md): staples Apple's ticket to each app that ships.
- [`press verify`](commands/verify.md): checks signatures, versions, tickets and Gatekeeper.
- [`press package`](commands/package.md): makes the archives, and checks each one unpacked.
- [`press sum`](commands/sum.md): writes the SHA-256 sums of the archives.
- [`press keep`](commands/keep.md): keeps the release with its commit, and prunes old ones.
- [`press github-release`](commands/github-release.md): uploads the kept release to its GitHub
  release.
- [`press tap`](commands/tap.md): pushes the filled formula or cask to your tap.

## App Store blocks

The blocks of an iPhone app that ships to TestFlight, in order.

- [`press archive`](commands/archive.md): archives the app with Xcode in a fresh worktree, and
  exports an `.ipa`.
- [`press keep`](commands/keep.md): keeps the archive and the `.ipa` with their commit.
- [`press testflight`](commands/testflight.md): uploads the kept build to App Store Connect, for
  TestFlight.

## Version and help

- [`press version`](commands/version.md): prints the version of press, as `press --version`
  does.
- `press help [<verb>]`: prints every command, or the help of the one you name. `--help` after a
  command does the same.

## The version, from the command line

press reads the version from the command line, and from nowhere else. Your release tool's hook
passes it, as `press run prepare "$VERSION"`. A command that needs a version refuses to run
without one:

```console
$ press build
press: no version
fix: give it, as press build 1.2.3
```

A version looks like `1.4.0`, or `1.4.1-rc.1` for a pre-release. Anything else is refused, and
both refusals exit 2. The tag is the project's tag pattern filled with the version: `v1.4.0`,
unless `.press.toml` gives a `tag` of its own.

## The log each run writes

press writes each run to a log as well as to the screen. The log holds every line press says,
and every command it runs, with that command's output and exit code. A command that handles a
secret is logged by name only, with no arguments or output. The first line says where the log is:

```console
$ press run prepare 1.4.0
== press run prepare 1.4.0, Mon Nov 30 10:15:04 2026, logged to /Users/someone/Library/Logs/press/widget-1.4.0.log
```

Logs go in `~/Library/Logs/press`, unless `machine.toml` gives another folder as `logs` under
`[folders]`. Every command of one release shares the log named for the version:

| The run | Its log |
|---|---|
| Of a version | `widget-1.4.0.log` |
| `press check`, with no version | `widget-check-20261130-101504.log` |
| `sign` or `verify` of a folder | `widget-sign-20261130-101504.log` |
| `press check`, outside a project | `press-check-20261130-101504.log` |

`press check` writes its log without saying so on the screen. A block run alone on what's built,
such as `press notarise`, logs to the log of the version that's built. Each run prunes the
project's logs that are over 30 days old.

## The config folder

Every command but `press version` and `press help` reads `account.toml`, and `machine.toml` if
it's there. They live in `~/.config/press`, beside `processes.toml`. Set `PRESS_CONFIG_DIR` to
read all three from another folder:

```bash
# Read the config from another folder
PRESS_CONFIG_DIR=~/press-test press check
```

[Configuration](configuration.md) covers the four files, and
[Environment](reference/environment.md) the variables press reads.

## Exit codes

Every refusal says the problem on a `press:` line, and the way to put it right on a `fix:` line.
After a usage error, press prints the command's help too. The exit code says what kind of
failure it was:

| Code | Meaning |
|---|---|
| 0 | Done |
| 1 | It failed |
| 2 | The command line is wrong |
| 3 | A config file is missing, can't be read, or is wrong |
| 4 | Apple hasn't finished yet |
| 130 | You interrupted it |

A usage error is an unknown command, a missing or malformed version, or an argument or flag the
command doesn't take. Exit 4 means Apple didn't answer within the wait press allows, and the
`fix:` line says how to pick it up. Ctrl-C, SIGTERM and SIGHUP all interrupt a run, which stops
the commands it started.

## Related

- [Processes: your release steps, named once in config](processes.md)
- [Finishing a release: rerun only what failed](finishing-a-release.md)
- [Troubleshooting](troubleshooting.md)
