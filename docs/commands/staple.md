# `press staple`: lets an app open offline

Run `press staple` once Apple has notarised the release, to attach Apple's ticket to each app.
Gatekeeper then accepts the app on a Mac with no network, without asking Apple.

## Example

After `press notarise`:

```bash
# Staple the ticket to each app that ships
press staple
```

```text
== press staple, Mon Nov 30 10:31:02 2026, logged to /Users/someone/Library/Logs/press/widget-1.4.0.log
Stapled Widget.app
```

## Synopsis

```text
Usage: press staple
```

`press staple` takes no arguments and no flags. It works on what's built in the work folder.

## Details

press staples each app that ships as itself, with `xcrun stapler staple`. Two things get no
ticket:

| Part | Why |
|---|---|
| An embedded app | What ships is its copy inside the binary, which is never stapled |
| A binary | A bare binary can't hold a ticket |

So for a command-line tool with no app, `press staple` prints nothing after the log line, and
exits 0. A process for a tool may leave the block out, which
[`processes.toml`](../reference/processes-toml.md) allows.

If Apple hasn't notarised the app, stapler finds no ticket. press then fails with exit 1,
saying stapler couldn't staple the ticket. Run [`press notarise`](notarise.md) first.
`press verify` then checks the ticket is there, before Gatekeeper judges the app.

press refuses an App Store project, which has no `staple` block. The run logs to the log of the
version built. [Commands](../commands.md) lists the exit codes.

## Related

- [`press verify`](verify.md): checks the ticket, and asks Gatekeeper.
- [Mac apps: every part signed, the whole app notarised](../mac-apps.md)
- [Command-line tools: signed, notarised and packaged](../command-line-tools.md)
