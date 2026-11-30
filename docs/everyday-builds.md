# Everyday builds: sign for your own Mac, offline

`press sign --dev` signs a build with your Developer ID, with no network, by leaving out Apple's
secure timestamp. `press verify --dev` checks the signatures the same way. Between releases, you'd
use them to run your own work on your own Mac. It's signed with the same identity and
entitlements a release has.

## Try it

In the project's checkout, build the way you always do, then sign and check what you built:

```bash
# Build with your own tools
go build -o dist/widget ./cmd/widget
# Sign it for this Mac, offline
press sign --dev dist
# Check every signature
press verify --dev dist
```

Among other lines, the two commands print:

```text
Signed widget for darwin/arm64
Verified widget for darwin/arm64
```

An app goes in the folder at the path `.press.toml` gives it, such as `dist/Widget.app`.

## What happens

- press signs with the one Developer ID identity in your [signing keychain](signing-keychain.md), the identity a release uses.
- Each part gets the hardened runtime and the entitlements `.press.toml` gives it, read from your checkout.
- press finds each app at its path in the folder. It finds the binary in a folder such as `darwin_arm64`, or at the top for this Mac's chip.
- A part already signed as `.press.toml` says is left alone, and press says `Already signed` for it.
- `press verify --dev` checks each signature as a release does, without the timestamp, the ticket and Gatekeeper.
- A binary from a plain `go build` has an ad hoc signature, which `press verify --dev` refuses. It says `not signed by` your identity, `not of team A1B2C3D4E5` and `no hardened runtime`.

## Good to know

- A dev build never becomes a release. Apple notarises nothing without a secure timestamp, and `press keep` refuses a build Apple hasn't notarised.
- Keep a dev build on your own Mac. It isn't notarised, so Gatekeeper refuses it on any Mac that downloads it.
- With no folder, `press sign --dev` and `press verify --dev` work on what `press build 1.4.0` built, and verify checks the version too. `press build` builds a clean checkout's HEAD, or a ref such as `main`, in a worktree in the cache.
- Dev signing still unlocks the signing keychain, so it needs the same set-up as a release. An App Store project has no `sign` block: Xcode signs as it archives.

## Reference

| Command | What it does |
|---|---|
| `press sign --dev [<folder>]` | Signs with no secure timestamp |
| `press verify --dev [<folder>]` | Checks signatures, with no ticket or Gatekeeper |
| `press build <version> [<ref>]` | Builds a commit in a worktree of its own |

- [`press sign`](commands/sign.md), [`press verify`](commands/verify.md) and [`press build`](commands/build.md): the arguments
- [Troubleshooting](troubleshooting.md): what each refusal means

## Related

- [Signing keychain: sign with no dialog, at the desk or over SSH](signing-keychain.md)
- [Command-line tools: signed, notarised and packaged](command-line-tools.md)
- [Mac apps: every part signed, the whole app notarised](mac-apps.md)
