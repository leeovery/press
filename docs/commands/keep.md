# `press keep`: store the release until you publish it

Run it last before the tag, so the publishing blocks send exactly what was built and checked.

## Example

```bash
# Keep what's built, with the commit it came from
press keep
```

```text
== press keep, Mon Nov 30 14:32:41 2026, logged to /Users/someone/Library/Logs/press/widget-1.4.0.log
Kept in /Users/someone/Library/Caches/press/widget/1.4.0:
  built-by  20
  commit  41
  notarised  37
  widget_1.4.0_checksums.txt  198
  widget_1.4.0_darwin_amd64.tar.gz  2790144
  widget_1.4.0_darwin_arm64.tar.gz  2648064
```

Each line is a kept file and its size in bytes.

## Synopsis

```text
Usage: press keep
```

`press keep` takes no arguments and no flags. The version is the one the build was given.

## Details

press moves what's built into the cache, as the kept release for the version, at
`<cache>/<project>/<version>`. In it, press writes these records:

| File | What it holds |
|---|---|
| `commit` | The commit the release was built from |
| `notarised` | The submission Apple accepted, if anything was notarised |
| `included` | The sum of each `worktree_include` file a Developer ID build was given |
| `built-by` | The press version that built it |

What's kept depends on the project:

| Project | What's kept |
|---|---|
| Developer ID project | The archives and their sums |
| App Store project | The `.xcarchive` and the `.ipa` |

A release kept before for the same version is replaced. Then press prunes each kept release over
30 days old, and clears the work folder.

`press keep` refuses:

- a run outside a project;
- a work folder with nothing built, and names the command that builds it;
- a Developer ID build that Apple hasn't notarised since it was last signed;
- an App Store work folder with no archive;
- a build of HEAD, if HEAD moved since the build, or the checkout changed beyond the bookkeeping.

The last refusal stops your release tool from tagging a commit press didn't build. Its fix says to
undo any change, then release again.

Once it has kept the release, the work folder is empty, so a second `press keep` has nothing to
keep. `press keep` exits with:

| Code | When |
|---|---|
| 0 | It's done |
| 1 | It failed or refused |
| 2 | You gave it an argument |
| 3 | A config file is wrong, or `.press.toml` is missing |
| 130 | You interrupted it |

## Related

- [`press sum`](sum.md) writes the sums it keeps.
- [`press github-release`](github-release.md) and [`press testflight`](testflight.md) send the
  kept release.
- [Finishing a release: rerun only what failed](../finishing-a-release.md)
- [All commands](../commands.md)
