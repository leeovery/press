# First release: set up a project and ship it

This page takes you from press installed to a first release of a command-line tool, `widget`, on
GitHub and in your Homebrew tap. You set the Mac up once, write three short config files, and add
two hooks to your release tool. Every later release is then one run of your release tool.

## Try it

1. Install press:

   ```bash
   brew install leeovery/tools/press
   ```

   press needs Xcode's command-line tools, Go for this project, and `gh` signed in to GitHub.

2. Save the App Store Connect key press notarises with, following
   [App Store Connect key](app-store-connect-key.md). Leave its `press check` for step 7.

3. Write `~/.config/press/account.toml`, with your team, the key and your tap:

   ```toml
   schema = 2

   [apple]
   team = "A1B2C3D4E5"

   [app_store_connect]
   key_id = "ABC123DEFG"
   issuer = "00000000-0000-0000-0000-000000000000"

   [tap]
   url = "git@github.com:acme/homebrew-tap.git"
   ```

   `[tap]` is only for a project that ships a formula or cask. The tap repository must exist with
   a first commit, because press refuses an empty one.

4. Put your Developer ID identity, or for an iPhone app your Apple Development one, in a
   signing keychain: [Signing keychain](signing-keychain.md) shows how.
   Leave its `press check` for step 7.

5. Copy the whole `processes.toml` example from [Processes](processes.md), `schema = 2`
   included, into `~/.config/press/processes.toml`. Every command-line tool you ship can then
   pick its `go-tool` process. For an iPhone app, take the process and `.press.toml` from
   [TestFlight](testflight.md); for a Mac app, from [Mac apps](mac-apps.md).

6. For a command-line tool, write `.press.toml` at the top of the project:

   ```toml
   schema = 2
   name = "widget"
   process = "go-tool"
   bookkeeping = ["CHANGELOG.md"]

   [binary]
   kind = "go"
   identifier = "com.acme.widget"
   targets = ["darwin/arm64", "darwin/amd64"]
   # One command, written over three lines
   build = """
   go build -ldflags \
     "-X main.version={version}" \
     -o {out} ./cmd/widget"""
   # What `widget --version` prints, exactly
   version = "widget version {version}"

   [package]
   name = "widget_{version}_{os}_{arch}.tar.gz"
   checksums = "widget_{version}_checksums.txt"

   # Filled from packaging/homebrew/widget.rb
   [output.formula]
   ```

   Then write the formula template, `packaging/homebrew/widget.rb`: [Homebrew](homebrew.md)
   shows one. Commit both files, because press reads them from the commit it builds.

7. Check the Mac and the release, once everything above is in place:

   ```bash
   # Check the Mac, the config and the checkout
   press check 1.4.0
   ```

8. Add the hooks to your release tool. [Your release tool](release-tool.md) shows them in full:

   ```bash
   # Early on
   press check "$VERSION"
   # Before the tag
   press run prepare "$VERSION"
   # After the tag
   press run publish "$VERSION"
   ```

9. Run your release tool for `1.4.0`, as you always do.

## What happens

- `press check 1.4.0` lists what it found under `the Mac` and `widget`, and stops at the first problem it finds.
- Before the tag, `press run prepare` builds both binaries in a fresh worktree. It then signs, notarises and checks them.
- The release is kept in `~/Library/Caches/press/widget/1.4.0`, with the commit it came from.
- After the tag, `press run publish` uploads the archives and the sums to the GitHub release `v1.4.0`.
- The tap gets `Formula/widget.rb`, filled with the version and the sums, pushed as your own git user.
- Each run writes a log, such as `~/Library/Logs/press/widget-1.4.0.log`.

## Good to know

- The version comes only from the command line. press reads none of your release tool's variables, so each hook passes it.
- You need `machine.toml` if press reads the keychain password from a file, as [Signing keychain](signing-keychain.md) sets up. You also need it if your keychain, cache or logs live somewhere else.
- `bookkeeping` lists the files your release tool changes between the build and the tag. [Before the tag](before-the-tag.md) explains it.
- Your release tool makes the GitHub release when it tags. press uploads to that release, and refuses if it isn't there.

## Reference

| Page | What it covers |
|---|---|
| [Configuration](configuration.md) | The four files and where they live |
| [`.press.toml`](reference/press-toml.md) | Every key of the project file |
| [`account.toml`](reference/account-toml.md) | The team, the key and the tap |
| [`press check`](commands/check.md) | What it checks, and what it prints |
| [Troubleshooting](troubleshooting.md) | What each refusal means |

## Related

- [Mac apps: every part signed, the whole app notarised](mac-apps.md)
- [TestFlight: iPhone builds uploaded after the tag](testflight.md)
- [Finishing a release: rerun only what failed](finishing-a-release.md)
