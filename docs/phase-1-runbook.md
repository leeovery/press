# Phase 1: the hands-on session

The checklist for the session at the Mac that finishes phase 1 (`docs/phase-1.md`). Run it in order, top to bottom. What could be built beforehand is on kit-config's branch `phase-1-signing`, in the worktree `~/.config/kit-phase1`. This session makes the credentials only a person can make, puts them in 1Password, and lands the branch a commit at a time, proving each.

Lee is at the Mac throughout: 1Password asks for Touch ID, and Keychain Access asks before a key leaves the login keychain.

**Every block stands alone.** Claude runs each block in a shell of its own, so nothing carries from one to the next: each block sets what it needs at its top. The session's files are in `~/.phase1-work` (700, in the home folder, on FileVault's volume). A block that needs the signing password starts with:

```zsh
source ~/.secrets.zsh
export APPLE_SIGNING_PASSWORD=${APPLE_SIGNING_PASSWORD:-$DEVELOPER_ID_P12_PASSWORD}
```

Until 4.1.4 lands, kit writes the password as `DEVELOPER_ID_P12_PASSWORD`; after it, as `APPLE_SIGNING_PASSWORD`. The second line covers both.

## The branch

4.1.1 to 4.1.3 are on kit-config's main: 8f45fa5, eca8c6b and 23d4082. vm-test went from main separately (a4de19d). `git -C ~/.config/kit-phase1 log --reverse --oneline origin/main..phase-1-signing` lists the three commits left, which land in this order:

| Ref | Commit | Lands in |
|---|---|---|
| `phase-1-signing~2` | Apple in one commit (4.1.4) | step 7 |
| `phase-1-signing~1` | The old Composer and Resend names go (4.1.2) | step 8 |
| `phase-1-signing` | Harvest's old file goes (4.1.3) | step 8 |

Landing a commit means, every time:

```zsh
cd ~/.config/kit
git status --short          # shared/home/.homebrew/trust.json alone: it isn't ours
git pull --ff-only
git merge --ff-only <ref>
git push origin main
```

The files kit links (press, its config, composer.zsh, the harvest skill) point into `~/.config/kit`, so they change the moment `main` moves, before the push. If `--ff-only` refuses because another Mac pushed meanwhile, rebase the branch, run press's tests again, push it, then land:

```zsh
cd ~/.config/kit-phase1
old=$(git rev-parse phase-1-signing)
git fetch origin
git rebase origin/main
uv run macbook/home/.local/share/press/press_test.py
git push --force-with-lease=phase-1-signing:$old origin phase-1-signing
```

If 4.1.4 has landed and been reverted, a removal commit can't be fast-forwarded, as that would bring 4.1.4 back. Cherry-pick it instead:

```zsh
cd ~/.config/kit
git pull --ff-only
git cherry-pick <ref>       # on a conflict, keep main's Apple lines and the removal's own change
git push origin main
```

## 1. Before anything

```zsh
date
ls -la ~/.phase1-work       # drwx------: 6.2 to 6.4's files
kit status
kit secret sync             # must say 0 changed: every file kit writes is 1Password's copy
```

- [ ] `kit status` needs no attention, and `kit secret sync` says 0 changed. The rename in step 2 compares each attachment with the file kit wrote, so the files must be 1Password's.

## 2. Rename the fields in 1Password (1.2.4 to 1.2.6)

`tools/rename-fields.py` renames each field in Example Secrets' JSON, which `op item get` prints into the script and `op item edit` reads back on its standard input: no value reaches a command line or the screen. Before it changes anything, it compares every attachment's file, as kit wrote it, with 1Password's copy, so a refusal changes nothing. Then it attaches each attachment again under its new name, from that file, and deletes the old one. `npmrc` is deleted first, as `npm/npmrc` shares its label and op couldn't tell the two apart. Each copy it compares is read into a folder in the home folder, never `$TMPDIR`. Harvest's credentials are copied in from Homelab, which keeps its own until step 9.

