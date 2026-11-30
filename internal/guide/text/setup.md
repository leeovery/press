# Setting a Mac up for press

A Mac that releases needs the App Store Connect key, account.toml, a
signing keychain, and processes.toml for a project that names a process.
Set them up in this order, because each check needs what comes before it:
the key, then account.toml, then the keychain, then press check. Install
press first, with `brew install leeovery/tools/press`; it needs Xcode's
command-line tools, Xcode itself for an iPhone app, Go for a Go tool, and
gh signed in to GitHub.

## 1. The App Store Connect key

The person makes it: in App Store Connect, Users and Access, then
Integrations, a team key with Admin access. Apple lets them download its
.p8 once. Ask them for the key ID and the issuer ID the page shows, and
where the .p8 is. Then put it where press looks, named by the key ID, on
this Mac alone; never print it, copy it into another file, or commit it:

    mkdir -p ~/.appstoreconnect/private_keys
    mv ~/Downloads/AuthKey_ABC123DEFG.p8 \
      ~/.appstoreconnect/private_keys/

An individual key won't do: press signs in with the issuer ID, which only
a team key has. An App Store project needs Admin access, for Xcode's cloud
signing.

## 2. account.toml

You write it, in the config folder, from what the person tells you:

```toml account.toml
schema = 2

[apple]
team = "A1B2C3D4E5"

[app_store_connect]
key_id = "ABC123DEFG"
issuer = "00000000-0000-0000-0000-000000000000"

[tap]
url = "git@github.com:acme/homebrew-tap.git"
```

- team and key_id are 10 capital letters and digits; issuer is a
  lower-case UUID.
- `key = "<path>"` under [app_store_connect] names a .p8 elsewhere: by
  default press reads ~/.appstoreconnect/private_keys/AuthKey_<key_id>.p8.
- [tap] is only for a project that ships a formula or cask. The person
  creates the tap's repository, with a first commit: press refuses an
  empty one. press pushes to it as this
  Mac's git user, with the keys git already uses: no token. Formulas go in
  Formula/<token>.rb and casks in Casks/<token>.rb, unless `formula` or
  `cask` under [tap] says otherwise.
- [apple] takes developer_id and development, the kinds of identity press
  signs with, only if they aren't "Developer ID Application" and
  "Apple Development".

## 3. The signing keychain

press signs from a keychain of its own, apart from the login keychain,
which it unlocks with a password so codesign never shows a dialog.

The person does these, and tells you when they're done:

- creates the certificate, if the account has none: Developer ID
  Application, or Apple Development for an iPhone app. That needs the
  right role in the Apple Developer account;
- exports the Developer ID Application identity from Keychain Access as a
  .p12, with its private key, giving the .p12 a password; for an iPhone
  app, the Apple Development identity too, or only that;
- chooses the keychain's password, and writes it in the password file,
  signing.zsh in the config folder, ~/.config/press unless
  PRESS_CONFIG_DIR names another, a file of this one line:

    APPLE_SIGNING_PASSWORD='the-password-they-chose'

You write machine.toml, naming the password file, and make the file the
person's alone (`chmod 600 ~/.config/press/signing.zsh`). With
PRESS_CONFIG_DIR set, both go in that folder instead:

```toml machine.toml
schema = 2

[signing]
password_file = "~/.config/press/signing.zsh"
```

press tries the variable APPLE_SIGNING_PASSWORD first, then the file. With
the variable always set, machine.toml isn't needed. The keychain path, the
variable's name, and the cache and logs folders take keys under [signing]
and [folders], only if they aren't the defaults.

The commands that make the keychain take the passwords, so the person runs
them, in a terminal of their own. Give them these; the -s line must name
every keychain the line before it lists, after "$KC". For an iPhone app,
the person imports the Apple Development .p12 the same way, before the
last command, or only that one:

    source ~/.config/press/signing.zsh
    KC=~/Library/Keychains/signing.keychain-db
    security create-keychain -p "$APPLE_SIGNING_PASSWORD" "$KC"
    # Never lock it on a timer, or as the Mac sleeps
    security set-keychain-settings "$KC"
    security list-keychains -d user
    security list-keychains -d user -s "$KC" \
      ~/Library/Keychains/login.keychain-db
    read -rs P12_PASSWORD
    security import DeveloperID.p12 -k "$KC" \
      -P "$P12_PASSWORD" -T /usr/bin/codesign
    # For an iPhone app: its own .p12, its own password
    read -rs P12_PASSWORD
    security import AppleDevelopment.p12 -k "$KC" \
      -P "$P12_PASSWORD" -T /usr/bin/codesign
    security set-key-partition-list -S apple-tool:,apple: -s \
      -k "$APPLE_SIGNING_PASSWORD" "$KC"

- The keychain must be first on the search list, and hold exactly one
  valid identity of each kind press signs with, of the team account.toml
  names. After a renewal, the old identity is deleted.
- If press finds no valid identity on a new Mac, the intermediate
  certificate is missing: Developer ID G2 for Developer ID, Apple WWDR G3
  for Apple Development, from Apple's certificate authority page.
- If codesign says errSecInternalComponent, the person runs
  `security set-key-partition-list` again, as above.

## 4. press check

    press check

Outside a project, once the key and the keychain are right, it prints:

    the Mac
      signing keychain  opens, first on the search list
      Developer ID      Acme Ltd (A1B2C3D4E5)
      codesign          signs with it, asking nothing
      notarytool        signs in with App Store Connect key ABC123DEFG

Outside a project it checks Developer ID signing: on a Mac that ships only
iPhone apps, skip it, and run press check in the project instead.

## 5. GitHub, and processes.toml

- github-release and tap run gh: the person signs it in with
  `gh auth login`. `gh auth status` tells you whether they have.
- A project that names a process needs processes.toml: press agent process
  has one to start from.

## Another Mac

Copy account.toml and processes.toml as they are. The person copies the
.p8 into ~/.appstoreconnect/private_keys there. The keychain is made anew
on each Mac,
from the .p12, with its own password file, and machine.toml is each Mac's
own. Then press check there.

The pages behind this topic:
https://github.com/leeovery/press/blob/main/docs/app-store-connect-key.md
https://github.com/leeovery/press/blob/main/docs/signing-keychain.md
https://github.com/leeovery/press/blob/main/docs/reference/account-toml.md
https://github.com/leeovery/press/blob/main/docs/reference/machine-toml.md
