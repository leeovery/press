# Troubleshooting: notarising, Gatekeeper and the App Store Connect key

These failures come from the notary service at Apple, or from Gatekeeper as it checks what ships.
Some come from the App Store Connect key press signs in with. The key set-up is on
[App Store Connect key](../app-store-connect-key.md).

A failure to read the key ends with a `fix:` line that points at the
[App Store Connect key](../app-store-connect-key.md) page. An `app_store_connect` line under
`[fixes]` in `machine.toml` puts your own fix there instead.

## No App Store Connect key at the path

```text
press: there's no App Store Connect key to read at ~/.appstoreconnect/private_keys/AuthKey_ABC123DEFG.p8
fix: set the App Store Connect key up as https://github.com/leeovery/press/blob/main/docs/app-store-connect-key.md says
```

press looks for the `.p8` file named after the key ID in `account.toml`, unless `key` under
`[app_store_connect]` names another file. Nothing is there.

Copy the `.p8` to that path, from the Mac you downloaded it on: Apple lets you download it only
once. If the file is named for another key, check that `key_id` matches it.

## The file isn't an App Store Connect key

```text
press: ~/keys/widget.p8 isn't an App Store Connect key: it holds no PEM private key
```

The file `key` names isn't the `.p8` Apple gave you, or it was changed on the way. Copy the
original `.p8` again. A key from App Store Connect is a P-256 private key in a PEM file.

## notarytool can't sign in

```text
press: notarytool can't sign in with the App Store Connect key ABC123DEFG (no network fails the same way): …
```

Apple refused the key, or press couldn't reach Apple. notarytool says why after the colon.

| If | Then |
|---|---|
| This Mac is offline | Connect it, and run press again |
| The key was revoked in App Store Connect | Make a new team key, and update `account.toml` |
| `issuer` or `key_id` is wrong | Copy both again from Users and Access, Integrations |
| The key is an individual key | Make a team key: press signs in with the issuer ID |

## Apple refused the submission

```text
press: Apple's notary service refused submission 6f1c… (Invalid), as its log above says
```

Apple scanned what press sent and refused it. press prints the log Apple returned above this line,
and keeps it in the log of the run. The log names each file Apple refused, and why.

| If Apple's log says | Then |
|---|---|
| The signature has no secure timestamp | It was signed with `--dev`: run `press sign` without it |
| A file isn't signed, or lacks the hardened runtime | List that file as a part of the app in `.press.toml` |

press signs every part `.press.toml` lists, with the hardened runtime and a secure timestamp. A
file that comes out wrong is usually one `.press.toml` doesn't list.
[Mac apps](../mac-apps.md) shows how to list the parts of an app.

## Apple hasn't answered in about an hour

```text
press: Apple hasn't answered submission 6f1c… in about an hour
fix: xcrun notarytool wait 6f1c… … says when Apple has answered; running press again sends a new submission
```

press waits about an hour for Apple, then stops and exits 4. Nothing is wrong with the build: Apple
is slow, or the submission is held for a closer look.

Run the `notarytool wait` command from the fix line to see when Apple answers. Once it has, run
the same press command again. It sends a new submission.

## notarytool's wait failed

```text
press: notarytool's wait on submission 6f1c… failed after 12 seconds: …
fix: xcrun notarytool wait 6f1c… … says when Apple has answered; running press again sends a new submission
```

The wait ended long before its limit with no answer from Apple, most often because the network
dropped. The submission is still with Apple. Run the `notarytool wait` command in the fix line,
or run press again to send a new submission.

## keep says Apple hasn't notarised the build

```text
press: Apple hasn't notarised what's built in ~/Library/Caches/press/widget/work since it was last signed
fix: press notarise sends it
```

`keep` keeps only a build Apple notarised. Signing a part again forgets the notarisation, because
the signature Apple saw has changed. Run `press notarise`, then `press staple` and `press verify`
if the process holds them, then `press keep`.

## stapler couldn't staple the ticket

```text
press: stapler couldn't staple Apple's ticket to …/Widget.app: …
```

Apple accepted the app, but stapler couldn't fetch its ticket. Most often the ticket hasn't
reached the servers stapler asks yet. Wait a few minutes, then run `press staple` again.

## The app has no valid ticket stapled

```text
press: …/Widget.app has no valid ticket stapled: …
```

`press verify` checks the ticket before it asks Gatekeeper. The app has no ticket, or one for
another build of it. If `staple` didn't run, run `press staple`, then `press verify`. If the app
was signed again after it was notarised, notarise and staple it again.

## Gatekeeper doesn't accept the app

```text
press: Gatekeeper doesn't accept Widget.app, quarantined, as notarised: …
```

`press verify` marks a copy of the app as downloaded, the way a browser marks a file, then asks
Gatekeeper about it. The ticket checked out, but Gatekeeper refused the app for the reason after
the colon. Put right what the reason names. Then build the app again from `press build`, so press signs,
notarises and staples it afresh.

## Related

- [App Store Connect key: one key to notarise and upload](../app-store-connect-key.md)
- [Mac apps: every part signed, the whole app notarised](../mac-apps.md)
- [Troubleshooting](../troubleshooting.md)
