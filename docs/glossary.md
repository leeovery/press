# Glossary

Each term press uses, in the one sense the docs use it. The terms are in alphabetical order.

**`account.toml`**: The config file of facts about your Apple and GitHub accounts: the team ID, the
App Store Connect key and the tap. It's the same on every Mac, and every command but `press version`
and `press help` needs it.

**App**: A Mac app that a project builds, written as an `[[app]]` table in `.press.toml`, for
example `Widget.app`. An app that ships inside a binary, rather than as itself, is an embedded app.

**App Store Connect key**: The team key press uses to notarise, archive and upload to TestFlight.
`account.toml` names the key ID and issuer, and press reads the `.p8` file from
`~/.appstoreconnect/private_keys` unless you give another path.

**App Store project**: A project that Xcode archives for App Store Connect, written with an
`[xcode]` table. Its blocks are `archive`, `keep` and `testflight`.

**Binary**: A command-line program that a project builds for each of its targets, written as a
`[binary]` table, for example `widget` for `darwin/arm64`. Its kind is `go` or `other`.

**Block**: One step of a release, and a press command of the same name, such as `sign` or `tap`.
press has twelve: `build`, `sign`, `notarise`, `staple`, `verify`, `package`, `sum`, `keep`,
`archive`, `github-release`, `tap` and `testflight`. Each block also runs alone, and a workflow runs
several in order.

**Bookkeeping**: The files your release tool may change between the build and the tag, such as
`CHANGELOG.md`, listed in `.press.toml`. An entry is a whole path, or a path with a line pattern. A
line pattern lets only that line change, and only to the version.

**Build workflow**: The one workflow of a process that builds and keeps the release. It runs before
the tag, so it checks what the whole process needs, publishing included. press runs it again if a
publishing block needs to build a tag afresh.

**Cache**: The folder press keeps each work folder, each kept release and each tap clone in,
`~/Library/Caches/press` unless `machine.toml` names another.

**Cask**: A Homebrew file that installs a Mac app, written as `[output.cask]`. press fills it from a
template in your repository and pushes it to the tap.

**Config folder**: The folder that holds `account.toml`, `machine.toml` and `processes.toml`:
`~/.config/press`, or the folder `PRESS_CONFIG_DIR` names.

**Developer ID**: The kind of Apple certificate that signs Mac software you ship outside the App
Store. Its identity reads, for example, `Developer ID Application: Acme Ltd (A1B2C3D4E5)`.

**Developer ID project**: A project that press builds, signs with a Developer ID, notarises and
packages: one with apps or a binary. Its blocks run from `build` to `tap`.

**Dev signing**: Signing with `press sign --dev`, which leaves out Apple's secure timestamp, so it
works offline. It's for builds that never leave your Mac, and `press verify --dev` checks them.

**Dry run**: A run with `--dry-run`, which says what each publishing block would send and sends
nothing. Only a publishing block, or a workflow of nothing else, takes it.

**Fit**: A kept release fits a tag if it's whole and was built from a commit the tag comes after.
The tag must also change nothing since that commit beyond the bookkeeping. If it doesn't fit, press
builds the tag again before it publishes.

**Formula**: A Homebrew file that installs a command-line tool, written as `[output.formula]`. press
fills it from a template in your repository and pushes it to the tap.

**Gatekeeper**: The macOS check that decides whether downloaded software may open. `press verify`
asks Gatekeeper about a copy marked as downloaded, the way a browser marks a file.

**Kept release**: What `press keep` stores once a release is built and checked: what ships, and the
commit it came from. It stays in the cache for 30 days, and publishing blocks send it.

**`machine.toml`**: The config file of what can differ between Macs: the signing keychain, how to
unlock it, and the cache and logs folders. It's optional, and every key has a default.

**Notarise**: Send what ships to Apple, which scans it and returns a verdict. `press notarise` sends
it with the App Store Connect key and waits.

**Output**: Where a project ships, written under `[output]` in `.press.toml`: a `formula`, a `cask`
or `testflight`. A GitHub release needs no output: any Developer ID project can upload one with
`github-release`.

**Package**: The archives a release ships in, and the file of their sums, named by `[package]`.
`press package` makes them and checks each one unpacked.

**Process**: A named set of workflows, written once in `processes.toml` and picked by any project
with a line such as `process = "go-tool"`. A project can write its own `[workflows]` instead.

**`processes.toml`**: The config file of named processes, in the config folder. It's optional, and
only a project that names a process needs it.

**`press check`**: The command that checks this Mac can sign and notarise. In a project, it also
checks that the config, the checkout and the process are ready. It changes nothing.

**`press run`**: The command that runs one workflow, its blocks in order: `press run <workflow>
<version>`. It needs a schema 2 `.press.toml` with a process.

**Publishing block**: A block that sends the release off your Mac: `github-release`, `tap` or
`testflight`. It runs after the tag, never in a workflow that builds.

**`.press.toml`**: The project's config file, at the top of its repository. It says what press
builds and ships, and which process the project takes.

**Release tool**: The tool you already use to bump the version, commit and tag. Its hooks call
`press run prepare` before the tag and `press run publish` after it.

**Schema**: The version of a config file's layout, given as `schema = 2` at its top. A schema 1
`.press.toml` still releases, with its blocks run alone, but has no process.

**Signing keychain**: A keychain apart from your login keychain that holds your signing identities,
unlocked by press with a password, so signing asks nothing. It's
`~/Library/Keychains/signing.keychain-db` unless `machine.toml` names another.

**Staple**: Attach Apple's notarisation ticket to an app, so Gatekeeper accepts it offline. `press
staple` staples each app that ships as itself.

**Tag**: The git tag your release tool makes for a release, such as `v1.4.0`. press fills the tag
pattern with the version to find it.

**Tag pattern**: How a project names its tags, written as `tag` in `.press.toml` with `{version}`
once, for example `release/v{version}`. It's `v{version}` if the project names none.

**Tap**: Your Homebrew tap, the git repository a formula or cask lives in, named by `[tap] url` in
`account.toml`. press pushes to it from a clone in the cache, as your own git user.

**Version**: The release's version, such as `1.4.0` or `1.4.1-rc.1`, given on the command line.
press reads it from nowhere else, and a command that needs one refuses to run without it.

**Work folder**: The folder in the cache where a project's runs build, one run at a time. If a
workflow fails once its build has begun, press removes what that run built.

**Workflow**: A named, ordered list of blocks in a process, such as `publish = ["github-release",
"tap"]`. `press run publish 1.4.0` runs it.

**Worktree**: A fresh git checkout of the one commit whose config press read, made in the work
folder. A build runs there, never in your own checkout.
