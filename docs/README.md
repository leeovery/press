# press docs

Every page, grouped by what you came to do. New to press? Start with [First release](first-release.md).

## Get started

- [The README](../README.md): what press ships, how to install it, and the commands of a release.
- [First release](first-release.md): how to set up a Mac and a project, and ship a first release.
- [Processes](processes.md): how to name your release steps once, and have each project pick them.
- [Your release tool](release-tool.md): which two hooks your release tool needs, and where they go.
- [`press agent`](commands/agent.md): what an agent runs to set press up, or change a release, for
  you.

## Features

Releasing:

- [Before the tag](before-the-tag.md): what press builds and checks before your release tool tags.
- [Finishing a release](finishing-a-release.md): what to run when a release stops partway.
- [Command-line tools](command-line-tools.md): how a tool is built for each chip, signed, notarised
  and packaged.
- [Mac apps](mac-apps.md): how each part of an app is signed, and the whole app notarised and
  stapled.
- [Homebrew](homebrew.md): how press fills your formula or cask and pushes it to your tap.
- [TestFlight](testflight.md): how an iPhone app is archived before the tag and uploaded after it.

Setting up a Mac:

- [Signing keychain](signing-keychain.md): how to sign with no dialog, at your desk or over SSH.
- [App Store Connect key](app-store-connect-key.md): which key press needs to notarise and upload,
  and where it goes.
- [Everyday builds](everyday-builds.md): how to sign your own builds between releases, offline.

## Look things up

- [Commands](commands.md): every command and flag, a page each.
- [Configuration](configuration.md): the four config files, and where each lives.
- [`.press.toml`](reference/press-toml.md): every key of the project file.
- [`account.toml`](reference/account-toml.md): your team, the App Store Connect key and the tap.
- [`machine.toml`](reference/machine-toml.md): how this Mac signs, and where it keeps releases.
- [`processes.toml`](reference/processes-toml.md): named processes, and the order rules.
- [Environment](reference/environment.md): the variables press reads, and the hooks.
- [Troubleshooting](troubleshooting.md): what each refusal means, and how to fix it.
- [Glossary](glossary.md): each term, in the one sense these pages use it.

## Design, for contributors

- [CONTRIBUTING](../CONTRIBUTING.md): the gates, the tests, the smoke test and how a release is
  cut.
- [Design](design/design.md): the decisions press is built on, and why.
- [Phase 2 plan](design/phase-2-plan.md): the build plan for the Go press, slice by slice.
