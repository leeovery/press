# `press archive`: an iPhone app archived by Xcode, ready for TestFlight

Run it to archive an App Store project and export its `.ipa` before the tag, or with no version to
check the project still archives.

## Example

```bash
# Archive HEAD as 1.4.0, in a fresh worktree
press archive 1.4.0
```

```text
== press archive 1.4.0, Mon Nov 30 14:32:05 2026, logged to /Users/someone/Library/Logs/press/Widget-1.4.0.log
Archiving Widget 1.4.0, build 2611301432, from 4e9b2c71d0a3f58e6b1c9d2a7f04e3b5c6d8a1f9
Archived Widget.xcarchive
Exported Widget.ipa
```

`press keep` then keeps the archive and the `.ipa` for `press testflight`.

## Synopsis

```text
Usage: press archive [<version> [<ref>]]
```

| Argument | Meaning |
|---|---|
| `<version>` | The version to archive, such as `1.4.0`. If left out, a test build |
| `<ref>` | A branch, tag or commit to archive in place of HEAD |

`press archive` takes no flags. A ref comes only after a version: a ref on its own is a usage error.

## Details

press reads `.press.toml` from the commit it archives, HEAD or the ref. It makes a fresh worktree of
that commit, and Xcode archives it there. The archive is the Release configuration, with
`MARKETING_VERSION` set to the version, less any pre-release suffix. The build number is the time
the archive began, in UTC to the minute, such as `2611301432`.

Xcode signs with the Apple Development identity in the signing keychain. press then checks the
archive holds the bundle ID, version, build number and team it asked for. If it doesn't, press
removes it. Last, press exports an `.ipa` with cloud signing, signed in with the App Store Connect
key.

With no version, press reads the project's own `MARKETING_VERSION` and archives a test build of it,
with no tag. Use it to check the project archives between releases.

`press archive` refuses:

- a Developer ID project, which `press build` builds;
- a version that isn't shaped like `1.4.0` or `1.4.0-rc.1`;
- with no version, a `MARKETING_VERSION` Apple can't read;
- for HEAD, a checkout with changes beyond the bookkeeping;
- for HEAD, a tag for the version that's already made at another commit.

Before it archives, press checks what the archive needs, and refuses on the first problem:

- Xcode, with Apple's tools first on your `PATH`;
- the App Store Connect key;
- the Xcode project and its scheme;
- the team the project signs for, which must be the one `account.toml` names;
- the signing keychain, and its Apple Development identity;
- the app, in App Store Connect.

A schema 1 project archives in your checkout, not a worktree, so it takes no ref.

Each run starts with an empty work folder. If the archive fails, press leaves what it made, and the
next run clears it. `press archive` exits with:

| Code | When |
|---|---|
| 0 | It's done |
| 1 | It failed or refused |
| 2 | A malformed version, or a ref with no version |
| 3 | A config file is wrong |
| 130 | You interrupted it |

## Related

- [`press keep`](keep.md) keeps the archive.
- [`press testflight`](testflight.md) uploads it.
- [TestFlight: iPhone builds uploaded after the tag](../testflight.md)
- [All commands](../commands.md)
