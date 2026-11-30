# `press sign`: signs every part with your Developer ID

Run `press sign` to sign what `press build` built, each part of each app before the app, with no
keychain dialog. With `--dev` and a folder, it signs your own builds between releases, offline.

## Example

After `press build 1.4.0`:

```bash
# Sign what was built
press sign
```

```text
== press sign, Mon Nov 30 10:21:40 2026, logged to /Users/someone/Library/Logs/press/widget-1.4.0.log
Signed widget for darwin/arm64
Signed widget for darwin/amd64
```

For a build of your own, in a folder of your checkout:

```bash
# Sign dist/widget for this Mac, offline
press sign --dev dist
```

```text
== press sign --dev dist, Mon Nov 30 10:38:05 2026, logged to /Users/someone/Library/Logs/press/widget-sign-20261130-103805.log
Signed widget for darwin/arm64
```

A part that's signed as `.press.toml` asks already is left as it is, and press says
`Already signed widget for darwin/arm64`. An app prints `Signed Widget.app`.

## Synopsis

```text
Usage: press sign [--dev] [<folder>]
```

| Argument or flag | Meaning |
|---|---|
| `<folder>` | Sign the parts found in this folder, not what's built |
| `--dev` | Sign with no secure timestamp, for builds that never leave the Mac |

## Details

press unlocks the [signing keychain](../signing-keychain.md), and signs with the one Developer ID
identity of your team in it. Each part gets the hardened runtime, its `identifier` and the
entitlements `.press.toml` gives it. Without `--dev`, each signature carries a secure timestamp
from Apple, so signing needs the network.

What `press sign` signs of a build:

- Each part listed in `[[app.inside]]`, in the order listed, then the app. If press signs a part
  again, it signs the app again too.
- The binary for each Mac target. A Linux binary isn't signed.
- Not an embedded app: `press build` signs it as it builds it.

Without a folder, press signs what's built in the work folder, with the `.press.toml` of the
commit built. If nothing is built, it refuses, and the `fix:` line names the command that builds
it. If press signs anything anew, it forgets any notarisation, so `press keep` refuses the build
until `press notarise` runs again. The run logs to the log of the version built.

With a folder, press signs the parts `.press.toml` in your checkout lists, as found there. The
folder is read from where you run press. An app is at its `path` inside the folder, and an
embedded app is signed there too. A binary is at `darwin_arm64/widget` there, or at `widget` for
this Mac's chip. The run leaves the work folder alone, and writes a log of its own, such as
`widget-sign-20261130-103805.log`.

press refuses a folder holding nothing to sign, and a path that isn't a folder. An App Store
project has no `sign` block, because Xcode signs as it archives. [Commands](../commands.md) lists
the exit codes.

## Related

- [`press verify`](verify.md): checks what `press sign` signed.
- [Everyday builds: sign for your own Mac, offline](../everyday-builds.md)
- [Signing keychain: sign with no dialog, at the desk or over SSH](../signing-keychain.md)
