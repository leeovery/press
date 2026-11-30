# `press verify`: checks a build the way a user's Mac will

Run `press verify` to prove that what was built is signed as `.press.toml` says, carries the
version you gave, and opens once downloaded. A problem shows here, before the release is packaged
and kept, rather than on the Mac of someone who downloads it.

## Example

After `press staple`:

```bash
# Check what was built, as it will ship
press verify
```

```text
== press verify, Mon Nov 30 10:31:20 2026, logged to /Users/someone/Library/Logs/press/widget-1.4.0.log
Verified Widget.app
Verified widget for darwin/arm64
Verified widget for darwin/amd64
```

For a build of your own, signed with `press sign --dev dist`:

```bash
# Check the signatures only, offline
press verify --dev dist
```

```text
== press verify --dev dist, Mon Nov 30 10:40:12 2026, logged to /Users/someone/Library/Logs/press/widget-verify-20261130-104012.log
Verified widget for darwin/arm64
```

## Synopsis

```text
Usage: press verify [--dev] [<folder>]
```

| Argument or flag | Meaning |
|---|---|
| `<folder>` | Check the parts found in this folder, not what's built |
| `--dev` | No secure timestamp, ticket or Gatekeeper, for builds that never leave the Mac |

## Details

For each app that ships, press checks, in this order:

1. the signature of each part in `[[app.inside]]`, then the signature of the app;
2. the version, less any pre-release suffix, and the bundle ID;
3. the ticket that `press staple` attached;
4. a copy marked as downloaded, which [Gatekeeper](../glossary.md) must accept as notarised.

press checks the signature of each Mac binary, then how each binary was built:

| Binary | press checks |
|---|---|
| The Mac one for this chip | It runs, and prints the version |
| Any other go binary | The build settings Go stamps in it |
| Any other Mac binary | Also the chips it's built for |
| A Linux binary of kind `other` | Nothing but that it's there |

The binary for this Mac's chip has its build settings and chips checked too, before it runs.

A signature must verify, and carry the `identifier` and the entitlements `.press.toml` gives. Your
Developer ID identity must have made it, with the hardened runtime. Without `--dev`, it
must carry a secure timestamp too. A refusal lists what differs, such as `no hardened runtime`.

What `--dev` and a folder change:

| You give | press skips |
|---|---|
| Neither | Nothing |
| `--dev` | The timestamp, the ticket and Gatekeeper |
| A folder | The versions, the bundle IDs and how each binary was built |
| Both | All of these |

With a folder, press checks the parts `.press.toml` in your checkout lists, found where
[`press sign`](sign.md) finds them. It refuses a folder holding none of them, leaves the work
folder alone, and writes a log of its own. Without a folder, the run logs to the log of the
version built.

press unlocks the signing keychain to learn your identity, so it needs the same set-up as signing.
An App Store project has no `verify` block. [Commands](../commands.md) lists the exit codes.

## Related

- [`press package`](package.md): the block after `verify`, which checks each archive the same way.
- [Everyday builds: sign for your own Mac, offline](../everyday-builds.md)
- [Mac apps: every part signed, the whole app notarised](../mac-apps.md)
