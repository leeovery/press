# Troubleshooting: the signing keychain and identities

These failures come from the signing keychain, or from the identities in it. press checks both
first, so `press check` shows them before any build. The set-up itself is on
[Signing keychain](../signing-keychain.md).

Each of these failures ends with a `fix:` line. Unless you give your own, it points at the
[Signing keychain](../signing-keychain.md) page. A `signing` line under `[fixes]` in
`machine.toml` puts your own fix there, such as the script that sets up your Macs. These pages
show that fix as `…`.

## No signing keychain at the path

```text
press: there's no signing keychain at ~/Library/Keychains/signing.keychain-db
fix: …
```

press found no keychain at the path it signs from. That path is the default, unless `keychain`
under `[signing]` in `machine.toml` names another.

If you haven't made the keychain yet, make it as [Signing keychain](../signing-keychain.md)
shows. If it lives somewhere else, name its path in `machine.toml`.

## The password isn't set

```text
press: APPLE_SIGNING_PASSWORD isn't set, so the signing keychain can't be unlocked
fix: …
```

press found the password in neither the variable nor a password file. If `machine.toml` names a
password file, the message adds `nor in` and the path, straight after `isn't set`.

This happens most often in a release tool's hook, or over SSH, where the variable you set in your
own shell isn't passed on. Write the password in a password file, and name it as `password_file`
under `[signing]` in `machine.toml`. press reads the file if the variable is unset, or its password doesn't open the keychain.

If the file is named already, check that it exists at that path, because a missing file gives the
same message. Then check that it's a zsh file that sets the variable, such as
`APPLE_SIGNING_PASSWORD='choose-a-password'`. press sources it with zsh.

## The keychain doesn't open with the password

```text
press: the signing keychain doesn't open with APPLE_SIGNING_PASSWORD, the environment's or the file's
fix: …
```

press tried the variable, then the password file, and neither unlocked the keychain. One of them
holds the wrong password, or an old one.

Check the password by hand. This command asks for it, and fails if it's wrong:

```bash
# Unlock the keychain with the password typed
security unlock-keychain \
  ~/Library/Keychains/signing.keychain-db
```

If the password you type works, correct the variable or the file to match it.

## The keychain isn't first on the search list

```text
press: the signing keychain isn't first on the keychain search list, where codesign finds its key whatever --keychain names
fix: …
```

codesign looks for the private key along the search list, whichever keychain press names. So
press refuses to sign unless the signing keychain comes first.

Print the list, then set it again with the signing keychain first. The `-s` command replaces the
whole list, so name every keychain the first command shows:

```bash
# Show the keychains on the list now
security list-keychains -d user
# Put the signing keychain first, then the rest
security list-keychains -d user -s \
  ~/Library/Keychains/signing.keychain-db \
  ~/Library/Keychains/login.keychain-db
```

Some installers rewrite the list. If this comes back, check the list after you install software
that adds a keychain.

## No valid identity to sign with

```text
press: the signing keychain has no valid Developer ID Application identity to sign with
fix: …
```

press counts only identities that macOS calls valid: a certificate with its private key, trusted
up to Apple. An App Store project needs an `Apple Development` identity instead.

This command lists the valid identities, the way press counts them:

```bash
# List the identities codesign may use
security find-identity -v -p codesigning \
  ~/Library/Keychains/signing.keychain-db
```

| If | Then |
|---|---|
| The list is empty | Import your `.p12`, with its private key |
| A Developer ID identity shows only without `-v` | Install the Developer ID G2 intermediate certificate |
| An Apple Development identity shows only without `-v` | Install the Apple WWDR G3 intermediate certificate |
| The certificate has expired | Make a new one, and import it |

`account.toml` can rename the kind with `developer_id` or `development` under `[apple]`. Those
names must match the start of the identity.

## More than one valid identity

```text
press: the signing keychain has 2 valid Developer ID Application identities, and press signs with one
fix: remove all but one from it; …
```

press signs with exactly one identity of each kind, so it never guesses. This usually follows a
renewal: the old identity stays valid until it expires.

Find the SHA-1 of the old one with the `security find-identity` command above, then delete it:

```bash
# Delete the identity with this SHA-1
security delete-identity -Z <SHA-1> \
  ~/Library/Keychains/signing.keychain-db
```

## The identity is of another team

```text
press: the signing keychain's Developer ID Application identity, Developer ID Application: Other Ltd (F6G7H8I9J0), is of team F6G7H8I9J0, not A1B2C3D4E5, as account.toml says
fix: …
```

The certificate belongs to a team other than the one `team` under `[apple]` names in
`account.toml`. Import the identity of the team you release for, or correct `team`.

## A trial signing waits on a dialog

```text
press: codesign didn't sign a trial copy with Developer ID Application: Acme Ltd (A1B2C3D4E5) within 30 seconds: macOS is likely asking on the Mac's screen to let codesign use the signing keychain's key
fix: security set-key-partition-list lets it, with no dialog; …
```

`press check` signs a copy of a small program to prove signing asks nothing. Here macOS is asking
whether codesign may use the key. Nobody answers, most often because the session is over SSH.

Let Apple's tools use the key with no dialog. The command needs the password in this shell, so
source the password file first. If you leave out `-k` and its value, security asks for it instead:

```bash
# Set APPLE_SIGNING_PASSWORD here
source ~/.config/press/signing.zsh
# Let codesign use the key, asking nothing
security set-key-partition-list \
  -S apple-tool:,apple: -s \
  -k "$APPLE_SIGNING_PASSWORD" \
  ~/Library/Keychains/signing.keychain-db
```

## codesign says errSecInternalComponent

```text
press: codesign can't use the Developer ID Application: Acme Ltd (A1B2C3D4E5) key in the signing keychain (errSecInternalComponent): its partition list likely doesn't let codesign use it with no dialog, which a session over SSH can't show
fix: security set-key-partition-list lets it; …
```

This is the same problem as the dialog above, said by codesign at once. Run the
`security set-key-partition-list` command above. Run it again after you import a renewed
identity, because each new key starts without it.

If the same words come during a release, from `codesign couldn't sign`, the keychain may also have
locked again. Run press again: it unlocks the keychain first.

## No entitlements at the path

```text
press: there are no entitlements at entitlements/widget.plist for dist/Widget.app
fix: .press.toml gives the entitlements file's path in the repository: put the file there, or give the path it's at
```

`.press.toml` names an entitlements file that isn't there. A release reads it from the fresh
worktree of the commit it builds, so the file must be committed. Commit the file, or correct the
path.

## Related

- [Signing keychain: sign with no dialog, at the desk or over SSH](../signing-keychain.md)
- [Everyday builds: sign for your own Mac, offline](../everyday-builds.md)
- [Troubleshooting](../troubleshooting.md)
