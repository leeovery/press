package cli

// Each help is written by hand to fit 80 columns, as a terminal shows it.

const rootHelp = `press builds, signs, notarises and ships a project's release on this Mac.

An agent setting press up, or changing a release, runs press agent first.

Usage:
  press check [<version>]          check the Mac can sign and notarise, and,
                                   in a project, that it's ready to release
  press run <workflow> <version> [<ref>] [--dry-run]
                                   run a workflow of the project's process
  press build <version> [<ref>]    build HEAD, or the ref, in a worktree
  press sign [--dev] [<folder>]    sign what was built, or what's in a folder
  press notarise                   send it to Apple and wait for its verdict
  press staple                     staple the ticket to each app that ships
  press verify [--dev] [<folder>]  check signatures, versions and Gatekeeper
  press package                    make the archives, and check them unpacked
  press sum                        write the SHA-256 sums
  press keep                       keep the release, pruning old ones
  press archive [<version> [<ref>]]
                                   archive an App Store app in a worktree
  press github-release <version> [--dry-run]
                                   upload the kept release to GitHub
  press tap <version> [--dry-run]  push the formula or cask to the tap
  press testflight <version> [--dry-run]
                                   upload the kept release to TestFlight
  press agent [<topic>]            the guide for an agent working with press
  press version                    print press's version
  press help [<verb>]              this help, or a verb's

The commands build to testflight are the blocks. A project's process is its
workflows, each a list of blocks that press run runs in order: the process
.press.toml names in processes.toml, or its own [workflows].

The version is the one given on the command line, its tag the project's tag
pattern filled with it: v<version> where it names none. A project says what
press builds in .press.toml. account.toml, machine.toml and processes.toml,
in ~/.config/press or the folder PRESS_CONFIG_DIR names, say whose accounts
press releases for, how this Mac signs, and the processes projects take.

An App Store project's blocks are archive, keep and testflight; the rest are
a Developer ID project's, keep among them.
`

const checkHelp = `Usage: press check [<version>]

Checks this Mac can sign and notarise. In a project, it says the process and
where it came from, and checks the config, the checkout and what each block
of the process needs: the files the worktree needs, the GitHub repository,
the tap and, for App Store projects, Xcode and App Store Connect. It changes
nothing, so a release tool's hook can run it before anything else.
`

const runHelp = `Usage: press run <workflow> <version> [<ref>] [--dry-run]

Runs a workflow of the project's process, its blocks in order, checking
quietly first what they need. The workflow that builds and keeps runs
before the tag, so it checks what every workflow of the process needs,
publishing after the tag among it; any other checks what its own blocks
need. The process is the one .press.toml names in processes.toml, or its
own [workflows]; a schema 1 .press.toml has none.

The version is required. A ref, after it, is for a workflow that builds,
which builds the ref with the ref's config. A workflow that builds holds the
work folder throughout, and a failure once the build began removes what it
built. One that doesn't works on what's built, or what's kept, as each of
its blocks does alone.

Flags:
  --dry-run   for a workflow of github-release, tap and testflight alone: say
              what each would send, and send nothing

A release tool's hooks run press run prepare "$VERSION" before its tag, and
press run publish "$VERSION" after it.
`

const buildHelp = `Usage: press build <version> [<ref>]

The build block alone: builds a Developer ID project's HEAD, or the ref, in
a worktree of its own. The version is required; a ref comes after it.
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
  --dev   no secure timestamp, ticket or Gatekeeper, for builds that never
          leave the Mac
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

const archiveHelp = `Usage: press archive [<version> [<ref>]]

The archive block alone: archives an App Store project's HEAD, or the ref,
with Xcode in a worktree of its own, and exports an .ipa. A schema 1
.press.toml archives in the checkout instead, and takes no ref. With no
version, it's a test build of the project's own MARKETING_VERSION, with no
tag. A ref comes only after a version.
`

const githubReleaseHelp = `Usage: press github-release <version> [--dry-run]

The github-release block alone: uploads the kept release's archives, and
the checksums file where [package] names one, to its tag's GitHub release,
in the repository the git remote origin names, building the tag again where
what's kept doesn't fit it. It never replaces a file the release has.

Flags:
  --dry-run   say what would go up or be built again, and send nothing
`

const tapHelp = `Usage: press tap <version> [--dry-run]

The tap block alone: fills the project's formula or cask with the sums of
what the tag's GitHub release serves, and pushes it to the tap; a release
that doesn't serve every file github-release uploads is refused. In a
workflow, it takes the sums github-release published. A pre-release leaves
the tap.

Flags:
  --dry-run   say what would change in the tap, and push nothing
`

const testflightHelp = `Usage: press testflight <version> [--dry-run]

The testflight block alone: uploads the kept release to App Store Connect, for
TestFlight, building the tag again where what's kept doesn't fit it, then
waits on Apple's processing.

Flags:
  --dry-run   say what would be uploaded or built again, and send nothing
`

const agentHelp = `Usage: press agent [<topic>]

Prints the guide for an agent, Claude or another, about to set press up on
this Mac, or set up or change a project's release through it. It opens with
the facts press reads: this Mac's config, and the project's where press
runs in one. Then it says how press works, the rules an agent keeps, the
checks to run after a change, and the topics. It reads, never writes, and
needs no config, so it runs on a Mac press isn't set up on yet.

With a topic, it prints that topic alone, found by the start of its name:
setup, project, process, release or failures.
`

const versionHelp = `Usage: press version

Prints press's version, as press --version does.
`
