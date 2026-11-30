# Troubleshooting: the Homebrew tap

These failures come from the tap block, which fills your formula or cask and pushes it to your
tap. press pushes from its own clone of the tap, in the cache, as this Mac's git user. The set-up
is on [Homebrew](../homebrew.md).

If the GitHub release went up and only the tap failed, press says so first:

```text
press: the release is uploaded, but the tap isn't told: …
fix: …; then press tap 1.4.0, run again, tells the tap
```

Fix what the rest of the message names, then run `press tap 1.4.0`. The release on GitHub is
complete, so nothing else needs to run again.

## account.toml has no [tap]

```text
press: ~/.config/press/account.toml has no [tap] saying which Homebrew tap to push to, and .press.toml ships a formula
fix: add [tap] to it, with url = "git@github.com:owner/homebrew-tap.git"
```

The project ships a formula or cask, so press needs to know the tap. Add `[tap]` with `url` to
`account.toml`. This exits 3.

## The template isn't in the commit

```text
press: 1a2b3c4 has no packaging/homebrew/widget.rb, the template of the formula press pushes to the tap
```

press fills the template from the commit it released, so the template must be committed. Commit
it at that path, or name its path with `template` under `[output.formula]` or `[output.cask]`. A
release that's tagged already keeps the commit it has: commit the template, then release the next
version.

## The template doesn't fill

```text
press: packaging/homebrew/widget.rb doesn't fill: it holds {{sha256_arm64}}, which isn't a placeholder press fills for this release
fix: the placeholders are {{sha256_darwin_amd64}}, {{sha256_darwin_arm64}}, {{version}}
```

`press check` fills the template before the tag, so these failures come early. The rest of the
message says what's wrong:

| If the message says | Then |
|---|---|
| `it has no {{version}}` | Add the line `  version "{{version}}"` |
| `which isn't a placeholder` | Use one the fix line lists |
| `it leaves … unused` | Put each sum where the sha256 of its archive goes |
| `it has no line 'class Widget < Formula'` | Add that line, as Homebrew needs it |

The version line must sit two spaces in, the way Homebrew writes it. A cask needs the line
`cask "widget" do` in place of the class line.

## ssh doesn't know the tap's host

```text
press: git can't reach the tap, git@github.com:acme/homebrew-tap.git: ssh doesn't know the tap's host, and can't ask whether to trust it, …
fix: run ssh -T git@github.com once in a terminal, and accept the host's key
```

press gives git no terminal, so ssh can't ask whether to trust a host it hasn't met. Run the
command in the fix line once, and answer yes.

## The tap's host took none of the keys

```text
press: git can't reach the tap, git@github.com:acme/homebrew-tap.git: the tap's host took none of the keys ssh offered: …
fix: load the key into the agent, as ssh-add --apple-use-keychain ~/.ssh/<key> does, or add this Mac's key to the account that can push to the tap
```

Either your key has a passphrase that ssh can't ask for, or the host knows none of your keys. This
often happens over SSH, or in a hook, where no agent holds the key.

| If | Then |
|---|---|
| The key has a passphrase | Load it with `ssh-add --apple-use-keychain` |
| The host doesn't know the key | Add the public key to the account that can push to the tap |

## git wants a credential

```text
press: git can't reach the tap, https://github.com/acme/homebrew-tap.git: git wants a credential, and can't ask for one, …
fix: set a credential helper that answers for the tap's host, as gh auth setup-git does
```

An `https://` tap URL needs a credential, and git can't ask for one. Run `gh auth setup-git`, or
use an ssh URL such as `git@github.com:acme/homebrew-tap.git` in `account.toml`.

## The tap moved on each time

```text
press: the tap, git@github.com:acme/homebrew-tap.git, moved on each of the 5 times press pushed Formula/widget.rb to it
```

Something else pushed to the tap each time press tried, such as another release at once. press
tries from the fresh tip up to 5 times, and never merges or forces. Run `press tap 1.4.0` again
once the other pushes have stopped.

## GitHub doesn't serve every file yet

```text
press: v1.4.0 doesn't serve widget_1.4.0_darwin_amd64.tar.gz, so the tap isn't told: the formula would point at files GitHub doesn't have
fix: press run publish 1.4.0 uploads the release and tells the tap
```

`press tap` run by itself reads the sums of what the GitHub release serves, so it needs every
file up first. Finish the upload with the command in the fix line, which runs `github-release`
before the tap.

The message may say `it isn't what its widget_1.4.0_checksums.txt lists`, naming your checksums
file. Then a file on GitHub is cut short, or from another build. Delete it with the
`gh release delete-asset` command in the fix line, and upload it again.

## The tap didn't change

Some runs push nothing, and say why in the log rather than fail:

| If press says | Then |
|---|---|
| `is a pre-release, so the tap isn't told` | Nothing: a pre-release never reaches the tap |
| `holds …, newer than 1.4.0` | Nothing: a later release is in the tap already |
| `holds Formula/widget.rb at 1.4.0 already` | Nothing: the tap has this exact file |

A tap file at the same version that differs from the template is written over and pushed.

## The tap names no default branch

```text
press: the tap, git@github.com:acme/homebrew-tap.git, names no default branch: its HEAD is no branch, as an empty repository's isn't
fix: push its first commit
```

The tap repository is empty. Push a first commit to it, such as a README, then run press again.

## The tap's clone won't reset

```text
press: the tap's clone, ~/Library/Caches/press/taps/homebrew-tap, cloned afresh, won't reset: …
fix: put right what git says, then remove ~/Library/Caches/press/taps/homebrew-tap, and press clones the tap again
```

press resets its clone to the tap before each push. When that fails, press clones the tap again
without asking, but only once. This message means the fresh clone failed too, so the cause is outside the
clone: git says what it is after the colon. Put that right first, then remove the folder. The
clone is press's own, so nothing of yours is lost.

## A file in the tap is in the way

```text
press: the tap's Formula/widget.rb is in the way: the tap holds widget as a formula, so it can't take it as a cask too
fix: remove Formula/widget.rb from the tap, if widget is no longer a formula
```

The tap holds the other kind of file under the same name. If the project now ships a cask in
place of a formula, remove the old file from the tap, as the fix line says. press also refuses to
write through a symbolic link in the tap: replace the link with the file itself.

## Related

- [Homebrew: your tap updated on every release](../homebrew.md)
- [Finishing a release: rerun only what failed](../finishing-a-release.md)
- [Troubleshooting](../troubleshooting.md)
