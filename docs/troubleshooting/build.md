# Troubleshooting: the checkout and the build

These failures come from the checkout and the tag, or from the build and the checks on what it
made. Most stop a release before the tag, so nothing is public yet: fix the problem, and run your
release tool again. [Before the tag](../before-the-tag.md) explains what press checks here, and
why.

Some can also happen after the tag: in a block that runs alone, while another run holds the work
folder, or when publish builds the tag again. [Finishing a release](../finishing-a-release.md)
says what to run once they're fixed.

## Not in a project

```text
press: press runs in a project's git repository
fix: cd into one
```

A command that builds or ships runs inside the git repository of a project. If the repository
has no `.press.toml`, press says so instead, and exits 3. `press check` outside a project checks
only this Mac.

## No version, or not a version

```text
press: no version
fix: give it, as press build 1.2.3
press: 1.4 isn't a version, as 1.2.3 or 1.2.3-check
```

press takes the version only from the command line, as three numbers with an optional suffix.
Give it as `1.4.0` or `1.4.1-rc.1`, without the `v` of the tag. press refuses a missing or
malformed version before it reads any config. This is a usage error, so press exits 2 and prints
the help for the command.

In a release tool hook, check that the hook passes the version, such as
`press run prepare "$VERSION"`. press reads no variable of its own to find it.

## The checkout has changes

```text
press: the checkout has changes
fix: press builds HEAD, so commit or remove them, or have git ignore them
```

press builds HEAD, so a change that isn't committed would be missing from the release. press
checks before it builds, and again after.

| If the change is | Then |
|---|---|
| Your own work | Commit it, or remove it |
| A file your build or tools write | Have git ignore it |
| A file your release tool writes before the tag | List it in `bookkeeping` |

If a bookkeeping file broke its rule, the message says how:

```text
press: the checkout has changes: bookkeeping lets app.yml change on its version line alone, and more of it changed
fix: press builds HEAD, so undo or commit that change
```

A file listed with a line pattern may change only on that line, and only to the version. List
the file as a whole path if more of it changes.

## The tag is made already

```text
press: v1.4.0 is tagged already, so HEAD isn't what's to be tagged
fix: build the tag: press run prepare 1.4.0 v1.4.0 builds it
```

In a Developer ID project, `prepare` builds what your release tool is about to tag. So the tag
must not exist yet, whichever commit it names. Most often an earlier release made the tag and then
failed, or the hook runs after the tag.

| If | Then |
|---|---|
| The tag is right, and you want to release it | Run the command in the fix line, then `publish` |
| The tag was made by mistake, and never pushed | Delete it with `git tag -d v1.4.0` |
| `prepare` runs after your release tool tags | Move it to the hook before the tag |

An App Store project may archive a tag that names HEAD, to build that release again. If the tag
names another commit, press says `at another commit than HEAD`. Check out the tag to archive it
again.

## HEAD moved during the release

```text
press: HEAD moved from 1a2b3c4…, the commit this release builds, to 5d6e7f8…, so the tag would name a commit press didn't build
fix: release again
```

Something committed, or checked out another commit, while press built. The tag would then name a
commit press didn't build. If the checkout changed instead, press says
`the checkout changed during the release`. Let the build finish before you work in the checkout,
then release again.

## A tool isn't on the PATH

```text
press: press needs go, which isn't on the PATH
```

press looks for each program the process needs before it starts, such as `go`, `gh` or
`xcodebuild`. A release tool hook may run with a shorter `PATH` than your shell. Add the folder to
`PATH` in the hook, or in the environment your release tool runs with.

## Another press run holds the work folder

```text
press: another press run, process 4321, holds ~/Library/Caches/press/widget
fix: run again once it ends
```

One project builds one run at a time, so two runs never write the same work folder. press refuses
only while process 4321 is running: wait for it to end. A lock left by a run that's gone is taken
over, and press says so.

## worktree_include lists a file press can't give the build

```text
press: worktree_include lists .env.release, which git doesn't ignore
fix: add it to .gitignore: go stamps a build beside an untracked file git doesn't ignore as modified
```

