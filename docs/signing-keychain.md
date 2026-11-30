# Signing keychain: sign with no dialog, at the desk or over SSH

press signs from a keychain of its own, apart from your login keychain, and unlocks it with a
password you give it. Then codesign signs without a dialog. A release runs the same at your desk,
over SSH, or from your release tool's hooks. You set one up once on each Mac that signs.

## Try it

Export your Developer ID identity from Keychain Access as a `.p12` file, with its private key.
Then make the keychain where press looks for it, and set it up to stay open:

```bash
# The keychain press signs from by default
KC=~/Library/Keychains/signing.keychain-db
# Make it, locked by your own password
security create-keychain \
  -p "$APPLE_SIGNING_PASSWORD" "$KC"
# Never lock it on a timer or when the Mac sleeps
security set-keychain-settings "$KC"
# Put it first on the search list, login after
security list-keychains -d user -s "$KC" \
  ~/Library/Keychains/login.keychain-db
```

Import the identity, let codesign use its key with no dialog, and check:

```bash
# Import the identity, with its private key
security import DeveloperID.p12 -k "$KC" \
  -P "$P12_PASSWORD" -T /usr/bin/codesign
# Let Apple's tools use the key, asking nothing
security set-key-partition-list \
  -S apple-tool:,apple: -s \
  -k "$APPLE_SIGNING_PASSWORD" "$KC"
# Check this Mac signs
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

The last line needs the [App Store Connect key](app-store-connect-key.md).

A session over SSH, or a hook, may not have `APPLE_SIGNING_PASSWORD` set. A password file in
`machine.toml` gives press the password there:

```toml
schema = 2

[signing]
password_file = "~/.config/press/signing.zsh"
```

The file is a zsh file that sets the variable, with a line such as
`APPLE_SIGNING_PASSWORD='…'`. Make it readable by you only, with `chmod 600`.

## What happens

- press unlocks the keychain before it signs, with `APPLE_SIGNING_PASSWORD` first, then with the password file if the variable is missing or doesn't open it.
- press refuses a keychain that isn't first on the search list, because codesign finds its key there, whatever keychain press names.
- press signs with the one Developer ID Application identity in the keychain. It refuses none, or two, or one of a team other than the team in `account.toml`.
- An App Store project also needs one Apple Development identity of the same team, in the same keychain.
- `press check` signs a trial copy of a small program, and fails after 30 seconds. Over SSH, a dialog asking to use the key would otherwise hang the release.
- No command press runs inherits the password, and the log shows the unlock command without it.

## Good to know

- If codesign says `errSecInternalComponent`, the key still asks before codesign may use it. Run `security set-key-partition-list` again, and again after you import a renewed identity.
- When you renew an identity, delete the old one from the keychain. press signs with one identity of each kind, so two Developer ID identities stop every signing.
- The password stays out of every command line press runs: `security` reads it on its input.
- A `signing` line under `[fixes]` in `machine.toml` adds your own fix to every signing failure, such as where you keep the `.p12`.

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
