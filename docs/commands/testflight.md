# `press testflight`: the kept release uploaded to TestFlight

Run it after the tag to send the kept iPhone build to App Store Connect, and wait until it's on
TestFlight. It also picks up a wait that ran out.

## Example

```bash
# Say what would be sent, and send nothing
press testflight 1.4.0 --dry-run
# Upload it, and wait on Apple's processing
press testflight 1.4.0
```

Among other lines, the upload prints these:

```text
Uploading Widget 1.4.0, build 2611301432 to App Store Connect…
Uploaded Widget 1.4.0, build 2611301432
Waiting on App Store Connect's processing of Widget 1.4.0, build 2611301432, up to 30 minutes…
App Store Connect has processed Widget 1.4.0, build 2611301432: it's on TestFlight.
```

## Synopsis

```text
Usage: press testflight <version> [--dry-run]
```

| Argument or flag | Meaning |
|---|---|
| `<version>` | The version to publish, such as `1.4.0`. Required |
| `--dry-run` | Say what would be uploaded or built again, and send nothing |

## Details

press uploads the `.xcarchive` that `press keep` kept for the version. Xcode exports it to App Store
Connect, signed in with the App Store Connect key. The app must already exist in App Store Connect,
under its bundle ID. press submits nothing for review.

Before it sends, press reads the tag's `.press.toml` and checks the kept release holds the version
and fits the tag. With no tag yet, it uploads a kept release that holds the version. If nothing kept
fits, press builds the tag again in a worktree with the build workflow, then uploads that. A schema
1 project can't be built again this way: check out the tag and archive it there.

`press testflight` refuses a Developer ID project, which `github-release` publishes.

## Rerun after a failure

press asks App Store Connect about the build before it sends anything, so a rerun never sends a
build twice:

| If App Store Connect | press |
|---|---|
| Has the build, complete or processing | Sends nothing, and waits on it |
| Lists only a failed upload | Refuses, with Apple's errors |
| Lists a state Apple doesn't document | Refuses, and sends nothing |
| Doesn't answer | Sends nothing, and exits 1 |
| Lists no upload, or one never finished | Sends it, then waits |

If Xcode recorded sending the build in the archive, press waits on it rather than send it again. The
wait asks every 30 seconds, for up to 30 minutes. If Apple is still processing then, press exits 4.
Its fix is to run `press testflight 1.4.0` again, which waits again without sending.

An upload that fails partway says `press testflight 1.4.0, run again, finishes it`. Apple may refuse
the build, or have that build number already. The fix then gives the command that archives the tag
again under a new build number. [Finishing a release](../finishing-a-release.md) shows what to run
at each stage.

Each run writes to the release log. Its exit codes:

| Code | When |
|---|---|
| 0 | It's done |
| 1 | It failed or refused |
| 2 | The version is missing or malformed |
| 3 | A config file is wrong |
| 4 | Apple was still processing after 30 minutes |
| 130 | You interrupted it |

## Related

- [`press archive`](archive.md) archives the build this sends.
- [TestFlight: iPhone builds uploaded after the tag](../testflight.md)
- [App Store Connect key: one key to notarise and upload](../app-store-connect-key.md)
- [All commands](../commands.md)