`worktree_include` copies files git doesn't hold, such as local settings, from your checkout into
the worktree.

| If the message says | Then |
|---|---|
| `which isn't in the checkout` | Put the file in the checkout |
| `which git tracks` | Drop it from `worktree_include`: the worktree has it already |
| `which git doesn't ignore` | Add it to `.gitignore` |
| `which doesn't resolve from the worktree` | Link to an absolute path instead |

## A binary was built from another commit, or with changes

```text
press: …/darwin_arm64/widget was built from 9f8e7d6…, not 1a2b3c4…, the commit this release builds
fix: build it in the worktree press made, not another checkout
```

Go stamps each binary with the commit it was built from, and whether the tree had changes. press
refuses a binary from another commit, because it can't be what this release built. Most often the
build command changes folder, or copies a binary built elsewhere. Build inside the worktree press
runs the command in.

```text
press: …/darwin_arm64/widget was built with changes beside 1a2b3c4…: go stamped it vcs.modified=true
fix: the build writes nothing into the worktree that git doesn't ignore: write it to {temp} or {out}, or have git ignore it
```

press refuses a binary built beside changes for the same reason. Most often the build writes a
generated file into the worktree. Write it under `{temp}` or `{out}`, or have git ignore it.

If the message says `names no commit go stamped`, the build passes `-buildvcs=false`. Remove that
flag from `build`.

## The binary reports another version

```text
press: …/darwin_arm64/widget reports "widget 1.3.0", not "widget 1.4.0"
fix: binary.version says what the binary prints, run with binary.version_flags
```

press runs the binary for this Mac with `version_flags`, `--version` unless given. It compares the
output with `version` from `[binary]`, filled with the release version. Pass the version into the
build, for example with `-ldflags "-X main.version={version}"`. If the output is right but worded
otherwise, correct `version` to match it.

If the binary printed no version at all, press says `didn't print its version`. Check
`version_flags`.

## go env -w settings reach the build

```text
press: go env -w has set GOFLAGS, which would reach a release's build
fix: go env -u GOFLAGS clears it
```

A setting saved with `go env -w` applies to every build on this Mac, the release among them, but
no other Mac has it. Run the command in the fix line.

## The app has another version

```text
press: …/Widget.app's CFBundleShortVersionString is 1.4.0-rc.1, not 1.4.0: an app carries its version without a pre-release suffix
```

press checks that the app carries the version, less any suffix such as `-rc.1`. `{version}` in a
build command is the whole version, suffix included, so for a pre-release the build must strip
it. `build` runs with `sh -c`, so the shell can do that. press refuses braces in a build command
other than its own placeholders, so `${v%%-*}` is refused too. This form has none:

```toml
# In .press.toml, under [[app]]
build = ['''
v=$(echo {version} | cut -d- -f1)
scripts/bundle {dir} "$v"
''']
```

If the app carries an old version that never changes, pass `{version}` into the build. Use it
where your build sets the version of the app. If the bundle ID is wrong instead, press says
`Info.plist names it`, then both IDs. Set it to `identifier` from `.press.toml`.

## Nothing is built

```text
press: nothing is built in ~/Library/Caches/press/widget/work
fix: press build <version>, then each block on to press keep, builds it
```

A block such as `press sign` works on what an earlier block built. Run alone, it names the
blocks that build, whether or not the project has a process:

| If the project is | The fix starts |
|---|---|
| A Developer ID project | `press build <version>, then each block on to press keep,` |
| An App Store project | `press archive <version>, then press keep,` |

A `press run` of a workflow that doesn't build is told the workflow that does, such as
`press run prepare <version> builds it`. If another version is built there, press says
`what's built … is 1.3.0, not 1.4.0`. Its fix names the version you gave, such as
`press run prepare 1.4.0 builds it`.

## Related

- [Before the tag: problems found while they're cheap](../before-the-tag.md)
- [Command-line tools: signed, notarised and packaged](../command-line-tools.md)
- [Troubleshooting](../troubleshooting.md)
