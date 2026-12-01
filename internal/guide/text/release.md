# A release: the hooks, prepare and publish

The person's release tool still bumps the version, writes the changelog,
commits, tags, pushes and makes the GitHub release. It calls press from
three hooks, each given the version as an argument: press reads no
variable a release tool sets.

    press check "$VERSION"          early, before anything changes
    press run prepare "$VERSION"    the last command before the tag
    press run publish "$VERSION"    once the tag and the GitHub release exist

## The hooks in mint

With mint, they go in .mint.toml. mint runs each with `sh -c`, so the
shell fills $MINT_NEW_VERSION before press starts:

```toml .mint.toml
[release.hooks]
preflight = ['press check "$MINT_NEW_VERSION"']
pre_tag = ['press run prepare "$MINT_NEW_VERSION"']
post_release = [
  'press run publish "$MINT_NEW_VERSION"',
]
```

- mint commits .mint.toml, the changelog and its version_file between
  prepare and the tag, so list them in .press.toml's bookkeeping:
  `bookkeeping = ["CHANGELOG.md", ".mint.toml", "VERSION"]`, VERSION
  being the version_file. If that file holds more than the version, list
  it as `{ path, line }` with the version_pattern as the line, where the
  pattern holds {version} once with text beside it.
- List .mint.toml even if past release commits never touched it. On a
  release the person attends, mint makes a commit that holds only it
  ("release-notes path answers") whenever its exclusion check records an
  answer: after pre_tag, so after prepare, and before the tag. Left out, it
  makes publish build the tag again after the push.
- Keep prepare the last pre_tag command: a command after it whose files
  mint commits makes publish build the tag again, and one before it that
  leaves files makes prepare refuse the checkout.
- Keep mint's publish on when the process runs github-release or tap: it
  makes the GitHub release press uploads to.
- mint tags v{version}, the default tag pattern. A project with another
  tag pattern needs the release tool to make that tag.
- mint only warns when post_release fails: run press run publish
  <version> by hand then.

## Without a release tool

Any other release tool runs the same three commands in the same places. A
person with none may keep a short script that does what a release tool
does around press's hooks, and nothing more: it builds, signs and uploads
nothing itself. It assumes the default tag pattern, v{version}. Save it
as release, executable, and run ./release 1.4.0:

    #!/bin/sh
    set -e
    v="$1"
    # Check the Mac, the config and the checkout
    press check "$v"
    # Build, sign, notarise and keep
    press run prepare "$v"
    # Tag, push, and make the GitHub release
    git tag -a "v$v" -m "v$v"
    git push origin HEAD "v$v"
    gh release create "v$v" --verify-tag --notes-from-tag
    # Upload the release, then tell the tap
    press run publish "$v"

Running it tags and publishes: write it, but run it only when the person
asks for a release.

## What prepare does

prepare is the workflow that builds and keeps. Before its first block it
checks what every workflow of the process needs, publishing included, so
a GitHub or tap problem stops the release before the tag. Then it builds
HEAD, or the ref given after the version, in a fresh worktree of that one
commit, with that commit's .press.toml:

- it refuses a checkout with changes beyond the bookkeeping, and a tag
  already made, but for an App Store project's tag at HEAD;
- in a Developer ID project the blocks sign, notarise, check and package
  what's built; in an App Store project Xcode archives it, and may create
  certificates and profiles in the account with the App Store Connect
  key. keep stores it in the cache with its commit;
- if a block fails once the build began, press removes what that run
  built, and nothing is public: fix it, and run the release tool again.

## What publish does

publish reads the tag's .press.toml, and checks its workflow against it.
It sends the kept release if that release fits the tag: built from the
tag's commit, or one before it, with nothing changed since but the
bookkeeping. If it doesn't fit, publish builds the tag again first, with
the build workflow, unless the GitHub release lists any of its files.

- github-release uploads to the tag's GitHub release, in the repository
  origin names, only the files it doesn't list yet, never replacing one.
- tap fills the formula or cask with the sums github-release published,
  and pushes it from press's own clone of the tap, as this Mac's git user.
- testflight uploads to App Store Connect, never a build it has already,
  and waits up to 30 minutes on Apple's processing.
- An App Store project publishes with testflight alone, and needs no
  GitHub release.

## Pre-releases

A version with a suffix, as 1.4.1-rc.1, is a pre-release. It builds and
publishes as any other, but it never reaches the tap, which stays on the
latest release. An app carries the version less its suffix, 1.4.1, in
CFBundleShortVersionString, and {version} in a build command is the whole
version, so an app's build strips the suffix itself:

    build = ['''
    v=$(echo {version} | cut -d- -f1)
    scripts/bundle {dir} "$v"
    ''']

## After a failure

Before the tag, nothing is public: fix what the `fix:` line says, and run
the release tool again. After the tag, never run the release tool again:
rerun only what failed, as press agent failures says.

In depth:
https://github.com/leeovery/press/blob/main/docs/release-tool.md
https://github.com/leeovery/press/blob/main/docs/before-the-tag.md
https://github.com/leeovery/press/blob/main/docs/finishing-a-release.md
