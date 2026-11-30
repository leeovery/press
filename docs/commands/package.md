# `press package`: makes the archives a release ships in

Run `press package` to pack what was built and checked into the archives `[package]` names, each
unpacked and checked again. What you upload is then known to open, signed and stapled, the way a
user unpacks it.

## Example

After `press verify`:

```bash
# Make the archives, and check each one
press package
```

```text
== press package, Mon Nov 30 10:32:05 2026, logged to /Users/someone/Library/Logs/press/widget-1.4.0.log
Packaged widget_1.4.0_darwin_arm64.tar.gz
Packaged widget_1.4.0_darwin_amd64.tar.gz
```

## Synopsis

```text
Usage: press package
```

`press package` takes no arguments and no flags. It works on what's built in the work folder.

## Details

The archive name in `[package]` decides how many archives there are:

| The name | press makes |
|---|---|
| Holds `{os}` and `{arch}` | One archive for each target |
| Holds neither | One archive for the whole release |

A name ending `.tar.gz` makes a tarball, and `.zip` a zip. At its top, each archive holds the
binary, named for the project as `widget`, and each app that ships as itself. An embedded
app is inside the binary already, so it isn't added.

A tarball is owned by root, with no Mac metadata and no time in its gzip header. Each file in it
keeps the modification time it was built with, so the same build makes the same tarball. A zip
leaves out resource forks, extended attributes and the quarantine flag. press then unpacks
each archive into the work folder, and checks it as a user gets it:

- The top holds exactly the binary and the apps, and nothing else.
- Each app and Mac binary passes the checks [`press verify`](verify.md) makes of a release: the
  signatures with their timestamp, the versions, the ticket and Gatekeeper.
- A Linux binary gets no signature or version check. A go one is checked by the build settings Go
  stamps in it.

These checks are a release's, so `press package` refuses a build signed with `--dev`. The
archives go in the work folder, and an archive of the same name made before is replaced.
`press sum` writes their sums next, and `press keep` keeps both.

press refuses an App Store project, which has no `package` block. The run logs to the log of the
version built. [Commands](../commands.md) lists the exit codes.

## Related

- [`press sum`](sum.md): the block after `package`.
- [Command-line tools: signed, notarised and packaged](../command-line-tools.md)
- [`.press.toml`](../reference/press-toml.md): every key of `[package]`.