```zsh
cd ~/Code/press
tools/rename-fields.py --dry-run    # each label it would change; changes nothing
tools/rename-fields.py
```

- [ ] The dry run says 18 to change, the 17 renames and the copy from Homelab, every label one of 1.2.6's.
- [ ] The run ends `Example Secrets holds every new name, and none of the old`.
- [ ] The labels, without their values:

```zsh
op item get 'Example Secrets' --vault vault --format json |
  jq -r '(.sections // [] | map({(.id): (.label // .id)}) | add // {}) as $s
    | ((.fields[]? | select(.purpose != "NOTES")), .files[]?)
    | "\($s[.section.id // ""] // "-")/\(.label // .name)"'
```

Expect:
- GitHub: `cli-token`, `composer-token`, `homebrew-token` and `release-dispatch-token`.
- Apple: `signing-password`, `notarytool-password`, `developer-id.p12` and `apple-development.p12`.
- Refero: `api-key`.
- Resend: its three keys.
- Acme: its three `n8n-*-api-key`.
- OpenAI: `ledger-credentials.json`.
- npm: `npmrc`.
- Composer: `auth.json`.
- TablePlus: `connections.tableplusconnection` and `export-password`.
- GPG: `secret-key.asc` and `passphrase`.
- Google: `vision-api-key`.
- Harvest: `credentials.json`.

If it stops, it says why and what to do. Running it again skips what's done. Should a section look wrong in 1Password, the item's previous version is in its history.

## 3. 4.1.1, the renames that keep their name

- [ ] Landed on main as 8f45fa5.

```zsh
kit secret sync             # 4.S4: must say 0 changed, and nothing failed
op read "op://vault/Example Secrets/release-dispatch-token" >/dev/null && echo reads
kit status
```

- [ ] `reads`. gh-ci-secret-sync reads this field by its new name, and its `--check` never reads it.

## 4. 4.1.2, the four new variables

- [ ] Landed on main as eca8c6b.

```zsh
kit secret sync             # 4 changed: the new names
kit apply claude-mcp        # the three Resend servers, on the new names
jq -r '.projects | to_entries[] | select(.value.mcpServers.resend)
  | .key + ": " + (.value.mcpServers.resend.env.RESEND_API_KEY | if startswith("${") then . else "not a reference" end)' ~/.claude.json
```

- [ ] Three lines, the three projects, each naming its `${RESEND_…_API_KEY}`. It prints the references kit wrote, never a key.
- [ ] Composer, on the new name alone. The empty `COMPOSER_HOME` leaves `~/.composer/auth.json` out, so only the variable can sign Composer in to GitHub:

```zsh
source ~/.secrets.zsh
unset COMPOSER_PAT COMPOSER_AUTH
source ~/.omz/composer.zsh
[[ -n $COMPOSER_AUTH ]] && echo "COMPOSER_AUTH is set, from GITHUB_COMPOSER_TOKEN"
cd ~/Code/acme/gateway
COMPOSER_HOME=$(mktemp -d) composer show --all --no-interaction example/private-package | head -5
```

  It says `COMPOSER_AUTH is set`, then shows the package, read from Acme's private repositories, asking for no token.
- [ ] Resend: `resend` is Connected in each project:

```zsh
source ~/.secrets.zsh
for p in ~/Code/alpha/web ~/Code/beta/beta-web ~/Code/gamma/gamma-app; do
  print "== $p"; (cd $p && claude mcp list | grep resend)
done
```

  Then restart the Claude sessions open in those three projects.

The old names stay until step 8.

## 5. 4.1.3, Harvest

- [ ] Landed on main as 23d4082.

```zsh
kit secret sync             # 1 changed: the new file
cmp ~/.config/harvest/credentials.json ~/.config/homelab/creds/harvest.json   # silent: the same
~/.claude/skills/harvest/scripts/harvest.sh me
```

