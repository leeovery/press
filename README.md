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

press is for Mac software you ship outside the App Store, on GitHub releases and Homebrew, and
for iPhone builds you send to TestFlight. It runs on your own Mac, not on CI. Without it, each
project keeps a release script of its own, and a step that fails after the tag leaves the release
half shipped.

- **Release steps, named once.** Name a process once in `processes.toml`, and each project picks
  one with a line such as `process = "go-tool"`. [Processes](docs/processes.md)
- **Problems surface before the tag.** press builds, signs, notarises and keeps the release before
  your release tool tags, so a build Apple refuses leaves nothing public.
  [Before the tag](docs/before-the-tag.md)
- **Every part signed, the app notarised.** press signs each part inside your app before the app
  itself, then Apple notarises the whole app and Gatekeeper judges a downloaded copy.
  [Mac apps](docs/mac-apps.md)
- **Your tap updates without a workflow.** press pushes the filled formula or cask straight to the
  tap as your own git user, with no GitHub token. [Homebrew](docs/homebrew.md)
- **Rerun only what failed.** If the tap push fails after the upload, `press tap 1.4.0` finishes
  the release, and no published file is ever replaced.
  [Finishing a release](docs/finishing-a-release.md)
- **Signing never waits on a dialog.** press unlocks a signing keychain kept apart from your login
  keychain, so codesign signs the same at your desk, over SSH or from a hook.
  [Signing keychain](docs/signing-keychain.md)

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

You need:

- macOS;
- Xcode's command-line tools, or Xcode itself for an iPhone app;
- Go, for a Go tool;
- `gh`, signed in to GitHub;
- an Apple Developer Program membership and an App Store Connect key.

```bash
brew install leeovery/tools/press
```

To remove it, run `brew uninstall press`. Your config in `~/.config/press` stays, and so do the
kept releases in `~/Library/Caches/press` and the logs in `~/Library/Logs/press`.

## Quick start

Once [First release](docs/first-release.md) has set up the signing keychain, `account.toml` and the
project, these check and ship a release:

```bash
# Check this Mac can sign and notarise
press check
# In the project, check the release of 1.4.0
press check 1.4.0
# Build, sign, notarise and keep it
press run prepare 1.4.0
# After your release tool tags, ship it
press run publish 1.4.0
```

`press check` changes nothing: it proves the signing keychain opens and your App Store Connect key
signs in. Outside a project, it checks Developer ID signing, so skip it there on a Mac that
ships only iPhone apps.

## Questions you may have

- **Does it need CI?** No. press runs on your own Mac, where the signing keychain lives, from your
  release tool. [Signing keychain](docs/signing-keychain.md)
- **Does it replace my release tool?** No. Your tool still bumps the version, tags and makes the
  GitHub release, and press runs from two of its hooks. [Your release tool](docs/release-tool.md)
- **What if a step fails after the tag?** Run the publishing workflow again, or only the block that
  failed. Either way, press uploads only the files the GitHub release doesn't list yet.
  [Finishing a release](docs/finishing-a-release.md)
- **Can I try it without publishing?** Yes. After the tag, `press run publish 1.4.0 --dry-run`
  says what each publishing block would send, and sends nothing. [`press run`](docs/commands/run.md)
- **Can I change the steps?** Yes. A process is your own config. You pick the blocks, and one
  project may write its own `[workflows]`. [Processes](docs/processes.md)
- **Can an agent set press up for me?** Yes. Point your agent at press, and it runs `press agent`.
  That prints the config press reads on this Mac, then a guide to setting up and changing a
  release. The guide says which steps only you can take, such as exporting your identity.
  [`press agent`](docs/commands/agent.md)

## Where next

- [The docs](docs/README.md): every page, by task.
- [Commands](docs/commands.md): every command and flag.
- [Configuration](docs/configuration.md): the four config files and every key.
- [Troubleshooting](docs/troubleshooting.md): what each refusal means, and its fix.

Working on press itself? Start with [CONTRIBUTING](CONTRIBUTING.md).

## License

MIT
