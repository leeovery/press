# Signing keychain: sign with no dialog, at the desk or over SSH

press signs from a keychain of its own, apart from your login keychain, and unlocks it with a
password you give it. Then codesign signs without a dialog. A release runs the same at your desk,
over SSH, or from your release tool's hooks. You set one up once on each Mac that signs.

## Try it

Before you start, write `account.toml` with your team and your
[App Store Connect key](app-store-connect-key.md): `press check` reads it first. Export your
Developer ID identity from Keychain Access as a `.p12` file, with its private key. The password
you give the `.p12` there is `P12_PASSWORD` below.

1. Choose a password for the keychain, and write it in a password file, such as
   `~/.config/press/signing.zsh`. press reads it if `APPLE_SIGNING_PASSWORD` is unset, or its password
   doesn't open the keychain, at your desk or over SSH. The file holds one line:

```zsh
APPLE_SIGNING_PASSWORD='choose-a-password'
```

2. Make the file yours only, and name it in `~/.config/press/machine.toml`:

```bash
# Let nobody else read the password
chmod 600 ~/.config/press/signing.zsh
```

```toml
schema = 2

[signing]
password_file = "~/.config/press/signing.zsh"
```

3. Load the password into this shell, and make the keychain where press looks for it:

```bash
# Set APPLE_SIGNING_PASSWORD here
source ~/.config/press/signing.zsh
# The keychain press signs from by default
KC=~/Library/Keychains/signing.keychain-db
# Make it, locked by that password
security create-keychain \
  -p "$APPLE_SIGNING_PASSWORD" "$KC"
# Never lock it on a timer or when the Mac sleeps
security set-keychain-settings "$KC"
```

4. Put the keychain first on the search list. The `-s` command replaces the whole list, so print
   it first. `create-keychain` has already added the new keychain there, so name every other
   path it shows after `"$KC"`:

```bash
# Show the keychains on the list now
security list-keychains -d user
# Put the signing keychain first, then the rest
security list-keychains -d user -s "$KC" \
  ~/Library/Keychains/login.keychain-db
```

5. Import the identity, and let codesign use its key with no dialog:

```bash
# Type the password you gave the .p12
read -rs P12_PASSWORD
# Import the identity, with its private key
security import DeveloperID.p12 -k "$KC" \
  -P "$P12_PASSWORD" -T /usr/bin/codesign
# Let Apple's tools use the key, asking nothing
security set-key-partition-list \
  -S apple-tool:,apple: -s \
  -k "$APPLE_SIGNING_PASSWORD" "$KC"
```

6. Check this Mac signs. `press check` passes once the keychain and the
   [App Store Connect key](app-store-connect-key.md) are both in place:

```bash
# Unlock the keychain and sign a trial copy
press check
```

Outside a project, `press check` prints these lines once the keychain is right:

```text
the Mac
  signing keychain  opens, first on the search list
  Developer ID      Acme Ltd (A1B2C3D4E5)
  codesign          signs with it, asking nothing
  notarytool        signs in with App Store Connect key ABC123DEFG
```

For an iPhone app, import your Apple Development `.p12` the same way, in step 5. Then run
`press check` in the App Store project, which checks that identity in place of the Developer ID.
If you ship only iPhone apps, import only the Apple Development `.p12`, and skip `press check`
outside a project: it checks the Developer ID.

## What happens

- press unlocks the keychain before it signs, with `APPLE_SIGNING_PASSWORD` first, then with the password file if the variable is missing or doesn't open it.
- press refuses a keychain that isn't first on the search list, because codesign finds its key there, whatever keychain press names.
- press signs with the one valid Developer ID Application identity in the keychain, and refuses none, more than one, or one of a team `account.toml` doesn't name.
- An App Store project signs with the one valid Apple Development identity instead, from the same keychain, to the same rules.
- `press check` fails a trial signing after 30 seconds, so a dialog nobody sees over SSH can't hang the release.
- No command press runs inherits the password, and the log shows the unlock command without it.

## Good to know

- If `press check` finds no valid identity on a new Mac, install the intermediate certificate it chains to, from Apple's certificate authority page. A Developer ID identity needs Developer ID G2, and Apple Development needs Apple WWDR G3.
- If codesign says `errSecInternalComponent`, the key still asks before codesign may use it. Run `security set-key-partition-list` again, and again after you import a renewed identity.
- When you renew an identity, delete the old one from the keychain. press counts only valid identities, so two of one kind stop signing while the old one is still valid.
- A `signing` line under `[fixes]` in `machine.toml` replaces the link to this page with your own fix. It shows on each failure about the keychain or its identities.

## Reference

| `[signing]` key | Default | Meaning |
|---|---|---|
| `keychain` | `~/Library/Keychains/signing.keychain-db` | The keychain press signs from |
| `password_variable` | `APPLE_SIGNING_PASSWORD` | The variable that holds the password |
| `password_file` | none | A zsh file that sets that variable |

- [`machine.toml`](reference/machine-toml.md): every key, with `[fixes]`
- [`press check`](commands/check.md): what each line means
- [Troubleshooting](troubleshooting.md): each signing failure, and its fix

## Related

- [Everyday builds: sign for your own Mac, offline](everyday-builds.md)
- [App Store Connect key: one key to notarise and upload](app-store-connect-key.md)
- [First release: set up a project and ship it](first-release.md)
