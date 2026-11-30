# Troubleshooting: GitHub releases

These failures come from `github-release`, after the tag, or from `press check` before it. press
uploads to the GitHub release your release tool made, on the repository the `origin` remote
names, and never replaces a file already there. [Finishing a release](../finishing-a-release.md)
says what to run once you've fixed the problem.

## No origin remote

```text
press: ~/Code/widget has no remote origin, so press can't tell which GitHub repository the release is in
fix: add it, as git remote add origin git@github.com:<owner>/<name>.git
```

press names the repository from `origin`, and reads no other remote. Add `origin`, pointing at the
project on GitHub.

## origin names no repository on GitHub

```text
press: origin is git@github-acme:acme/widget.git, which names no repository on GitHub, so press can't tell which the release is in
fix: give origin as GitHub's own URL, not an ssh host alias, as git remote set-url origin git@github.com:<owner>/<name>.git
```

press reads the repository from the URL itself, and doesn't look up host aliases in your ssh
config. Set `origin` to a `github.com` URL. If `origin` is on another host altogether, press says
`press publishes to GitHub`, because GitHub is the only host it uploads to.

## No GitHub release for the tag

```text
press: gh finds no GitHub release v1.4.0, which the release tool makes as it tags
fix: make it, as gh release create v1.4.0 --verify-tag -R acme/widget, then …; if GitHub has it already, gh auth status says whether gh is signed in
```

press uploads to a release your release tool makes as it tags, and makes none itself.

| If | Then |
|---|---|
| Your release tool makes no GitHub release | Have it make one, or run the command in the fix line |
| The release exists on GitHub | Run `gh auth status`: gh may not be signed in |

gh that isn't signed in can't see the release, so press reads that as no release. The end of the
fix line says so too.

## No tag

```text
press: no tag v1.4.0: press publishes a tagged release
fix: fetch the tags (git fetch --tags), or name a version that's tagged; …
```

Publishing reads the `.press.toml` of the tag, so the tag must be in this checkout. If another Mac
made it, fetch the tags. If the project changed its tag pattern since, publish from a checkout of
the tag.

## The release lists a file that isn't what's kept

```text
press: v1.4.0 lists widget_1.4.0_darwin_arm64.tar.gz already, and it isn't what's kept: press never replaces a published build
fix: where it's to go, gh release delete-asset v1.4.0 widget_1.4.0_darwin_arm64.tar.gz -R acme/widget, then …
```

The release lists some of the files already, and one of them has another sum than the kept file.
It came from another build, for example one made on another Mac. press uploads nothing beside it,
because the release would then mix two builds.

If the file on GitHub is wrong, delete it with the command in the fix line, then run the command
after it.

If the release already lists every file, press refuses nothing for the kept files. It uploads
nothing, and tells the tap the sums GitHub serves. It still checks each archive GitHub serves
against the checksums file there, as [the tap page](tap.md) explains.

## An upload never finished

```text
press: v1.4.0 lists widget_1.4.0_darwin_arm64.tar.gz as open, an upload never finished
fix: where it's to go, gh release delete-asset v1.4.0 widget_1.4.0_darwin_arm64.tar.gz -R acme/widget, then …
```

An earlier upload stopped partway, and GitHub holds only part of the file. Delete it with the
`gh release delete-asset` command in the fix line, then run publish again. press uploads only the
files the release lacks.

## Nothing kept fits, and the release has files already

```text
press: nothing kept fits v1.4.0, as …, and v1.4.0 lists widget_1.4.0_darwin_arm64.tar.gz already: a build made again is signed and notarised anew, so it can't be what's published
```

The kept release doesn't fit the tag, so press would build the tag again. A new build is signed
and notarised anew, so its files differ from those already on GitHub. The words after `as` say why
nothing fits, for example `… has no commit` if this Mac keeps no release of that version.

Publish from the Mac that built the release, where its kept release still fits. Otherwise delete
the files from the GitHub release with the fix line, and let press build and upload them all.

## The build made again doesn't fit either

```text
press: what press built again of v1.4.0 doesn't fit it either, as …
fix: check v1.4.0 still names the commit to release (git show -s v1.4.0), as it may have moved while press built it; …
```

press built the tag again, and the new build still doesn't fit it. This usually means the tag
moved while press built. Check what the tag names, then run publish again.

## The tag ships another way

```text
press: v1.4.0's .press.toml tags 1.4.0 as release/v1.4.0, HEAD's as v1.4.0: the tag pattern changed since that release
fix: publish it from a checkout of release/v1.4.0, whose .press.toml is the release's
```

Publishing reads the `.press.toml` of the tag, and HEAD has changed it since. Check out the tag the
fix line names, and publish from there.

If the project moved between a Developer ID project and an App Store project, press says
`the route changed since that release`. The fix is the same: publish from a checkout of the tag.

If the tag's `.press.toml` doesn't take the workflow you ran, press says
`press can't publish v1.4.0 with publish`. The fix names the blocks to run by themselves.

## Related

- [Finishing a release: rerun only what failed](../finishing-a-release.md)
- [Your release tool: two hooks run the whole release](../release-tool.md)
- [Troubleshooting](../troubleshooting.md)
