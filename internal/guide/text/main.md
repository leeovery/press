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

- A project takes one of two routes. A Developer ID project ships a
  command-line tool, a Mac app or both outside the App Store, signed with
  a Developer ID and notarised by Apple. An App Store project is an
  iPhone app that Xcode archives for App Store Connect, and ships to
  TestFlight.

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
  no process of its own. The order rules say which lists press accepts:
  among them, each block in its route's order, a workflow that builds
  holding what its blocks need, no workflow that both builds and
  publishes, and exactly one that builds and keeps where any publishes.
  press agent process has them all.

- The release tool tags, and press does the rest. The person's release
  tool bumps the version, commits, tags and makes the GitHub release. Its
  hooks call press with the version:

    press check "$VERSION"          early, before anything changes
    press run prepare "$VERSION"    last, before the tag
    press run publish "$VERSION"    after the tag

  prepare builds the release in a fresh worktree, in the project's work
  folder in the cache, and keeps it: the kept release is what ships, with
  the commit it came from. publish sends the kept release. The names
  prepare and publish are the process's, not press's.

- Bookkeeping is the files the release tool changes between prepare and
  the tag, such as the changelog, listed in .press.toml. The kept release
  still fits a tag that changed them since the build; a change to anything
  else makes publish build the tag again.

- Steps press has no block for, such as writing the changelog, belong to
  the release tool, or to the short release script rule 5 allows; never
  to a block: there is no block that runs a command of your own, by
  design.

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
   prepare publishes nothing, but say what it does before you run it. In a
   Developer ID project it sends the build to Apple's notary service, and
   may wait up to an hour. In an App Store project Xcode archives it, and
   may create certificates and provisioning profiles in the person's
   account, signed in with the App Store Connect key.

2. Never put a secret on a command line, in .press.toml, account.toml,
   machine.toml or processes.toml, or in anything you print. The signing
   keychain's password lives in the password file, or the variable
   machine.toml names, and the person puts it there. Never print, copy into
   another file, or commit the .p8 key or a .p12. Moving the .p8 the person
   downloaded into ~/.appstoreconnect/private_keys on this Mac is fine; the
   person copies it to another Mac.

3. Some steps only the person can take. Ask for each, say exactly what to
   do, and wait:
   - creating the Developer ID or Apple Development certificate, which
     needs the right role in the Apple account;
   - exporting the identity from Keychain Access as a .p12, with its
     private key;
   - making the App Store Connect key, and downloading its .p8;
   - choosing the signing keychain's password, writing it in the password
     file, and running the keychain's `security` commands, which hold the
     passwords (press agent setup has them);
   - creating the app's record in App Store Connect, for an iPhone app;
   - creating the tap's repository, with a first commit;
   - signing gh in to GitHub, with `gh auth login`.

4. processes.toml and account.toml are shared by every project, on every
   Mac. Change a process only once you know what else picks it: ask the
   person. To ship one project differently, add a process of its own, or
   give the project its own `[workflows]`. account.toml's [tap] serves
   every project that ships a formula or cask: if this project's tap is
   another, ask the person before you change it.

5. Never write a script that stands in for a block, or does what press
   does: building, signing, notarising, packaging or uploading. A person
   with no release tool may keep a short release script that runs the
   hooks' commands, tags, pushes and makes the GitHub release, as press
   agent release shows; nothing more.

6. Read the `fix:` line first. press says what's wrong on a `press:` line
   and how to put it right on the `fix:` line under it, often as the exact
   command. Do what it says, but where the fix deletes something or
   publishes, tell the person and wait for their go-ahead, as rule 1 does.
   Among press's fixes, these do: "commit or remove them", of changes in
   the checkout, which may be the person's own work, gone for good once
   removed; "remove all but one from it", of identities in the signing
   keychain; "remove <path> from the tap", which deletes and publishes;
   and `gh release delete-asset`. Never change the config only to slip
   past a check.

7. Never touch what press keeps for itself: the work folders, the kept
   releases and press's own clone of the tap, in the cache folder. Where a
   `fix:` line says to remove press's clone of the tap, that's a deletion:
   tell the person and wait for their go-ahead, as rule 6 says. press
   clones the tap again.

## After any change, check it

Commit what you changed in the project, then:

    # This Mac: the keychain opens, codesign signs, the key signs in
    press check
    # The project: the config, the process, its order rules, the checkout,
    # GitHub and the tap, for the next version
    press check 1.4.1
    # Once prepare has kept 1.4.1: what publishing would send
    press run publish 1.4.1 --dry-run

A publish dry run needs the release prepare kept: before prepare, it
refuses, saying nothing is kept ("nothing kept to …"). Until then, press
check <version> is the check.

press check builds and publishes nothing: it unlocks the keychain, signs a
trial copy, signs in to Apple, and writes a log. Outside a project it
checks Developer ID signing, so on a Mac that ships only iPhone apps, run
it in the project alone. A publishing block run alone takes --dry-run too,
as press tap 1.4.1 --dry-run. Then run press agent again: its facts show
what press reads now.
