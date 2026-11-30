# TestFlight: iPhone builds uploaded after the tag

press archives your iPhone app with Xcode before the tag, and keeps the archive. After the tag, it
uploads that build to App Store Connect and waits while Apple processes it. The run ends with the
build on TestFlight. You'd want this for an app your testers install from TestFlight.

## Try it

Name the blocks once, in `~/.config/press/processes.toml`:

```toml
schema = 2

# An iPhone app: archived and kept before the
# tag, sent to TestFlight after it.
[ios-app]
prepare = ["archive", "keep"]
publish = ["testflight"]
```

Point the project at its Xcode project, in `.press.toml`:

```toml
schema = 2
name = "Widget"
process = "ios-app"

[xcode]
project = "Widget.xcodeproj"
scheme = "Widget"

[output.testflight]
internal_only = true
```

If your release tool writes the version into the Xcode project before the tag, list that line under
`bookkeeping`. Add this to `.press.toml`, after the top-level keys:

```toml
# The line your release tool changes
[[bookkeeping]]
path = "Widget.xcodeproj/project.pbxproj"
line = "MARKETING_VERSION = {version}"
```

Then check it, and run each workflow:

```bash
# Check Xcode, the key and the app in
# App Store Connect
press check 1.4.0
# Archive and keep 1.4.0, before the tag
press run prepare 1.4.0
# After the tag, upload it and wait
press run publish 1.4.0
```

Among other lines, `publish` prints these:

```text
Uploaded Widget 1.4.0, build 2611301432
Waiting on App Store Connect's processing of Widget 1.4.0, build 2611301432, up to 30 minutes…
App Store Connect has processed Widget 1.4.0, build 2611301432: it's on TestFlight.
```

## What happens

- `archive` builds the Release configuration in a fresh worktree, with `MARKETING_VERSION` set to the version.
- The build number is the time in UTC that the archive began, to the minute, such as `2611301432`.
- Xcode signs with the Apple Development identity in your signing keychain, and exports an `.ipa` with cloud signing through the App Store Connect key.
- press removes an archive that doesn't hold the bundle ID, version, build number and team it asked for.
- `testflight` never sends a build App Store Connect has already, and waits up to 30 minutes on Apple's processing.
- If the kept release doesn't fit the tag, `testflight` builds the tag again first.

## Good to know

- press submits nothing for review. External testing and App Store review are submitted by hand in App Store Connect, and the Mac App Store isn't supported yet.
- `internal_only = true` marks the build for internal testing only. press sets no tester groups: you choose who gets the build in App Store Connect.
- The app must exist in App Store Connect already, under its bundle ID, because press creates no app. `press check` names the app it finds.
- If Apple is still processing after 30 minutes, press exits 4. Run `press testflight 1.4.0` again, and it waits without sending the build twice.

## Reference

| Page | What it covers |
|---|---|
| [`.press.toml`](reference/press-toml.md) | `[xcode]`, `[output.testflight]` and bookkeeping |
| [`press archive`](commands/archive.md) | With no version, a test build of the project's own `MARKETING_VERSION` |
| [`press testflight`](commands/testflight.md) | The upload and `--dry-run` |
| [Troubleshooting](troubleshooting.md) | What Xcode and Apple refusals mean |

## Related

- [App Store Connect key: one key to notarise and upload](app-store-connect-key.md)
- [Signing keychain: sign with no dialog, at the desk or over SSH](signing-keychain.md)
- [Your release tool: two hooks run the whole release](release-tool.md)
