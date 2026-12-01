# `press github-release`: the kept release uploaded to GitHub

Run it after the tag to put the archives and their sums on the GitHub release your release tool
made. It also finishes an upload that stopped partway.

## Example

```bash
# Say what would go up, and send nothing
press github-release 1.4.0 --dry-run
# Upload it
press github-release 1.4.0
```

Among other lines, the dry run lists each file with its size in bytes:

```text
Would upload to v1.4.0:
  widget_1.4.0_checksums.txt  198
  widget_1.4.0_darwin_arm64.tar.gz  2648064
  widget_1.4.0_darwin_amd64.tar.gz  2790144
```

The upload ends with this line:

```text
Uploaded widget_1.4.0_checksums.txt, widget_1.4.0_darwin_arm64.tar.gz, widget_1.4.0_darwin_amd64.tar.gz to v1.4.0
```

## Synopsis

```text
Usage: press github-release <version> [--dry-run]
```

| Argument or flag | Meaning |
|---|---|
| `<version>` | The version to publish, such as `1.4.0`. Required |
| `--dry-run` | Say what would go up or be built again, and send nothing |

## Details

press uploads to the repository the git remote `origin` names, through `gh`. The release must be
tagged, and must have a GitHub release: your release tool makes it as it tags. press uploads the
`checksums` file, if `[package]` names one, then each archive. A `.sha256` file stays in the kept
release.

Before it uploads, press reads the tag's `.press.toml` and checks the kept release fits the tag. If
nothing kept fits, press builds the tag again with the build workflow, for example on a Mac that
didn't build it. A tag with no `.press.toml` can't be built again. Nor can a project whose
`.press.toml` at HEAD has no build workflow: build the tag with its blocks run alone, then publish it.

press never replaces a file the GitHub release lists already. What it does depends on what the
release lists:

| If the release lists | press |
|---|---|
| None of the files | Uploads them all, building the tag again if nothing kept fits |
| Some of them | Uploads the rest, if each listed file is the kept one |
| Every file | Uploads nothing, and builds nothing |
| A file whose upload never finished | Refuses |

If the release lists some files, press checks each one against the kept release by its sum, and
refuses one that differs. It refuses too if nothing kept fits, because a build made again is signed
and notarised anew. Each refusal gives the `gh release delete-asset` command for the file, then the
command to run again.

If the release lists every file, the kept release can't make press refuse. If `[package]` names a
`checksums` file, press checks each archive GitHub serves against it. press says if a kept archive
differs, and hands the tap the sums of the files GitHub serves. After an upload, press checks GitHub
lists each file whole, at the size kept.

`--dry-run` works before the tag too. It then says what would go up once the tag and the GitHub
release exist. `press github-release` refuses an App Store project, which `press testflight` sends.

## Rerun after a failure

If an upload stops partway, the fix says
`press github-release 1.4.0, run again, finishes the release`. The rerun uploads only what the release doesn't list yet. If a file's upload never
finished, the rerun first refuses, with the `gh release delete-asset` command for that file. In a
workflow, the fix names `press run publish 1.4.0` instead. [Finishing a
release](../finishing-a-release.md) shows what to run at each stage.

Each run writes to the release log. Its exit codes:

| Code | When |
|---|---|
| 0 | It's done |
| 1 | It failed or refused |
| 2 | The version is missing or malformed |
| 3 | A config file is wrong |
| 4 | Apple didn't answer a notarisation of a build made again |
| 130 | You interrupted it |

## Related

- [`press tap`](tap.md) pushes the formula or cask once the files are up.
- [`press keep`](keep.md) keeps what this uploads.
- [Finishing a release: rerun only what failed](../finishing-a-release.md)
- [All commands](../commands.md)
