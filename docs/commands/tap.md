# `press tap`: your formula or cask pushed to the tap

Run it after the GitHub release is up, to push your formula or cask to your Homebrew tap with the
new version and sums. It also finishes a release whose push failed.

## Example

```bash
# Show what the push would change in the tap
press tap 1.4.0 --dry-run
# Push it
press tap 1.4.0
```

Among other lines, the dry run shows the change as a diff:

```text
Would push Formula/widget.rb at 1.4.0 to the tap, git@github.com:acme/homebrew-tap.git, changing:
    @@ -1,7 +1,7 @@
    -  version "1.3.2"
    +  version "1.4.0"
```

The push ends with this line:

```text
Pushed Formula/widget.rb at 1.4.0 to the tap, git@github.com:acme/homebrew-tap.git.
```

## Synopsis

```text
Usage: press tap <version> [--dry-run]
```

| Argument or flag | Meaning |
|---|---|
| `<version>` | The version to publish, such as `1.4.0`. Required |
| `--dry-run` | Say what would change in the tap, and push nothing |

## Details

press fills the template from the release's commit with the version and the sums. Then it
writes the whole file into its own clone of the tap, commits it as `Update widget formula to 1.4.0`, and
pushes. The clone lives in the cache, and press pushes as this Mac's git user, with no GitHub
token. `[tap] url` in `account.toml` names the tap.

The sums come from one of two places:

| If it runs | It takes the sums of |
|---|---|
| In a workflow, after `github-release` | The files `github-release` published |
| Alone | The files the tag's GitHub release serves |

Run alone, it needs the tag and a GitHub release that serves every file `github-release` uploads.
Until then it refuses, and names the command that uploads them. Only `--dry-run` gets past that:
it then shows the push as it would be once the files are up.

`press tap` refuses a project with no `[output.formula]` or `[output.cask]`, and an App Store
project. A pre-release, such as `1.4.1-rc.1`, leaves the tap as it is: press says so and exits 0.

## Rerun after a failure

Before each try, press fetches the tap and resets its clone to the default branch. What the tap
holds then decides the push:

| If the tap's file | press |
|---|---|
| Is the same as the filled one | Pushes nothing, and says the tap holds it already |
| Holds a newer version | Leaves it, because a later release superseded this one |
| Holds this version, but differs | Writes over it, and pushes |
| Holds an older version, or is missing | Writes it, and pushes |

If the tap moved on and rejects the push, press tries again from the fresh tip. It waits a second
or two between tries, up to 5 tries in all. It never merges or forces. Any other push failure
fails at once, and so does a question git would ask, such as for a passphrase.

A failure after the upload says `the release is uploaded, but the tap isn't told`. Its fix is
`press tap 1.4.0, run again, tells the tap`. Because press writes the whole file each time, a rerun
can't apply a change twice. [Finishing a release](../finishing-a-release.md) shows what to run at
each stage.

Each run writes to the release log. Its exit codes:

| Code | When |
|---|---|
| 0 | It's done |
| 1 | It failed or refused |
| 2 | The version is missing or malformed |
| 3 | A config file is wrong |
| 130 | You interrupted it |

## Related

- [`press github-release`](github-release.md) uploads the files the tap points at.
- [Homebrew: your tap updated on every release](../homebrew.md)
- [Finishing a release: rerun only what failed](../finishing-a-release.md)
- [All commands](../commands.md)
