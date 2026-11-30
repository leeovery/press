# App Store Connect key: one key to notarise and upload

One App Store Connect team key signs press in to Apple for everything it sends. The `.p8` file
notarises Mac software, uploads iPhone builds to TestFlight and finds your app in App Store
Connect. You name it once in `account.toml`, the same on every Mac, with no keychain profile and
no other tool to set up.

## Try it

In App Store Connect, open Users and Access, then Integrations. Make a team key there with Admin
access. Download its `.p8` file, and note the key ID and the issuer ID the page shows.

```bash
# Put the key where press looks for it
mkdir -p ~/.appstoreconnect/private_keys
mv ~/Downloads/AuthKey_ABC123DEFG.p8 \
  ~/.appstoreconnect/private_keys/
```

Name the key in `~/.config/press/account.toml`:

```toml
schema = 2

[apple]
team = "A1B2C3D4E5"

[app_store_connect]
key_id = "ABC123DEFG"
issuer = "00000000-0000-0000-0000-000000000000"
```

Then check the key signs in. `press check` passes once the key and the
[signing keychain](signing-keychain.md) are both in place:

```bash
# Sign in to Apple with the key
press check
```

Outside a project, or in a Developer ID project that notarises, `press check` prints this line
among others:

```text
the Mac
  notarytool        signs in with App Store Connect key ABC123DEFG
```

In an App Store project, it prints `App Store key` and
`ABC123DEFG signs in to App Store Connect` instead.

## What happens

- press reads the key from `~/.appstoreconnect/private_keys/AuthKey_ABC123DEFG.p8`, named by the key ID, unless `key` names another file.
- `press notarise` hands notarytool the key file, the key ID and the issuer, so you never run `notarytool store-credentials`.
- In an App Store project, Xcode signs in with the same key to update the provisioning profile, sign in the cloud and upload.
- press asks App Store Connect itself to find the app by bundle ID, and to follow Apple's processing of each upload.
- press makes a new sign-in token from the key whenever it needs one, so there's nothing to log in to or refresh.
- `press check` proves the key signs in before a release needs it: through notarytool, or in an App Store project through App Store Connect.

## Good to know

- An App Store project needs a key with Admin access. Xcode's cloud signing makes the distribution certificate, and a key with App Manager access can't.
- Use a team key, not an individual key. press signs in with the issuer ID, which only a team key has.
- If App Store Connect refuses the key, check that the key is still active and that this Mac's clock is right. Apple accepts a sign-in token only while it's live by that clock.
- Apple lets you download a `.p8` only once. Copy it to each Mac that releases, and keep `account.toml` the same on each.

## Reference

| `[app_store_connect]` key | Meaning |
|---|---|
| `key_id` | The key ID: 10 capital letters and digits |
| `issuer` | The issuer ID: a lower-case UUID |
| `key` | The `.p8` file elsewhere: absolute, or from `~/` |

- [`account.toml`](reference/account-toml.md): every key
- [`press notarise`](commands/notarise.md) and [`press testflight`](commands/testflight.md): what each sends
- [Troubleshooting](troubleshooting.md): each refusal, and its fix

## Related

- [Signing keychain: sign with no dialog, at the desk or over SSH](signing-keychain.md)
- [TestFlight: iPhone builds uploaded after the tag](testflight.md)
- [Command-line tools: signed, notarised and packaged](command-line-tools.md)
