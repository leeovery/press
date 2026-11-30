# `press sum`: the SHA-256 sums of your archives

Run it to write the sums file your users check a download against, after `press package` and before
`press keep`.

## Example

```bash
# Sum the archives package made
press sum
```

```text
== press sum, Mon Nov 30 14:32:05 2026, logged to /Users/someone/Library/Logs/press/widget-1.4.0.log
Summed into widget_1.4.0_checksums.txt
```

The file holds one line an archive, in the form `shasum -a 256 -c` reads:

```text
5f0c…e21a  widget_1.4.0_darwin_amd64.tar.gz
9b7d…04c3  widget_1.4.0_darwin_arm64.tar.gz
```

## Synopsis

```text
Usage: press sum
```

`press sum` takes no arguments and no flags. The version is the one the build was given.

## Details

press sums the archives `[package] name` names, for the version that was built. It reads them from
the work folder, and writes the sums beside them.

| If `[package]` has | press writes |
|---|---|
| `checksums` | One file with every sum, named by `checksums` |
| No `checksums` | A `.sha256` file for each archive |

The run says `Summed each archive into its .sha256` in the second case. `github-release` uploads a
`checksums` file, but never a `.sha256`: those stay in the kept release.

`press sum` works on what's built, with the config of the commit that was built. It refuses:

- a run outside a project;
- an App Store project, because App Store Connect checks the upload itself;
- a work folder with nothing built, and names the command that builds it.

A missing archive fails the run: run `press package` first. Once `press keep` has run, the work
folder is cleared, so `press sum` has nothing to sum. A rerun writes the file again, whole.

It writes to the release log, which every block of the release shares. `press sum` exits with:

| Code | When |
|---|---|
| 0 | It's done |
| 1 | It failed or refused |
| 2 | You gave it an argument |
| 3 | A config file is wrong, or `.press.toml` is missing |
| 130 | You interrupted it |

## Related

- [`press package`](package.md) makes the archives it sums.
- [`press keep`](keep.md) keeps the archives and the sums.
- [Command-line tools: signed, notarised and packaged](../command-line-tools.md)
- [All commands](../commands.md)
