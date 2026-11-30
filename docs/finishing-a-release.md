# Finishing a release: rerun only what failed

When a release fails, you run again only the part that failed, and press picks up where it
stopped. Before the tag, nothing is public: fix the problem and run your release tool again.
After the tag, run the publishing workflow again, or only the failed block. A rerun never replaces a file
already published.

## Try it

If the tap push fails after the upload, press says so, and names the next command:

```text
press: the release is uploaded, but the tap isn't told: the tap, git@github.com:acme/homebrew-tap.git, moved on each of the 5 times press pushed Formula/widget.rb to it
fix: press tap 1.4.0, run again, tells the tap
```

See what a rerun would send, then run it:

```bash
# Say what publish would send, and send nothing
press run publish 1.4.0 --dry-run
# Run only the block that failed
press tap 1.4.0
```

Because the GitHub release is whole, the dry run says, after its header:

```text
v1.4.0 lists every asset already, so press would build and upload nothing: it never replaces a published build.
```

What to run depends on where the release stopped:

| If it failed | Run |
|---|---|
| Before the tag | Your release tool again |
| At `github-release` | `press run publish 1.4.0` |
| At `tap` | `press tap 1.4.0` |
| After the tag, before publish | `press run publish 1.4.0` |

Most refusals say the problem on the `press:` line, and the next step on the `fix:` line.

## What happens

- `github-release` uploads only the files the GitHub release doesn't list yet, so `press github-release 1.4.0` finishes a half-done upload.
- If the release lists some of the files, each must match the kept file by its sum, and no upload may be unfinished. If not, press refuses, and the fix gives the `gh release delete-asset` command.
- If the release lists every file, `github-release` uploads nothing, and hands `tap` the sums of the files GitHub serves.
- `tap` writes the whole formula or cask each time. If the tap holds that exact file already, nothing is pushed, and a tap on a newer version is left as it is.
- If the tap moved on, press tries the push again from the new tip, up to 5 tries in all. It never merges or forces.
- `press tap 1.4.0` run alone reads the sums of what GitHub serves, and refuses until the release serves every file.

## Good to know

- If `prepare` fails once its build has begun, press removes what that run built. If Apple hasn't answered within about an hour, press exits 4. The fix gives the `notarytool wait` command, and a rerun sends a new submission.
- If nothing kept fits the tag, publish builds the tag again, for example on another Mac. press refuses that if the GitHub release lists any of the files already, because a new build is signed anew.
- If your release tool only warns when its hook after the tag fails, run `press run publish 1.4.0` yourself.
- A pre-release, such as `1.4.1-rc.1`, never reaches the tap. The tap stays on the latest release.

## Reference

The exit code says what kind of failure it was:

| Code | Meaning |
|---|---|
| 1 | It failed |
| 2 | The command was wrong, such as `--dry-run` on a workflow that builds |
| 3 | A config file is wrong |
| 4 | Apple hasn't answered yet |
| 130 | You interrupted it |

| Page | What it covers |
|---|---|
| [`press github-release`](commands/github-release.md) | Uploads, and what it refuses |
| [`press tap`](commands/tap.md) | The push, and its retries |
| [`press run`](commands/run.md) | Workflows and `--dry-run` |
| [Troubleshooting](troubleshooting.md) | Each refusal, and its fix |

## Related

- [Before the tag: problems found while they're cheap](before-the-tag.md)
- [Homebrew: your tap updated on every release](homebrew.md)
- [Your release tool: two hooks run the whole release](release-tool.md)
