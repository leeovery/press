# `account.toml`: your team, the App Store Connect key and the tap

Facts about your Apple account and your Homebrew tap, the same on every Mac that releases.
Every command but `press version` and `press help` reads it.

## Example

```toml
schema = 2

[apple]
team = "A1B2C3D4E5"

[app_store_connect]
key_id = "ABC123DEFG"
issuer = "00000000-0000-0000-0000-000000000000"

[tap]
url = "git@github.com:acme/homebrew-tap.git"
```

The file lives in the config folder: `~/.config/press/account.toml`, or the folder
`PRESS_CONFIG_DIR` names. It's required. Without it, press says what to write.

press reads the file strictly: it refuses an unknown key, or a value of the wrong type, and names
the key. A string, when given, can't be empty. A path is absolute, or starts with `~/`.

## Top-level keys

| Key | Type | Meaning |
|---|---|---|
| `schema` | integer | Required, and `2` |
| `[apple]` | table | Required: your team |
| `[app_store_connect]` | table | Required: the key press signs in with |
| `[tap]` | table | Your Homebrew tap, if a project ships a formula or cask |

## Apple keys

| Key | Type | Default | Meaning |
|---|---|---|---|
| `team` | string | required | Your team ID |
| `developer_id` | string | `Developer ID Application` | The identity a Developer ID project signs with |
| `development` | string | `Apple Development` | The identity Xcode archives with |

`team` is 10 capital letters and digits. press checks every signature is of that team, and Xcode
archives for it.

`developer_id` and `development` each name a kind of identity. The kind is the text before the
`:` in the identity name, as in `Developer ID Application: Acme Ltd (A1B2C3D4E5)`. The signing
keychain must hold exactly one valid identity of each kind press signs with, and it must be of
`team`.

## App Store Connect keys

| Key | Type | Default | Meaning |
|---|---|---|---|
| `key_id` | string | required | The key ID |
| `issuer` | string | required | The issuer ID |
| `key` | string | see below | The `.p8` file |

`key_id` is 10 capital letters and digits, such as `ABC123DEFG`. `issuer` is a lower-case UUID,
as App Store Connect shows it.

Without `key`, press reads `~/.appstoreconnect/private_keys/AuthKey_<key_id>.p8`, where Apple's
own tools look. press notarises, archives, uploads to TestFlight and asks App Store Connect with
this key.

## Tap keys

| Key | Type | Default | Meaning |
|---|---|---|---|
| `url` | string | required | The git URL press clones the tap from |
| `formula` | string | `Formula/{token}.rb` | Where a formula lives in the tap |
| `cask` | string | `Casks/{token}.rb` | Where a cask lives in the tap |

`url` takes one of these forms:

- `git@<host>:<path>`
- `ssh://<host>/<path>`
- `https://<host>/<path>`
- an absolute path

The last part of the URL, less `.git`, names the clone press keeps of the tap in the cache. That
part takes only letters, digits, `.`, `_` and `-`. press pushes as this Mac's git user, with
the keys git already uses. A user and password in an `https` URL never show in what press prints.

`formula` and `cask` are paths inside the tap, with no `..` or glob. Each holds `{token}` once,
where the project's token goes, and the two can't name one file. A project with
`[output.formula]` or `[output.cask]` needs `[tap]`. Without it, press refuses the project at
`press check`, at `press run prepare`, and when the tap block runs.

## Related

- [Configuration](../configuration.md)
- [App Store Connect key: one key to notarise and upload](../app-store-connect-key.md)
- [Homebrew: your tap updated on every release](../homebrew.md)
