# Configuration: the four files and where they live

press reads four TOML files. One lives in the project and says what it ships. Three live in the
config folder and say who releases, how this Mac signs, and the processes projects pick.

## Where each file lives

```text
~/.config/press/
├── account.toml
├── machine.toml
└── processes.toml

acme/widget/
└── .press.toml
```

The config folder is `~/.config/press`, or the folder `PRESS_CONFIG_DIR` names. `.press.toml` sits
at the top of the project's repository, committed with the code it builds.

## What each file says

| File | What it says | Needed |
|---|---|---|
| [`.press.toml`](reference/press-toml.md) | What the project builds and ships, and its process | In a project |
| [`account.toml`](reference/account-toml.md) | Your team, the App Store Connect key and the tap | Always |
| [`machine.toml`](reference/machine-toml.md) | The signing keychain, the cache and the logs | No: every key has a default |
| [`processes.toml`](reference/processes-toml.md) | Named processes, each a set of workflows | Only if a project names one |

`account.toml` is the same on every Mac that releases. `machine.toml` holds what differs between
them. `processes.toml` serves every project that picks a process from it.

## Which commands read each

| Command | Reads |
|---|---|
| `press version`, `press help` | None |
| `press agent` | All four if they're there, and needs none |
| Any other block, run alone | `account.toml`, `machine.toml`, `.press.toml` |
| `press check`, `press run` | Those three, and `processes.toml` |
| `github-release`, `tap`, `testflight`, run alone | Those three, and `processes.toml` |

`press check` outside a project reads no `.press.toml`. A block that builds reads `.press.toml`
from the commit it builds, and a publishing block reads it from the tag too.

Because only the commands in the last two rows read `processes.toml`, a broken one never stops a
block such as `press sign --dev`.

## Read strictly

press reads each file strictly, and exits 3 if it refuses one. It refuses:

- an unknown key;
- a required key that's missing;
- a value of the wrong type.

The refusal names the file and the key:

```text
press: /Users/someone/widget/.press.toml: unknown key binary.target
```

`account.toml`, `machine.toml` and `processes.toml` must say `schema = 2` at the top. A
`.press.toml` says it too. One with no `schema` is schema 1, the older layout, which
[`.press.toml`](reference/press-toml.md) covers in a short section.

## Reference

- [`.press.toml`](reference/press-toml.md): every table and key of the project file
- [`account.toml`](reference/account-toml.md): `[apple]`, `[app_store_connect]` and `[tap]`
- [`machine.toml`](reference/machine-toml.md): `[signing]`, `[folders]` and `[fixes]`
- [`processes.toml`](reference/processes-toml.md): named processes, and the order rules
- [Environment](reference/environment.md): `PRESS_CONFIG_DIR` and the other variables press reads
