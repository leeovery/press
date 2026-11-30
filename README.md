<div align="center">

# press

**Sign, notarise and ship Mac and iOS releases.**

press builds, signs and checks each release before you tag it, then ships it.

Each step is a command of its own: build, sign, notarise, staple, verify, package, keep, then github-release, tap or testflight. A process names which steps run, in order, once in your config, and each project picks one. Your release tool calls `press run prepare` before its tag and `press run publish` after it, so no project needs a release script of its own.

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.27+-00ADD8.svg)](https://go.dev)
[![Platform: macOS](https://img.shields.io/badge/platform-macOS-lightgrey.svg)](docs/README.md)

[Docs](docs/README.md) · [First release](docs/first-release.md) · [Processes](docs/processes.md) · [Commands](docs/commands.md) · [Configuration](docs/configuration.md) · [Troubleshooting](docs/troubleshooting.md)

</div>

---

## Why press?

Shipping Mac software outside the App Store takes ten or so steps a release, from the build to the
Homebrew tap. Most projects keep a script of their own for them. A step that fails after the tag
then leaves the release half shipped.

- **Problems surface before the tag.** press builds, signs, notarises and keeps the release before
  your release tool tags, so a build Apple refuses leaves nothing public.
  [Before the tag](docs/before-the-tag.md)
- **One process for every project.** Name the blocks once in `processes.toml`, and each project
  picks them with a line such as `process = "go-tool"`. [Processes](docs/processes.md)
- **Every part signed, the app notarised.** press signs each part inside your app before the app.
  Then Apple notarises the whole app, and Gatekeeper judges a downloaded copy before it ships.
  [Mac apps](docs/mac-apps.md)
- **Your tap updates without a workflow.** press pushes the filled formula or cask straight to the
  tap as your own git user, with no GitHub token. [Homebrew](docs/homebrew.md)
- **Rerun only what failed.** If the tap push fails after the upload, `press tap 1.4.0` finishes
  the release, and no published file is ever replaced.
  [Finishing a release](docs/finishing-a-release.md)
- **Signing never waits on a dialog.** press unlocks a keychain of its own, so codesign signs the
  same at your desk, over SSH or from a hook. [Signing keychain](docs/signing-keychain.md)

Also: [Command-line tools](docs/command-line-tools.md) · [TestFlight](docs/testflight.md) · [Your release tool](docs/release-tool.md) · [Everyday builds](docs/everyday-builds.md) · [App Store Connect key](docs/app-store-connect-key.md)

## What it ships

| You build | press ships |
|---|---|
| A command-line tool | A GitHub release and a Homebrew formula |
| A Mac app | A GitHub release and a Homebrew cask |
| A tool with an app inside | A GitHub release and one formula for both |
| An iPhone app | A build on TestFlight, in App Store Connect |

press submits nothing for review: you submit by hand in App Store Connect. The Mac App Store isn't
supported yet. A tool may also build for Linux, and those builds ship on the GitHub release,
unsigned.

## Install

You need macOS, Xcode or its command-line tools, `gh` signed in to GitHub, and a membership of the
Apple Developer Program.

```bash
brew install leeovery/tools/press
```

To remove it, run `brew uninstall press`. Your config in `~/.config/press` stays, and so do the
kept releases in `~/Library/Caches/press`.

## Quick start

```bash
# Check this Mac can sign and notarise
press check
# In a project, check the release of 1.4.0
press check 1.4.0
# Build, sign, notarise and keep it
press run prepare 1.4.0
# After your release tool tags, ship it
press run publish 1.4.0
```

`press check` changes nothing: it proves the signing keychain opens and Apple accepts your key.
[First release](docs/first-release.md) walks through the set-up, from the keychain to the tap.

## Questions you may have

- **Does it need CI?** No. press runs on your own Mac, where the signing keychain lives, from your
  release tool. [Signing keychain](docs/signing-keychain.md)
- **Does it replace my release tool?** No. Your tool still bumps the version, tags and makes the
  GitHub release, and press runs from two of its hooks. [Your release tool](docs/release-tool.md)
- **What if a step fails after the tag?** Run the publishing workflow again, or only the block that
  failed. It uploads only what the GitHub release lacks. [Finishing a release](docs/finishing-a-release.md)
- **Does it ship to the Mac App Store?** Not yet, and press refuses `[output.mac_app_store]`.
  iPhone apps go to TestFlight. [TestFlight](docs/testflight.md)
- **Can I change the steps?** Yes. A process is your own config. You pick the blocks, and one
  project may write its own `[workflows]`. [Processes](docs/processes.md)

## Where next

- [The docs](docs/README.md): every page, by task.
- [Commands](docs/commands.md): every command and flag.
- [Configuration](docs/configuration.md): the four config files and every key.
- [Troubleshooting](docs/troubleshooting.md): what each refusal means, and its fix.

Working on press itself? Start with [CONTRIBUTING](CONTRIBUTING.md).

## License

MIT
