# Troubleshooting: TestFlight and Xcode

These failures come from an App Store project: Xcode as it archives and exports, and App Store
Connect as press uploads and waits. The set-up is on [TestFlight](../testflight.md). A failure to
read the App Store Connect key itself is on [Notarising](notarising.md).

## App Store Connect has no app with the bundle ID

```text
press: App Store Connect has no app with the bundle ID com.acme.widget
fix: add it at https://appstoreconnect.apple.com/apps, then run press again
```

press creates no app, so the app must exist in App Store Connect first. Add it there under the
same bundle ID as the Xcode project. If the app exists, check that the bundle ID in the Xcode
project matches it exactly.

## Cloud signing permission error

```text
press: … Cloud signing permission error …
fix: Xcode's cloud signing makes the distribution certificate, which needs the App Store Connect key to have Admin access: App Manager isn't enough
```

Xcode exports the `.ipa` with cloud signing, which makes the distribution certificate for you.
Only a key with Admin access may do that. Make a team key with Admin access, and name it in
`account.toml`, as [App Store Connect key](../app-store-connect-key.md) shows.

## App Store Connect refused the key

```text
press: App Store Connect refused /v1/apps: …
fix: App Store Connect takes the key ABC123DEFG only while it's active, and with access to the team's apps, and its tokens only while they're live by this Mac's clock: …
```

App Store Connect turned down a question press asked with the key.

| If | Then |
|---|---|
| The key was revoked | Make a new team key, and update `account.toml` |
| The key lacks access to the app | Give it access in Users and Access |
| This Mac's clock is wrong | Set the date and time automatically |
| The fix says to accept the agreements | Accept them in App Store Connect, under Business |

If the message says `App Store Connect didn't answer`, press couldn't reach Apple. Check the
network, and run press again.

## The scheme isn't in the project

```text
press: Widget.xcodeproj has no scheme Widget, which .press.toml's xcode.scheme names: it has Widget-iOS
```

`scheme` under `[xcode]` must name a scheme that xcodebuild lists for the project. Name one of
those the message lists.

## The project signs for another team

```text
press: Widget.xcodeproj signs for team F6G7H8I9J0, not A1B2C3D4E5, as account.toml's apple.team says
fix: set DEVELOPMENT_TEAM in its build settings
```

The project and `account.toml` must name one team. Set the team in the target settings in Xcode,
or correct `team` in `account.toml`.

If a file in `worktree_include` sets the team, such as a local `.xcconfig`, check that the file
is in your checkout. `press check`, `press run prepare` and `press archive` check the file first,
and report a missing one as `which isn't in the checkout`. `press testflight`, and a workflow that
only publishes, don't check the team, and upload the archive already kept. There a missing file
shows only if it also sets the bundle ID, as a wrong bundle ID.

## The scheme sets no bundle ID

```text
press: Widget.xcodeproj's scheme Widget sets no PRODUCT_BUNDLE_IDENTIFIER
fix: set it in the app target's build settings
```

press reads the bundle ID from the build settings, to find the app in App Store Connect. Set
`PRODUCT_BUNDLE_IDENTIFIER` on the app target.

## The archive holds no app

```text
press: Widget.xcarchive holds no app: its Info.plist has no ApplicationPath
fix: Xcode archives the app only where the app target's SKIP_INSTALL is NO and each framework target's is YES: …
```

Xcode left the app out of the archive, because of `SKIP_INSTALL` in the build settings. In the
Release settings, set it to `NO` on the app target and `YES` on each framework target.

## The archive holds an app press didn't ask for

```text
press: Widget.xcarchive holds an app press didn't ask for: …
```

press archives with its own bundle ID, version and build number, then checks the app carries
them. The app `Info.plist` holds fixed values instead. Set `CFBundleIdentifier`,
`CFBundleShortVersionString` and `CFBundleVersion` to `$(PRODUCT_BUNDLE_IDENTIFIER)`,
`$(MARKETING_VERSION)` and `$(CURRENT_PROJECT_VERSION)`. press removes the archive it refused.

## No version for a test archive

```text
press: no version: Widget.xcodeproj's MARKETING_VERSION is unset, not a version Apple reads, as 1.2 or 1.2.3
fix: give it, as press archive 1.2.3
```

`press archive` with no version reads `MARKETING_VERSION` from the project. Give a version on the
command line, or set `MARKETING_VERSION` in the project.

## Apple has that build number already

```text
press: uploading Widget 1.4.0, build 2611301432 failed: …
fix: Apple has build 2611301432 of 1.4.0 already: press run prepare 1.4.0 v1.4.0 archives it again under a new build number, then press run publish 1.4.0 sends it
```

Apple refuses a build number it has seen, most often from an earlier upload of the same archive.
press numbers each archive by the minute it began, so a new archive gets a new number. Run the
two commands in the fix line.

## Still processing after 30 minutes

```text
press: App Store Connect hasn't finished processing Widget 1.4.0, build 2611301432 after 30 minutes
fix: press testflight 1.4.0 again reads what App Store Connect lists then
```

press waits 30 minutes for Apple, then stops and exits 4. The build is uploaded. Run
`press testflight 1.4.0` later: it asks App Store Connect first, and never sends the build twice.

## App Store Connect refused the build after upload

```text
press: App Store Connect refused Widget 1.4.0, build 2611301432 (…) once it was uploaded, as Apple's errors above say
fix: press run prepare 1.4.0 v1.4.0 archives it again under a new build number, then press run publish 1.4.0 sends it
```

Apple processed the build, and refused it. press prints the errors Apple gave above this line. If
Apple gave none, the email Apple sends to the team says why. Fix what Apple names, then archive
again under a new build number, as the fix line shows.

## The archive is signed with another key

```text
press: Widget.xcarchive is signed with another key than Apple Development: Acme Ltd (A1B2C3D4E5), which press check tried in the signing keychain: …
```

Xcode signed with an identity of the same name from another keychain, such as your login
keychain. Keep that identity in the signing keychain only, and delete any other copy of it.
[Troubleshooting the signing keychain](signing.md) covers the identities.

## Related

- [TestFlight: iPhone builds uploaded after the tag](../testflight.md)
- [App Store Connect key: one key to notarise and upload](../app-store-connect-key.md)
- [Troubleshooting](../troubleshooting.md)
