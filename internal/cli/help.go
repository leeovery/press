package cli

// Each help is written by hand to fit 80 columns, as a terminal shows it.

const rootHelp = `press builds, signs, notarises and ships a project's release on this Mac.

Usage:
  press check [<version>]          check the Mac can sign and notarise, and,
                                   in a project, that it's ready to release
  press build [<version> [<ref>]]  build HEAD, or the ref, in a worktree
  press sign [--dev] [<folder>]    sign what was built, or what's in a folder
  press notarise                   send it to Apple and wait for its verdict
  press staple                     staple the ticket to each app that ships
  press verify [--dev] [<folder>]  check signatures, versions and Gatekeeper
  press package                    make the archives, and check them unpacked
  press sum                        write the SHA-256 sums
  press keep                       keep the release, pruning old ones
  press prepare [<version> [<ref>]]
                                   all of the above, in order: pre_tag's
  press upload [<version>] [--dry-run]
                                   upload the kept release, tell the tap
  press version                    print press's version
  press help [<verb>]              this help, or a verb's

The version is the one given on the command line, its tag the project's tag
pattern filled with it: v<version> where it names none. A project says what
press builds in .press.toml. account.toml and machine.toml, in ~/.config/press
or the folder PRESS_CONFIG_DIR names, say whose accounts press releases for
and how this Mac signs.

An App Store project archives with Xcode and exports an .ipa: prepare builds
and keeps it, and upload sends it to TestFlight. sign, notarise, staple,
verify, package and sum don't apply to it.
`

const checkHelp = `Usage: press check [<version>]

Checks this Mac can sign and notarise. In a project, it also checks the
config, the checkout, the files the worktree needs, the tap template and,
for App Store projects, Xcode and App Store Connect. It changes nothing.

mint runs it in preflight.
`

const buildHelp = `Usage: press build [<version> [<ref>]]

Builds HEAD, or the ref, in a worktree of its own. App Store projects
archive and export an .ipa. A ref comes only after a version.
`

const signHelp = `Usage: press sign [--dev] [<folder>]

Signs what was built, inside out. With a folder, it signs the parts
.press.toml lists found there.

Flags:
  --dev   sign with no secure timestamp, for builds that never leave the Mac
`

const notariseHelp = `Usage: press notarise

Sends what ships to Apple's notary service with the App Store Connect key,
and waits for its verdict.
`

const stapleHelp = `Usage: press staple

Staples Apple's ticket to each app that ships.
`

const verifyHelp = `Usage: press verify [--dev] [<folder>]

Checks signatures, versions, tickets and Gatekeeper. With a folder, it
checks the parts .press.toml lists found there.

Flags:
  --dev   skip the ticket and Gatekeeper, for builds that never leave the Mac
`

const packageHelp = `Usage: press package

Makes the archives, then unpacks each and checks it.
`

const sumHelp = `Usage: press sum

Writes the SHA-256 sums.
`

const keepHelp = `Usage: press keep

Keeps the release with its commit, and prunes kept releases over 30 days
old.
`

const prepareHelp = `Usage: press prepare [<version> [<ref>]]

Runs check, quietly, then build, then every step of the project's pipeline,
then keep. A ref comes only after a version.

mint runs it in pre_tag, before the tag.
`

const uploadHelp = `Usage: press upload [<version>] [--dry-run]

Uploads the kept release, building the tag again if what's kept doesn't fit
it. Developer ID projects then tell the tap. App Store projects upload to
TestFlight and wait on Apple's processing.

Flags:
  --dry-run   say what would go up, be built again or be sent to the tap,
              and send nothing

mint runs it in post_release, after the tag.
`

const versionHelp = `Usage: press version

Prints press's version, as press --version does.
`
