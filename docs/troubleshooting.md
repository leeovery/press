# Troubleshooting: what each refusal means, and its fix

When press stops, it says what's wrong on one line, and how to put it right on the next. These
pages explain the refusals you're most likely to meet, grouped by area, with the cause and the fix
for each. Search a page for the words press printed.

## Reading a refusal

```text
press: the checkout has changes
fix: press builds HEAD, so commit or remove them, or have git ignore them
```

- The `press:` line says what went wrong, in press's words for what it was doing.
- The `fix:` line, if there is one, says what to do next. It often names the exact command.
- A usage error is followed by the help for the command, so you can see what it takes.

press prints the full path of each file it names. The troubleshooting pages shorten your home
folder to `~`, and some paths to `…`. The command pages show paths as press prints them.

## The run's log

Every run but `press agent`, `press version` and `press help` writes what it said to a log. The log also holds
each command press ran, with its output. Every such command names the log as it starts, except `press check`, which
writes one without saying so:

```text
== press run prepare 1.4.0, Mon Nov 30 14:32:05 2026, logged to ~/Library/Logs/press/widget-1.4.0.log
```

A release keeps one log a version, which every command for that version adds to. Other runs get
a log of their own, named after the project, the command and the time it began. press removes a
log after 30 days. A refusal that comes before press has read its config, such as a config error,
reaches the screen only.

## Exit codes

| Code | Meaning | What to do |
|---|---|---|
| 0 | Done | Nothing |
| 1 | It failed | Fix what the `press:` line says, and run again |
| 2 | The command line is wrong | Check the help printed after the refusal |
| 3 | A config file is wrong | Fix the file the message names |
| 4 | Apple hasn't finished | Run what the `fix:` line says: `notarytool wait` for notarising, the same command again for TestFlight |
| 130 | You interrupted it | Run it again |

A release tool hook can read the code to tell a slow Apple, 4, from a real failure. The full table
is on [Commands](commands.md).

## The areas

| Page | What it covers |
|---|---|
| [Signing keychain](troubleshooting/signing.md) | Unlocking the keychain, the search list, identities, codesign dialogs |
| [Notarising](troubleshooting/notarising.md) | The App Store Connect key, Apple refusing or slow, Gatekeeper |
| [Config](troubleshooting/config.md) | The four config files, processes, workflows and the order rules |
| [The build](troubleshooting/build.md) | The checkout, the tag, the worktree, and the checks on what's built |
| [GitHub releases](troubleshooting/github-releases.md) | The `origin` remote, the release, and files already uploaded |
| [The tap](troubleshooting/tap.md) | Templates, reaching the tap with git, pushes that don't land |
| [TestFlight](troubleshooting/testflight.md) | Xcode archives, cloud signing, App Store Connect uploads |

If a release stopped partway, [Finishing a release](finishing-a-release.md) says which command
picks it up.

## Related

- [Finishing a release: rerun only what failed](finishing-a-release.md)
- [Commands](commands.md)
- [Configuration](configuration.md)
