# Setting up and changing a release through press

This guide is for an agent, Claude or another, about to set press up on a
Mac, give a project its release through press, or change one. Everything
you need is here and in the topics listed at the end: read them before you
look anywhere else. The facts above are this Mac's and, in a project, the
project's, read just now; press agent changed nothing.

press builds, signs, notarises and ships a project's release on a Mac:
Developer ID software, a command-line tool or a Mac app or both, to a
GitHub release and a Homebrew formula or cask; or an iPhone app to
TestFlight. It runs on the person's own Mac, where the signing keychain is,
from their release tool's hooks.

## How press thinks

- Blocks are commands. Each step of a release is a block, and each block is
  a press command of the same name that also runs alone. A Developer ID
  project's blocks run in this order:

    build, sign, notarise, staple, verify, package, sum, keep,
    github-release, tap

  An App Store project's: archive, keep, testflight.

- A process is named workflows of blocks, in config. A workflow is an
  ordered list of blocks, and `press run <workflow> <version>` runs one.
  The process is one processes.toml names, which .press.toml picks by name
  (`process = "go-tool"`), or the project's own `[workflows]`. press holds
  no process of its own.

- The release tool tags, and press does the rest. The person's release
  tool bumps the version, commits, tags and makes the GitHub release. Its
  hooks call press with the version:

    press check "$VERSION"          early, before anything changes
    press run prepare "$VERSION"    last, before the tag
    press run publish "$VERSION"    after the tag

  prepare builds, signs, notarises and keeps the release; publish uploads
  it. The names prepare and publish are the process's, not press's.

- No project keeps a release script. There is no block that runs a command
  of your own, by design. A step press has no block for, such as writing
  the changelog, belongs to the release tool.

- The version comes only from the command line. press reads no variable a
  release tool sets.

- press reads .press.toml, and the formula or cask template, from the
  commit it builds: HEAD, unless a ref is given. Commit a change to either
  before you check it.

## Which file holds what

- .press.toml, at the top of the project's repository, committed: what the
  project builds and ships, its process or `[workflows]`, its tag pattern
  and its bookkeeping. The project's own, the same on every Mac.
- account.toml, in the config folder: the Apple team, the App Store
  Connect key's IDs and the Homebrew tap. Required, and the same on every
  Mac that releases: copy it whole.
- machine.toml, in the config folder: the signing keychain, how press finds
  its password, the cache and logs folders, and this Mac's own fix lines.
  Optional, as every key has a default. Each Mac's own.
- processes.toml, in the config folder: the named processes. Optional, but
  a project that names a process needs it. Shared by every project that
  picks a process from it, on every Mac it's copied to.
- Beside them, on each Mac that releases: the signing keychain, its
  password file if machine.toml names one, and the App Store Connect key's
  .p8 file. None of these is ever committed.

The config folder is ~/.config/press, or the folder PRESS_CONFIG_DIR names.

## The rules

1. Never tag, run the release tool, or run a publishing block or workflow
   for real unless the person asks you to: they publish, and what's
   published stays. The publishing blocks are github-release, tap and
   testflight; a workflow that holds one, as publish does, publishes.
   prepare publishes nothing, but it sends the build to Apple's notary
   service and may wait an hour: say so before you run it.

2. Never put a secret on a command line, in .press.toml, account.toml,
   machine.toml or processes.toml, or in anything you print. The signing
   keychain's password lives in the password file, or the variable
   machine.toml names, and the person puts it there. Never print, copy or
   commit the .p8 key or a .p12.

3. Some steps only the person can take. Ask for each, say exactly what to
   do, and wait:
   - exporting the Developer ID, or Apple Development, identity from
     Keychain Access as a .p12, with its private key;
   - making the App Store Connect key, and downloading its .p8;
   - choosing the signing keychain's password, and writing it in the
     password file;
   - signing gh in to GitHub, with `gh auth login`.

4. processes.toml is shared by every project, on every Mac. Change a
   process only once you know what else picks it: ask the person. To ship
   one project differently, add a process of its own, or give the project
   its own `[workflows]`.

5. Never write a script in place of a block, and never wrap press in one.
   If press has no block for a step, the step belongs to the release tool's
   hooks. The build commands in .press.toml only build: press signs,
   notarises, packages and ships what they make.

6. Read the `fix:` line first. press says what's wrong on a `press:` line
   and how to put it right on the `fix:` line under it, often as the exact
   command. Do what it says; never change the config only to slip past a
   check.

7. Never touch what press keeps for itself: the work folders, the kept
   releases and press's own clone of the tap, in the cache folder.

## After any change, check it

Commit what you changed in the project, then:

    # This Mac: the keychain opens, codesign signs, the key signs in
    press check
    # The project: the config, the process, its order rules, the checkout,
    # GitHub and the tap, for the next version
    press check 1.4.1
    # Once prepare has kept 1.4.1: what publishing would send
    press run publish 1.4.1 --dry-run

press check changes nothing. Outside a project it checks Developer ID
signing, so on a Mac that ships only iPhone apps, run it in the project
alone. A publishing block run alone takes --dry-run too, as
press tap 1.4.1 --dry-run. Then run press agent again: its facts show what
press reads now.
