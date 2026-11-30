# `machine.toml`: how this Mac signs, and where it keeps releases

What can differ between Macs: the signing keychain, how press unlocks it, and the folders press
writes to. Every key has a default, so a Mac that keeps to them needs no file at all.

## Example

```toml
schema = 2

[signing]
keychain = "~/Library/Keychains/signing.keychain-db"
password_variable = "APPLE_SIGNING_PASSWORD"
password_file = "~/.config/press/signing.zsh"

[folders]
cache = "~/Library/Caches/press"
logs = "~/Library/Logs/press"

[fixes]
signing = "ask IT to reissue the signing keychain"
```

Every value here but `password_file` and `[fixes]` is the default.

The file lives in the config folder: `~/.config/press/machine.toml`, or the folder
`PRESS_CONFIG_DIR` names. Every command but `press version` and `press help` reads it, if it's
there. press reads the file strictly: it refuses an unknown key, or a value of the wrong type,
and names the key. A string, when given, can't be empty.

## Top-level keys

| Key | Type | Meaning |
|---|---|---|
| `schema` | integer | Required, and `2` |
| `[signing]` | table | The signing keychain, and its password |
| `[folders]` | table | The cache and logs folders |
| `[fixes]` | table | Your own fix lines |

Every table is optional. A path is absolute, or starts with `~/`.

## Signing keys

| Key | Type | Default | Meaning |
|---|---|---|---|
| `keychain` | string | `~/Library/Keychains/signing.keychain-db` | The signing keychain |
| `password_variable` | string | `APPLE_SIGNING_PASSWORD` | The variable that holds its password |
| `password_file` | string | none | A zsh file that sets that variable |

press unlocks the keychain with the password in `password_variable` first. If that variable is
unset, or its password fails, press sources `password_file` and tries the password it sets. The
keychain must be first on the keychain search list.

`password_variable` must be a valid variable name, such as `APPLE_SIGNING_PASSWORD`. press keeps
that variable out of the environment of every command it runs, so no build script sees it.

## Folder keys

| Key | Type | Default | Meaning |
|---|---|---|---|
| `cache` | string | `~/Library/Caches/press` | Work folders, kept releases, tap clones |
| `logs` | string | `~/Library/Logs/press` | A log of each run |

The cache holds a folder for each project, named after its `name`, with the work folder and the
kept releases in it. The tap clones live in its `taps` folder.

Each run writes a log beside what it says on screen:

| Run | Log |
|---|---|
| Of a version, given or built | `widget-1.4.0.log` |
| `press check` with no version, or sign or verify of a folder | Timestamped, such as `widget-check-20261130-143205.log` |

Every command of one release shares the log named for the version, `press check 1.4.0` among
them. A block that runs alone on what's built, such as `press notarise`, takes the version that's
built. Any other run gets a log named for the command and the time it began. Outside a project,
the name starts `press-` in place of the project name.

press prunes a log, and a kept release, once it's over 30 days old.

## Fix keys

| Key | Type | Default | Meaning |
|---|---|---|---|
| `signing` | string | the setup page | Said after a failure about the signing keychain or its identities |
| `app_store_connect` | string | the setup page | Said after a failure with the App Store Connect key |

press shows each on the `fix:` line of the failure, so a Mac can point at the way it's set up.
Unset, the fix links the page that sets the keychain or the key up. Set, your text takes the
place of that link. Where press has a fix of its own, it comes first, then yours after a
semicolon, so write yours as a clause in lower case. A closing full stop is dropped.

The App Store Connect key gets the setup page only when press can't read the key, or it isn't a
key. If App Store Connect or notarytool refuses to sign in, no setup page is linked. The fix is
your `app_store_connect` text, after press's own fix where it has one.

## Related

- [Configuration](../configuration.md)
- [Signing keychain: sign with no dialog, at the desk or over SSH](../signing-keychain.md)
- [Environment](environment.md)