- [ ] `harvest.sh me` prints your Harvest user, read from `~/.config/harvest/credentials.json`.

## 6. The Apple credentials (4.3.1 to 4.3.4)

6.2 to 6.4 were done on 26 Nov. What's left: pack each .p12 with the certificate that issued it (6.5) and attach all three to Example Secrets (6.6). Then land 4.1.4 straight after, in step 7. Don't run `kit secret sync` in between, so nothing on the Mac takes the new credentials before the step and press that use them.

### 6.1 The signing password

It's the renamed `Apple/signing-password`, the same value as `DEVELOPER_ID_P12_PASSWORD` (1.2.3), and both .p12s are packed with it.

```zsh
source ~/.secrets.zsh
export APPLE_SIGNING_PASSWORD=${APPLE_SIGNING_PASSWORD:-$DEVELOPER_ID_P12_PASSWORD}
for p in ~/.config/apple/developer-id.p12 ~/.phase1-work/developer-id.p12 ~/.phase1-work/apple-development.p12; do
  /usr/bin/openssl pkcs12 -in $p -passin env:APPLE_SIGNING_PASSWORD -noout 2>/dev/null && echo "$p opens"
done
```

- [ ] All three open.

Every `openssl` here is `/usr/bin/openssl`, macOS's LibreSSL. Its `pkcs12 -export` writes the legacy algorithms, which `security import` accepts: 3DES for the key, RC2 for the certificate and a SHA-1 MAC. OpenSSL 3 or later (Homebrew's `openssl`) writes AES-256 and a SHA-256 MAC by default, and `security import` refuses those as a wrong password. With it, `-legacy` would be needed.

### 6.2 The new Developer ID Application certificate (1.1.2, 4.3.1): done

- [x] Done on 26 Nov, in `~/.phase1-work`:
  - `developer-id.key`: the RSA 2048 key, made on this Mac, 600.
  - `developerID_application.cer`: Apple's certificate, as downloaded.
  - `developer-id.pem`: the same certificate in PEM.
    - Name: Developer ID Application: Example Ltd (ABCDE12345).
    - SHA-1: 1111111111111111111111111111111111111111.
    - Valid until 26 Dec 2027.
    - Issued by Developer ID Certification Authority (G2).
  - `developer-id.p12`: the key and the certificate, packed with the signing password and verified by `security verify-cert`. 6.5 packs its issuer in too.

<details><summary>The next renewal, before 26 Dec 2027, from a new key</summary>

A renewal from the same key or CSR may hit a duplicate on import (see the notes), so make a new key each time:

```zsh
cd ~/.phase1-work && umask 077
APPLE_ID='<the account holder Apple ID email>'
/usr/bin/openssl genrsa -out developer-id.key 2048
/usr/bin/openssl req -new -key developer-id.key -out developer-id.csr \
  -subj "/emailAddress=$APPLE_ID/CN=Developer ID Application/C=GB"
```

Lee, at developer.apple.com, Certificates, Identifiers & Profiles:
1. Certificates, the plus button, Developer ID Application.
2. G2 Sub-CA.
3. Upload `developer-id.csr`.
4. Download `developerID_application.cer` into `~/Downloads`.

Then:

```zsh
source ~/.secrets.zsh
export APPLE_SIGNING_PASSWORD=${APPLE_SIGNING_PASSWORD:-$DEVELOPER_ID_P12_PASSWORD}
cd ~/.phase1-work && umask 077
mv ~/Downloads/developerID_application.cer .
/usr/bin/openssl x509 -inform DER -in developerID_application.cer -out developer-id.pem
[[ $(/usr/bin/openssl x509 -in developer-id.pem -noout -pubkey) == $(/usr/bin/openssl pkey -in developer-id.key -pubout) ]] && echo "the key's"
security verify-cert -c developer-id.pem -p codeSign
/usr/bin/openssl pkcs12 -export -inkey developer-id.key -in developer-id.pem \
  -passout env:APPLE_SIGNING_PASSWORD -out developer-id-alone.p12
```

