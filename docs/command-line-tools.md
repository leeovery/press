# Command-line tools: signed, notarised and packaged

press builds your tool for each Mac chip, signs every binary with your Developer ID, and has Apple
notarise them. It then packs an archive for each chip and writes their sums, ready for a GitHub
release and a Homebrew formula. You'd want this for a tool your users download, or install with
`brew`.

## Try it

Say what to build, in `.press.toml`:

```toml
schema = 2
name = "widget"
process = "go-tool"

[binary]
kind = "go"
identifier = "com.acme.widget"
targets = ["darwin/arm64", "darwin/amd64"]
build = """
go build -trimpath \
  -ldflags "-X main.version={version}" \
  -o {out} ./cmd/widget"""
version = "widget version {version}"

[package]
name = "widget_{version}_{os}_{arch}.tar.gz"
checksums = "widget_{version}_checksums.txt"

[output.formula]
```

The `go-tool` process is the one on [Processes](processes.md). The formula needs a template too,
which [Homebrew](homebrew.md) shows.
`version_flags` is `--version` unless given, so `widget --version` must print exactly
`widget version 1.4.0`.

Then check it, and build the release:

```bash
# Check this Mac and the project are ready
press check 1.4.0
# Build, sign, notarise and keep 1.4.0
press run prepare 1.4.0
```

Among other lines, the run prints these:

```text
Built widget for darwin/arm64
Built widget for darwin/amd64
Signed widget for darwin/arm64
Signed widget for darwin/amd64
Verified widget for darwin/arm64
Verified widget for darwin/amd64
Packaged widget_1.4.0_darwin_arm64.tar.gz
Packaged widget_1.4.0_darwin_amd64.tar.gz
Summed into widget_1.4.0_checksums.txt
```

## What happens

- press runs `build` once for each target in a fresh worktree, and a go build gets `GOOS`, `GOARCH` and `CGO_ENABLED` to match.
- Go stamps each binary with the commit it was built from, and press refuses one built from another commit, or with changes beside it.
- `sign` signs each Mac binary as `identifier`, with the hardened runtime and a secure timestamp from Apple.
- `notarise` sends both binaries to Apple in one submission, and `staple` staples nothing, because a bare binary can't hold a ticket.
- `verify` runs only the binary for this Mac's chip, which must print `version`, filled with the version you gave.
- `package` puts each binary in an archive of its own and checks it unpacked, then `sum` writes the sums into `checksums`.

## Good to know

- The other Mac binary isn't run. press checks the chip it's built for. A go binary also carries build info, which must name the commit and the target, and match the binary that ran.
- `kind = "other"` takes a build in any language. press checks the chip each Mac binary is built for, and runs the one for this Mac to read the version. A Linux one is checked only for being there.
- A formula takes `{os}` and `{arch}` in the archive name, and both Mac targets. `linux/amd64` and `linux/arm64` build and ship on the GitHub release, unsigned.
- Without `checksums`, each archive gets a `.sha256` of its own, which press keeps but never uploads.

## Reference

| Key | Meaning |
|---|---|
| `kind` | `go` or `other` |
| `identifier` | What each Mac binary is signed as |
| `targets` | `darwin/arm64`, `darwin/amd64`, and the two `linux` ones |
| `build` | The command, with `{version}`, `{out}`, `{os}`, `{arch}` |
| `version` | What the binary prints, run with `version_flags`, `--version` unless given |
| `tags`, `cgo` | A go build: its tags, and cgo on or off |
| `[package] name` | The archive, `.tar.gz` or `.zip` |
| `[package] checksums` | The sums file, uploaded beside the archives |

Every key, and the rest of the placeholders, are on [`.press.toml`](reference/press-toml.md).

## Related

- [Homebrew: your tap updated on every release](homebrew.md)
- [Mac apps: every part signed, the whole app notarised](mac-apps.md)
- [Everyday builds: sign for your own Mac, offline](everyday-builds.md)
