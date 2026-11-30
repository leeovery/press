# Failures: reading them, and finishing a release

When press stops, it says what's wrong on one line and how to put it right
on the next:

    press: the checkout has changes
    fix: press builds HEAD, so commit or remove them, or have git ignore them

- The `press:` line is what went wrong, in press's words for what it was
  doing; an outside tool's own words come after a colon.
- The `fix:` line, where there is one, is what to do next, often the exact
  command. Read it first, and do what it says.
- A usage error is followed by the command's help.
- Never work around a refusal by loosening the config: a check press
  makes is one the release needs.

## Exit codes

    0    done
    1    it failed: fix what press: says, and run it again
    2    the command line is wrong: the help printed after it says what
         the command takes, as --dry-run on a workflow that builds
    3    a config file, or the process, is wrong: fix the file named
    4    Apple hasn't finished yet: see below
    130  interrupted, by Ctrl-C, SIGTERM or SIGHUP

## The logs

Every run but press agent, press version and press help writes a log, in
~/Library/Logs/press unless machine.toml's [folders] logs says otherwise.
It holds every line press said and every command it ran, with that
command's output and exit code; a command that handles a secret is logged
by its name alone.

- A release keeps one log a version, as widget-1.4.0.log, which every
  command of that version adds to, press check 1.4.0 among them.
- Other runs get a log named for the command and the time, as
  widget-check-20261130-143205.log, or press-check-… outside a project.
- A run names its log on its first line; press check alone writes its log
  without saying so.
- A refusal before press has read its config reaches the screen only.
- Logs, and kept releases, are pruned after 30 days.

## Exit 4: Apple hasn't finished

- notarise waits about an hour for Apple's verdict. Then the fix gives an
  `xcrun notarytool wait <id> …` command, with the key's arguments: run it
  to see when Apple answers, then run the same press command again, which
  sends a new submission. Nothing is wrong with the build.
- testflight waits 30 minutes on Apple's processing. The build is
  uploaded: run again later the command the fix names, the one that ran,
  as press run publish 1.4.1 or press testflight 1.4.1. It asks App Store
  Connect first, and never sends the build twice.

## Rerunning only what failed

Before the tag, nothing is public: fix the problem, and run the release
tool again. After the tag, run again only what failed, never the release
tool; a rerun never replaces a published file.

    It failed                       Run
    before the tag                  the release tool again
    at github-release               press run publish <version>
    at tap                          press tap <version>
    after the tag, before publish   press run publish <version>

- Ask the person first: each of these publishes. Run it with --dry-run
  first to see what it would send.
- github-release uploads only what the GitHub release doesn't list. If it
  lists some, each must match what's kept by its sum; if not, the fix
  gives the `gh release delete-asset` command.
- tap writes the whole file each time, and pushes nothing if the tap holds
  it already. If the tap moved on, press pushes again from its new tip, 5
  tries in all, never merging or forcing.
- If nothing kept fits the tag, as on another Mac, publish builds the tag
  again, unless the GitHub release lists any of its files already.
- If the release tool only warned when its hook after the tag failed, run
  press run publish <version> yourself.

## The troubleshooting pages

Search the page for the area for the words press printed:

- the signing keychain, identities, codesign:
  https://github.com/leeovery/press/blob/main/docs/troubleshooting/signing.md
- the App Store Connect key, Apple refusing or slow, Gatekeeper:
  https://github.com/leeovery/press/blob/main/docs/troubleshooting/notarising.md
- the config files, processes and the order rules:
  https://github.com/leeovery/press/blob/main/docs/troubleshooting/config.md
- the checkout, the tag, the worktree, what's built:
  https://github.com/leeovery/press/blob/main/docs/troubleshooting/build.md
- origin, the GitHub release, files already uploaded: GitHub releases,
  listed on https://github.com/leeovery/press/blob/main/docs/troubleshooting.md
- templates, reaching the tap, pushes that don't land:
  https://github.com/leeovery/press/blob/main/docs/troubleshooting/tap.md
- Xcode archives, cloud signing, App Store Connect uploads:
  https://github.com/leeovery/press/blob/main/docs/troubleshooting/testflight.md