Then 6.5 packs its issuer in, and 6.6 attaches it.
</details>

### 6.3 The App Store Connect key (1.1.5, 4.3.2): done

- [x] Done on 26 Nov:
  - The key: "press", with Admin access, ID `KEY1234567`.
  - Its .p8 is at `~/.appstoreconnect/private_keys/AuthKey_KEY1234567.p8`.
  - The ID is folded into the 4.1.4 commit, in kit-config's declarations and in press's config.

### 6.4 The Apple Development identity (1.1.4, 4.3.3): done

- [x] Done on 26 Nov, in `~/.phase1-work`:
  - `apple-development.p12`: the identity Xcode made on 25 Nov 2026, repacked with the signing password.
    - Name: Apple Development: Someone (FGHIJ67890).
    - SHA-1: 2222222222222222222222222222222222222222.
    - Valid until 25 Nov 2027.
    - Issued by Apple Worldwide Developer Relations Certification Authority (G3).
  - `dev.pem`: its certificate.
  - 6.5 packs its issuer in too.

**What worked on 26 Nov:** `security export` failed twice from Claude's terminal with "the user name or passphrase you entered is not correct", because its keychain dialog never reaches the screen from there. So Lee exported it in Keychain Access instead: login, My Certificates, right-click the identity, Export, .p12, with a throwaway password. Claude then repacked it with the signing password (`openssl pkcs12 -export … -passout env:APPLE_SIGNING_PASSWORD`) and deleted the export. Do the same at the yearly renewal, then 6.5 and 6.6.

<details><summary>The route that failed, kept for reference: not to run</summary>

`security export` exports every identity the login keychain holds, so the one was to be picked out by its SHA-1, under a throwaway password, `once`:

```zsh
source ~/.secrets.zsh
export APPLE_SIGNING_PASSWORD=${APPLE_SIGNING_PASSWORD:-$DEVELOPER_ID_P12_PASSWORD}
cd ~/.phase1-work && umask 077
SHA=2222222222222222222222222222222222222222
export once=$(/usr/bin/openssl rand -hex 16)
security export -k ~/Library/Keychains/login.keychain-db -t identities -f pkcs12 -P "$once" -o login.p12
/usr/bin/openssl pkcs12 -in login.p12 -passin env:once -nokeys -clcerts |
  awk '/BEGIN CERTIFICATE/{n++} n{print > ("cert" n ".pem")}'
/usr/bin/openssl pkcs12 -in login.p12 -passin env:once -nocerts -passout env:once |
  awk '/BEGIN ENCRYPTED PRIVATE KEY/{n++} n{print > ("key" n ".pem")}'
for c in cert<->.pem; do
  [[ $(/usr/bin/openssl x509 -in $c -noout -fingerprint -sha1 | sed 's/.*=//; s/://g') == $SHA ]] && cp $c dev.pem
done
for k in key<->.pem; do
  [[ $(/usr/bin/openssl pkey -in $k -passin env:once -pubout) == $(/usr/bin/openssl x509 -in dev.pem -noout -pubkey) ]] && cp $k dev.key
done
/usr/bin/openssl pkcs12 -export -inkey dev.key -passin env:once -in dev.pem \
  -passout env:APPLE_SIGNING_PASSWORD -out apple-development-alone.p12
rm login.p12 key<->.pem cert<->.pem dev.key
```
</details>

### 6.5 Pack each .p12 with the certificate that issued it

A new Mac doesn't have the intermediate certificates, and without them macOS doesn't trust either identity. The apple-signing step imports whatever the .p12 carries beside the identity, so each .p12 carries its issuer. This Mac has both issuers in the login keychain, so they're taken from there by SHA-1:
- Developer ID Certification Authority (G2): `5B45F61068B29FCC8FFFF1A7E99B78DA9E9C4635`.
- Apple Worldwide Developer Relations Certification Authority (G3): `06EC06599F4ED0027CC58956B4D3AC1255114F35`.

