# Environment: the variables press reads, and the hooks

The environment variables press reads, what it changes for the commands it runs, and how a
release tool hands it the version.

## Example

```bash
# Read the config from another folder
export PRESS_CONFIG_DIR=~/acme/press
# Unlock the signing keychain with no file
export APPLE_SIGNING_PASSWORD='the-password'
# Check this Mac with both in place
press check
```

## Variables press reads

| Variable | Meaning |
|---|---|
| `PRESS_CONFIG_DIR` | The config folder, in place of `~/.config/press` |
| `APPLE_SIGNING_PASSWORD` | The signing keychain password |
| `HOME` | Your home folder, which `~/` in a config path stands for |
| `PATH` | Where press finds the tools it runs |
| `TMPDIR` | Where press makes some scratch folders |
| `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY` | The proxy for App Store Connect |

`PRESS_CONFIG_DIR` may start with `~/`. press reads `account.toml`, `machine.toml` and
`processes.toml` from that folder.

`APPLE_SIGNING_PASSWORD` is the default name. `password_variable` in
[`machine.toml`](machine-toml.md) names another. press tries the variable first, then the
password file. It keeps the variable out of every command it runs.

`TMPDIR` holds the scratch folders of `press check`, the Gatekeeper check and the TestFlight
upload. A build uses the work folder instead. press talks to the App Store Connect API itself,
through the proxy those variables name, in upper or lower case.

press reads no other variable. The version comes only from the command line, and press reads
no variable a release tool sets. `github-release` runs `gh`, which uses its own login, or
`GH_TOKEN` from the environment press passes on.

## Variables press sets

Every command press runs inherits its environment, less the signing password. A few commands get
changes of their own:

| Command | What press changes |
|---|---|
| A build command | Sets `GOFLAGS` empty and `GOWORK=off` |
| A `kind = "go"` build | Also sets `GOOS`, `GOARCH` and `CGO_ENABLED` |
| xcodebuild | Puts `/usr/bin`, `/bin`, `/usr/sbin` and `/sbin` first on `PATH` |
| git | Sets `LC_ALL=C`, so press reads git's words in English |
| git, on the tap clone | Keeps out `GIT_*`, except those that reach the remote |
| tar | Sets `COPYFILE_DISABLE=1`, so no `._` files reach an archive |
| The binary, run for its version | Only `PATH=/usr/bin:/bin` and a scratch `HOME` |

A go build also empties `GOEXPERIMENT`, `GOAMD64`, `GOARM64` and `GOFIPS140`, so the Mac's own Go
settings don't shape the release. press refuses to build if `go env -w` set `GOFLAGS`, or any of
these to other than its default.

On the tap clone, git still inherits the variables that shape how it reaches the remote. These
include `GIT_SSH_COMMAND` and `GIT_ASKPASS`, and those that start `GIT_CONFIG_`, `GIT_SSL_` or
`GIT_TRACE`. Any other `GIT_*` never reaches it, such as `GIT_DIR` from a git hook that runs
press.

## Hooks in a release tool

A release tool hands press the version as an argument. With
[mint](https://github.com/leeovery/mint), the hooks go in `.mint.toml`:

```toml
[release.hooks]
preflight = ['press check "$MINT_NEW_VERSION"']
pre_tag = ['press run prepare "$MINT_NEW_VERSION"']
post_release = [
  'press run publish "$MINT_NEW_VERSION"',
]
```

mint runs each hook with `sh -c`, so the shell fills `$MINT_NEW_VERSION` before press starts.
press reads no `MINT_*` variable itself. Any other release tool calls the same three commands
with its own version.

The GitHub release is needed only if the process runs `github-release` or `tap`. An App Store project
publishes with `testflight`, and needs no GitHub release.

| Hook | Command | Runs |
|---|---|---|
| Early | `press check <version>` | Before anything changes |
| Before the tag | `press run prepare <version>` | Last, before the tag |
| After the tag | `press run publish <version>` | Once the tag, and any GitHub release, exist |

## Related

- [Your release tool: two hooks run the whole release](../release-tool.md)
- [Configuration](../configuration.md)
- [`machine.toml`](machine-toml.md)
