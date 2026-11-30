# `press notarise`: gets Apple's verdict on what ships

Run `press notarise` to send what was built and signed to Apple's notary service, and wait for
the verdict. Apple must accept a release before `press keep` keeps it, and before Gatekeeper lets
a downloaded copy open.

## Example

After `press build 1.4.0` and `press sign`:

```bash
# Send it to Apple, and wait
press notarise
```

```text
== press notarise, Mon Nov 30 10:22:15 2026, logged to /Users/someone/Library/Logs/press/widget-1.4.0.log
Sending it to Apple's notary service…
Submission 11111111-2222-3333-4444-555555555555: waiting on Apple's answer…
Submission 11111111-2222-3333-4444-555555555555: Accepted
```

## Synopsis

```text
Usage: press notarise
```

`press notarise` takes no arguments and no flags. It works on what's built in the work folder.

## Details

press sends everything that ships in one submission:

- each app that ships as itself;
- each embedded app, as `press build` zipped it into the worktree;
- the binary for each Mac target.

press signs in to notarytool with your [App Store Connect key](../app-store-connect-key.md): the
key ID and issuer from `account.toml`, and the `.p8` file. It never reads a keychain profile,
so you never run `notarytool store-credentials`. If the key file isn't there, press refuses
before it sends anything.

press waits on Apple in rounds of 15 minutes, up to four. What happens next depends on Apple:

| Apple says | press |
|---|---|
| `Accepted` | Records the submission, which `press keep` needs |
| Anything else | Prints Apple's log, and exits 1 |
| Nothing, in about an hour | Exits 4 |
| Nothing, and notarytool fails early | Exits 1 |

On exit 4, the `fix:` line gives the `xcrun notarytool wait` command for that submission, with
your key. Run it to learn Apple's answer. Running `press notarise` again sends a new
submission, rather than picking up the old one.

`press sign` forgets the submission if it signs anything anew, so notarise again after it.
press refuses a project with no Mac app or binary to notarise, and an App Store project, which
App Store Connect checks once it's uploaded. A bare binary can't hold a ticket, so a tool needs
no `press staple` after this. The run logs to the log of the version built.
[Commands](../commands.md) lists the exit codes.

## Related

- [`press staple`](staple.md): attaches the ticket to each app.
- [App Store Connect key: one key to notarise and upload](../app-store-connect-key.md)
- [Mac apps: every part signed, the whole app notarised](../mac-apps.md)