The System keychain holds only the expired first WWDR. Both certificates are public.

```zsh
cd ~/.phase1-work
issuer() { # its name, its SHA-1, the file to write
  security find-certificate -a -c "$1" -Z -p ~/Library/Keychains/login.keychain-db |
    awk -v want=$2 '/^SHA-1 hash: /{on = ($3 == want)} on && /BEGIN CERTIFICATE/{p = 1} p {print} /END CERTIFICATE/{p = 0; on = 0}' >$3
}
issuer "Developer ID Certification Authority" 5B45F61068B29FCC8FFFF1A7E99B78DA9E9C4635 developer-id-g2.pem
issuer "Apple Worldwide Developer Relations Certification Authority" 06EC06599F4ED0027CC58956B4D3AC1255114F35 wwdr-g3.pem
[[ $(/usr/bin/openssl x509 -in developer-id-g2.pem -noout -subject_hash) == $(/usr/bin/openssl x509 -in developer-id.pem -noout -issuer_hash) ]] && echo "G2 issued the Developer ID"
[[ $(/usr/bin/openssl x509 -in wwdr-g3.pem -noout -subject_hash) == $(/usr/bin/openssl x509 -in dev.pem -noout -issuer_hash) ]] && echo "G3 issued Apple Development"
```

- [ ] Both lines print. (`openssl verify` can't judge Apple's chains, as their leaves carry critical extensions it doesn't know, so the issuer is matched by name hash.)

Each .p12 is repacked from itself, its key passing through a pipe, never a file. The one as it was is kept as `-alone.p12`:

```zsh
source ~/.secrets.zsh
export APPLE_SIGNING_PASSWORD=${APPLE_SIGNING_PASSWORD:-$DEVELOPER_ID_P12_PASSWORD}
cd ~/.phase1-work && umask 077
for p chain in developer-id developer-id-g2.pem apple-development wwdr-g3.pem; do
  [[ -f $p-alone.p12 ]] || mv $p.p12 $p-alone.p12
  /usr/bin/openssl pkcs12 -export \
    -inkey <(/usr/bin/openssl pkcs12 -in $p-alone.p12 -passin env:APPLE_SIGNING_PASSWORD -nocerts -nodes 2>/dev/null) \
    -in <(/usr/bin/openssl pkcs12 -in $p-alone.p12 -passin env:APPLE_SIGNING_PASSWORD -nokeys -clcerts 2>/dev/null) \
    -certfile $chain -passout env:APPLE_SIGNING_PASSWORD -out $p.p12
done
for p in developer-id apple-development; do
  print "== $p"
  /usr/bin/openssl pkcs12 -info -in $p.p12 -passin env:APPLE_SIGNING_PASSWORD -noout 2>&1
  /usr/bin/openssl pkcs12 -in $p.p12 -passin env:APPLE_SIGNING_PASSWORD -nokeys 2>/dev/null | grep '^subject='
  /usr/bin/openssl pkcs12 -in $p.p12 -passin env:APPLE_SIGNING_PASSWORD -nokeys -clcerts 2>/dev/null |
    /usr/bin/openssl x509 -noout -fingerprint -sha1 | sed 's/://g'
done
```

- [ ] Each says `MAC verified OK`, two `Certificate bag`s and one `Shrouded Keybag`, with `pbeWithSHA1And40BitRC2-CBC` and `pbeWithSHA1And3-KeyTripleDES-CBC`.
- [ ] Each has two subjects, its identity's and its issuer's.
- [ ] Each identity's SHA-1 is still the same: 11111111… for the Developer ID, 22222222… for Apple Development.

### 6.6 Attach them to Example Secrets (4.3.4)

Each file is attached by its path alone, from a file of the same name as the attachment. The labels are listed first; an attachment already there under a name is deleted before the new one goes on, so no name is ever held twice. The old Developer ID .p12, as kit wrote it, is kept in the work folder until step 9.

```zsh
cd ~/.phase1-work && umask 077
cp -p ~/.config/apple/developer-id.p12 developer-id-old.p12
cp ~/.appstoreconnect/private_keys/AuthKey_KEY1234567.p8 app-store-connect.p8
labels=$(op item get 'Example Secrets' --vault vault --format json |
  jq -r '(.sections // [] | map({(.id): (.label // .id)}) | add // {}) as $s | .files[]? | "\($s[.section.id // ""] // "-")/\(.name)"')
print -l ${(f)labels} | grep '^Apple/'      # Example Secrets' Apple attachments now
item=(item edit 'Example Secrets' --vault vault)
for f in developer-id.p12 apple-development.p12 app-store-connect.p8; do
  if print -l ${(f)labels} | grep -qx "Apple/$f"; then op $item "Apple.${f//./\\.}[delete]" >/dev/null; fi
  op $item "Apple.${f//./\\.}[file]=$HOME/.phase1-work/$f" >/dev/null
done
for f in developer-id.p12 apple-development.p12 app-store-connect.p8; do
  op read --force --file-mode 0600 --out-file check "op://vault/Example Secrets/Apple/$f"
  cmp -s check $f && echo "$f: the same" || echo "$f: DIFFERS"
done
rm check
```

- [ ] The listing shows `Apple/developer-id.p12` and `Apple/apple-development.p12`, and perhaps `Apple/app-store-connect.p8`.
- [ ] Each of the three says `the same`.

## 7. Land 4.1.4, Apple

- [ ] Land `phase-1-signing~2`.

```zsh
kit secret sync             # APPLE_SIGNING_PASSWORD, both .p12s and the .p8
kit apply apple-signing
kit status apple-signing
security find-identity -v -p codesigning ~/Library/Keychains/signing.keychain-db
/usr/bin/openssl x509 -in ~/.phase1-work/developer-id.pem -noout -fingerprint -sha1 | sed 's/://g'
security find-certificate -a -c "Certification Authority" ~/Library/Keychains/signing.keychain-db | grep '"labl"'
kit reconcile secret --json  # the old two, no longer declared, extra in ~/.secrets.zsh, with their ids
kit reconcile secret:DEVELOPER_ID_P12_PASSWORD secret:NOTARYTOOL_PASSWORD --remove
```

- [ ] `kit status apple-signing` says `signs as Developer ID Application: … and Apple Development: … from the signing keychain`, with no expiry warning in front.
- [ ] The signing keychain lists one Developer ID Application identity, whose SHA-1 is the new certificate's, and one Apple Development.
- [ ] The signing keychain holds both issuers, imported from the .p12s.

If apply fails on an identity that isn't valid, it says why and leaves the old identity in place, still signing. Fix what it names, then apply again.

Then over SSH, as a release runs (4.2.2, 4.2.3, 4.S1). An interactive zsh sets the PATH and the password, as Lee's own SSH session would:

```zsh
ssh localhost "zsh -ic 'cd ~/Code/ferry && press check'"
ssh localhost "zsh -ic 'cd ~/Code/switchboard && press check && press prepare 0.0.0-check'"
```

- [ ] Both checks pass; Switchboard's says `notarytool        signs in with App Store Connect key KEY1234567`.
- [ ] `press prepare` builds, signs, notarises, staples, verifies and keeps Switchboard 0.0.0-check, asking nothing. It uploads nothing.
- [ ] It signed with the new certificate:

```zsh
cd ~/.phase1-work
tar -xzf ~/Library/Caches/press/switchboard/0.0.0-check/switchboard_0.0.0-check_darwin_arm64.tar.gz switchboard
codesign -d --extract-certificates=sb- switchboard
/usr/bin/openssl x509 -inform DER -in sb-0 -noout -fingerprint -sha1 | sed 's/://g'   # 11111111…, the new certificate's
rm switchboard sb-*
```

## 8. Land the rest, once proven

- [ ] Composer and Resend proven in step 4: land `phase-1-signing~1`.

```zsh
kit reconcile secret:COMPOSER_PAT secret:RESEND_API_KEY_ALPHA \
  secret:RESEND_API_KEY_BETA secret:RESEND_API_KEY_GAMMA --remove
```

  Then run step 4's Composer block again, without its `unset` line.
- [ ] `harvest.sh me` proven in step 5: land `phase-1-signing`. kit leaves the old file where it is:

```zsh
trash ~/.config/homelab/creds/harvest.json
~/.claude/skills/harvest/scripts/harvest.sh me
```

- [ ] `main` is the branch now. Remove the worktree and the branch:

```zsh
git -C ~/.config/kit worktree remove ~/.config/kit-phase1
git -C ~/.config/kit branch -d phase-1-signing
git -C ~/.config/kit push origin --delete phase-1-signing
kit status
```

## 9. Cleanup

Each once its proof has passed.

- [ ] **Blocked: the old notary profiles** (2.2.2). These wait until rootshell's `scripts/deploy-vpn-host.sh` no longer notarises with `--keychain-profile "$NOTARY_PROFILE"` (its line 129). Changing that is rootshell's work, outside phase 1. Once it's done, and step 7's `press prepare` has notarised with the key, delete them. notarytool keeps a profile as a password item: service `com.apple.gke.notary.tool`, account `com.apple.gke.notary.tool.saved-creds.<profile>`.

```zsh
for kc in ~/Library/Keychains/login.keychain-db ~/Library/Keychains/signing.keychain-db; do
  for p in sitrep notarytool; do
    security delete-generic-password -s com.apple.gke.notary.tool \
      -a com.apple.gke.notary.tool.saved-creds.$p "$kc" >/dev/null 2>&1 && echo "deleted $p from $kc"
  done
done
xcrun notarytool history --keychain-profile notarytool   # now: no keychain item for the profile
xcrun notarytool history --keychain-profile sitrep       # likewise
```

  A profile that still answers is in a keychain `security` can't reach, as the old notarytool step said of the first `store-credentials`. Find `com.apple.gke.notary.tool` in Keychain Access, or else the Passwords app, and delete it there.
- [ ] **The old steps' notes** in the signing keychain, which nothing reads now:

```zsh
for s in "kit developer-id: codesign's partition list" "kit apple-development: codesign's partition list"; do
  while security delete-generic-password -s "$s" ~/Library/Keychains/signing.keychain-db >/dev/null 2>&1; do :; done
done
kit status apple-signing    # still done: its own notes are kit apple-signing's
```

- [ ] **The spare Apple Development certificate** (2.2.3): the one in the login keychain with no key, so its SHA-1 isn't an identity's.

```zsh
k=~/Library/Keychains/login.keychain-db
comm -23 \
  <(security find-certificate -a -c "Apple Development" -Z $k | sed -n 's/^SHA-1 hash: //p' | sort -u) \
  <(security find-identity -p codesigning $k | sed -n 's/^ *[0-9]*) \([0-9A-F]\{40\}\) "Apple Development: .*/\1/p' | sort -u)
```

  It prints one SHA-1, the spare: `security delete-certificate -Z <that SHA-1> ~/Library/Keychains/login.keychain-db`.
- [ ] **Blocked: the app-specific password** (1.2.7, 4.3.5). It waits on rootshell too, as the keychain profile `deploy-vpn-host.sh` notarises with signs in with it. Then revoke it at appleid.apple.com (Sign-In and Security, App-Specific Passwords), and delete its field:

```zsh
op item edit 'Example Secrets' --vault vault 'Apple.notarytool-password[delete]'
```

- [x] **The old App Store Connect key** (1.1.6, 4.3.2), once Ferry's release in step 11 is VALID. Revoke "Old Key (Admin)", ID `OTHER12345`, in App Store Connect (Users and Access, Integrations, Team Keys). Then: `trash ~/.appstoreconnect/private_keys/AuthKey_OTHER12345.p8`.
- [ ] **Homelab's copy of Harvest**, once step 8 landed:

```zsh
op item edit Homelab --vault vault 'Mini.harvest[delete]'
```

- [ ] **The work folder**, once everything above is done: `rm -r ~/.phase1-work`. It holds the old Developer ID .p12, the new key and the .p12s as they were. The new key lives on in the .p12 in Example Secrets.

## 10. The Mac mini (4.1.5)

Over `ssh mini` (try there first; the mini's screen only if 1Password can't ask over SSH):

```zsh
kit status                  # brings in main
kit secret sync             # approve 1Password: must say 0 changed
kit status
```

- [ ] 0 changed, and `kit status` needs no attention (4.2.1). The mini has only two secrets: `GH_TOKEN`, now read as `cli-token`, and Homelab's `cloudflare_ini`, left as it was.

## 11. Ferry's first release (4.1.6)

Lee runs it over `ssh -t localhost`, where mint asks before it tags:

```zsh
cd ~/Code/ferry && ./release -m     # 0.3.0
```

- [ ] mint runs press at three points (4.2.3):
  - preflight runs `press check`;
  - pre_tag runs `press prepare`;
  - post_release runs `press upload`, which ends `it's on TestFlight`.
- [ ] Then revoke the old App Store Connect key (step 9).

The Studio is made from the MacBook's declarations only now, after 4.1.1 to 4.1.5 (4.1.7): `kit machine add studio --from macbook`.

## Rollback

Each step undoes on its own, newest first. A revert is `git -C ~/.config/kit revert --no-edit <commit> && git -C ~/.config/kit push origin main`.

| Step | Undo |
|---|---|
| 2, the renames | `tools/rename-fields.py --reverse` (with `--dry-run` first). Revert 3 first. |
| 3, 4.1.1 | Revert 8f45fa5, then `kit secret sync`. The fields stay renamed, so reverse step 2 too. |
| 4, 4.1.2 | Revert eca8c6b, `kit apply claude-mcp`, then restart the three projects' Claude sessions. The old names were never removed. |
| 5, 4.1.3 | Revert 23d4082. The old file was never removed. |
| 6, the credentials | Nothing in 1Password goes until 6.6. To put the old Developer ID back, attach `~/.phase1-work/developer-id-old.p12` as 6.6 does. |
| 7, 4.1.4 | Revert it, then `kit secret sync` and `kit apply developer-id apple-development notarytool`: the old steps and variables come back (4.2.4). The old steps take the new .p12s, which open with the same password. The notary profile and its password stay until step 9. After a revert, a removal commit lands by cherry-pick (The branch). |
| 8, the removals | Revert each: the old names, or the old file, come back with `kit secret sync`. |
| 9, the cleanup | Not undone: each waits for its proof. |

## Notes

Accepted as they are:
- **The old Developer ID identity.** Once 6.6 replaces it, nothing keeps a lasting copy, beyond 1Password's item history and the work folder's copy, which goes in step 9. It expires on 1 Feb 2027 and is never revoked (1.1.3). What it signed stays valid.
- **The signing password on `security`'s command line.** The apple-signing step passes it to `create-keychain`, `unlock-keychain`, `import` and `set-key-partition-list`, as the old steps did. `security` reads it from nowhere else.
- **A renewal from the same CSR.** That reuses the key, so the import may stop on a duplicate. Renew from a new key and CSR, as 6.2's renewal does.
- **Attaching from a file of the attachment's own name** (6.6). This keeps the attachment's name right however op names a file it's given.
