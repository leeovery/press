//go:build smoke

package smoke_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/press/internal/archive"
	"github.com/leeovery/press/internal/codesign"
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/gobuild"
	"github.com/leeovery/press/internal/keychain"
	"github.com/leeovery/press/internal/runner"
	"github.com/leeovery/press/internal/shell"
	"github.com/leeovery/press/internal/smoke"
	"github.com/leeovery/press/internal/taprepo"
	"github.com/leeovery/press/internal/work"
)

func TestSmoke_CheckPassesWithThePasswordInTheEnvironmentAlone(t *testing.T) {
	m := realMac(t)
	if m.getenv("SMOKE_SKIP_ENV_PASSWORD") != "" {
		t.Skip("SMOKE_SKIP_ENV_PASSWORD is set, so nothing proves press opens the signing keychain with the environment's password")
	}
	if m.getenv(m.machine.PasswordVariable) == "" {
		t.Fatalf("%s isn't set, so nothing proves press opens the signing keychain with it; export it, or set SMOKE_SKIP_ENV_PASSWORD=1 to go without", m.machine.PasswordVariable)
	}
	lock(t, m)

	checkPasses(t, m, smoke.Env(m.environ, m.envConfig))
}

func TestSmoke_CheckPassesWithThePasswordFileAlone(t *testing.T) {
	m := realMac(t)
	if m.getenv("SMOKE_SKIP_PASSWORD_FILE") != "" {
		t.Skip("SMOKE_SKIP_PASSWORD_FILE is set, so nothing proves press opens the signing keychain with the password file")
	}
	if m.machine.PasswordFile == "" {
		t.Fatalf("%s names no password file, so nothing proves press opens the signing keychain with one; set SMOKE_SKIP_PASSWORD_FILE=1 to go without", m.machine.Path)
	}
	lock(t, m)

	checkPasses(t, m, smoke.Env(m.environ, m.config, m.machine.PasswordVariable))
}

// lock locks the signing keychain. security unlock-keychain takes any
// password for a keychain that's unlocked already, so only press opening a
// locked one proves the password it gives. It never locks the login
// keychain, which machine.toml could name by mistake.
func lock(t *testing.T, m *mac) {
	t.Helper()
	keychain := m.machine.Keychain
	login := strings.Trim(strings.TrimSpace(m.run(t, runner.Command{Name: "security", Args: []string{"login-keychain"}}).Stdout), `"`)
	if base := filepath.Base(keychain); base == "login.keychain-db" || base == "login.keychain" || keychain == login {
		t.Fatalf("%s names the login keychain, %s, as the signing keychain, and the smoke test never locks that", m.machine.Path, keychain)
	}
	m.run(t, runner.Command{Name: "security", Args: []string{"lock-keychain", keychain}})
	t.Logf("locked the signing keychain, %s; the next press run unlocks it", keychain)
}

// checkPasses runs press check on the fixture in env, failing unless it
// passes saying each thing it checked.
func checkPasses(t *testing.T, m *mac, env []string) {
	t.Helper()
	res := m.pressIn(t, m.fixture, env, "check", version)

	if !res.OK() {
		t.Fatalf("press check %s exited %d, want 0", version, res.Code)
	}
	for _, label := range []string{"signing keychain", "Developer ID", "codesign", "notarytool", "config", "process", "checkout", "github", "tap"} {
		if !strings.Contains(res.Both(), label) {
			t.Errorf("press check %s says nothing of %s", version, label)
		}
	}
}

func TestSmoke_PrepareSignsNotarisesStaplesAndKeeps(t *testing.T) {
	m := realMac(t)
	kept := m.kept(t)

	t.Run("keeps the commit it built", func(t *testing.T) {
		head := strings.TrimSpace(m.run(t, runner.Command{Name: "git", Args: []string{"rev-parse", "HEAD"}, Dir: m.fixture}).Stdout)
		if got := strings.TrimSpace(readFile(t, filepath.Join(kept, "commit"))); got != head {
			t.Errorf("the kept release names commit %s, want the fixture's HEAD, %s", got, head)
		}
	})
	t.Run("keeps Apple's notarisation", func(t *testing.T) {
		if strings.TrimSpace(readFile(t, filepath.Join(kept, "notarised"))) == "" {
			t.Error("the kept release names no notarisation")
		}
	})
	t.Run("keeps a sum for each archive, which it matches", func(t *testing.T) {
		keptSumsMatch(t, kept)
	})
	for _, name := range []string{armArchive, intelArchive} {
		t.Run(name, func(t *testing.T) {
			holdsExactly(t, filepath.Join(kept, name), appName, binaryName)
			dir := m.unpack(t, name)
			eachPartSigned(t, m, signedParts(m.project, dir, filepath.Join(dir, binaryName)), codesign.TimestampSecure)
			app := filepath.Join(dir, appName)
			stapled(t, m, app)
			linkStays(t, app)
			notarisedByApple(t, m, filepath.Join(dir, binaryName))
		})
	}
}

// keptSums are the kept release's sums, by archive.
func keptSums(t *testing.T, kept string) map[string]string {
	t.Helper()
	sums, err := smoke.Sums(readFile(t, filepath.Join(kept, sumsFile)))
	if err != nil {
		t.Fatal(err)
	}
	return sums
}

// keptSumsMatch fails unless the kept sums name each archive the fixture
// ships, and each archive is its sum.
func keptSumsMatch(t *testing.T, kept string) {
	t.Helper()
	sums := keptSums(t, kept)
	if got, want := slices.Sorted(maps.Keys(sums)), []string{intelArchive, armArchive}; !slices.Equal(got, want) {
		t.Fatalf("the kept sums name %q, want %q", got, want)
	}
	for name, want := range sums {
		if got := sha256Of(t, filepath.Join(kept, name)); got != want {
			t.Errorf("%s's SHA-256 is %s, and the sums say %s", name, got, want)
		}
	}
}

// sha256Of is the SHA-256 of the file at path, in hex.
func sha256Of(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestSmoke_TheEmbeddedAppIsNotarisedInTheBinary(t *testing.T) {
	m := realMac(t)
	binary := filepath.Join(m.unpack(t, native), binaryName)
	dir := m.scratch(t)
	zipped := filepath.Join(dir, notifyName+".zip")
	m.run(t, runner.Command{Name: binary, Args: []string{"--notify-app", zipped}})

	holdsExactly(t, zipped, notifyName)
	m.run(t, runner.Command{Name: "ditto", Args: []string{"-x", "-k", zipped, dir}})
	app := filepath.Join(dir, notifyName)
	eachPartSigned(t, m, []signed{embeddedPart(m.project, app)}, codesign.TimestampSecure)
	notarisedByApple(t, m, app)
}

func TestSmoke_AZipOfTheAppVerifiesPartByPart(t *testing.T) {
	m := realMac(t)
	unpacked := m.unpack(t, native)
	dir := m.scratch(t)
	zipped := filepath.Join(dir, "Smoke.zip")
	if err := archive.Zip(t.Context(), runner.Exec{Env: m.tools}, zipped, unpacked, []string{appName}); err != nil {
		t.Fatal(err)
	}

	holdsExactly(t, zipped, appName)
	into := filepath.Join(dir, "unzipped")
	if err := archive.Unpack(t.Context(), runner.Exec{Env: m.tools}, zipped, into); err != nil {
		t.Fatal(err)
	}
	eachPartSigned(t, m, appParts(m.project, into), codesign.TimestampSecure)
	stapled(t, m, filepath.Join(into, appName))
	linkStays(t, filepath.Join(into, appName))
}

func TestSmoke_TheKeptAppPassesGatekeeperQuarantined(t *testing.T) {
	m := realMac(t)
	app := filepath.Join(m.unpack(t, native), appName)
	judged := filepath.Join(m.scratch(t), appName)
	m.run(t, runner.Command{Name: "ditto", Args: []string{app, judged}})
	quarantine := fmt.Sprintf("0081;%x;Safari;", time.Now().Unix())
	m.run(t, runner.Command{Name: "xattr", Args: []string{"-w", "com.apple.quarantine", quarantine, judged}})

	res := runner.Exec{Env: m.tools}.Run(t.Context(), runner.Command{Name: "spctl", Args: []string{"-a", "-vvv", "-t", "exec", judged}})

	if err := smoke.Accepted(res.Both()); err != nil {
		t.Errorf("spctl of a quarantined copy of the kept app (exit %d): %v", res.Code, err)
	}
}

func TestSmoke_VerifyPassesTheShippedPartsReadFromTheRealTools(t *testing.T) {
	m := realMac(t)
	folder := filepath.Join(m.scratch(t), "release")
	m.run(t, runner.Command{Name: "ditto", Args: []string{m.unpack(t, native), folder}})

	m.pressOK(t, m.fixture, "verify", folder)
}

func TestSmoke_VerifyRefusesAnAdHocSignatureNamingItsAuthorityAndTeam(t *testing.T) {
	m := realMac(t)
	folder := filepath.Join(m.scratch(t), "release")
	m.run(t, runner.Command{Name: "ditto", Args: []string{m.unpack(t, native), folder}})
	parts := signedParts(m.project, folder, filepath.Join(folder, binaryName))
	for _, s := range parts {
		m.run(t, runner.Command{Name: "codesign", Args: []string{"--force", "--sign", "-", "--identifier", s.part.Identifier, s.path}})
	}

	res := m.pressIn(t, m.fixture, m.env, "verify", "--dev", folder)

	if res.Code != 1 {
		t.Fatalf("press verify --dev of an ad hoc signed release exited %d, want 1", res.Code)
	}
	first := strings.Replace(parts[0].path, folder, "<folder>", 1)
	want := []string{fmt.Sprintf("press: %s isn't signed as .press.toml says: not signed by %s; not of team %s; no hardened runtime", first, developerID(t, m).Name, m.account.Team)}
	if got := smoke.Said(res.Both(), folder); !slices.Equal(got, want) {
		t.Errorf("press verify --dev of an ad hoc signed release says\n%q\nwant\n%q", got, want)
	}
}

// developerID is the signing keychain's one Developer ID identity, as
// security find-identity lists it.
func developerID(t *testing.T, m *mac) smoke.Identity {
	t.Helper()
	return oneIdentity(t, m, m.account.DeveloperID)
}

// oneIdentity is the signing keychain's one identity of kind, as security
// find-identity lists it, read by the smoke test alone.
func oneIdentity(t *testing.T, m *mac, kind string) smoke.Identity {
	t.Helper()
	listed := m.run(t, runner.Command{Name: "security", Args: []string{"find-identity", "-v", "-p", "codesigning", m.machine.Keychain}}).Stdout
	found := smoke.Identities(listed, kind)
	if len(found) != 1 {
		t.Fatalf("the signing keychain holds %d valid %s identities, want 1:\n%s", len(found), kind, listed)
	}
	return found[0]
}

func TestSmoke_OnlyTheNativeBinaryRunsAndTheOtherPassesByItsChipAndBuild(t *testing.T) {
	m := realMac(t)
	m.kept(t)
	archives := map[string]string{"arm64": armArchive, "amd64": intelArchive}
	other := map[string]string{"arm64": "amd64", "amd64": "arm64"}[runtime.GOARCH]
	ran, unrun := config.Target{OS: "darwin", Arch: runtime.GOARCH}, config.Target{OS: "darwin", Arch: other}
	built := filepath.Join(m.cache, "smoke", "work", "out", "darwin_"+other, binaryName)
	runs, chipsRead, infoRead := 0, false, false
	for _, argv := range loggedCommands(t, m) {
		switch {
		case filepath.Base(argv[0]) == binaryName, argv[0] == "arch" && (len(argv) < 2 || argv[1] != "-"+gobuild.Chip(ran)):
			t.Errorf("press ran %q, want no binary run but the one for this Mac's chip, %s", argv, ran)
		case argv[0] == "arch":
			runs++
		case slices.Equal(argv, []string{"lipo", "-archs", built}):
			chipsRead = true
		case slices.Equal(argv, []string{"go", "version", "-m", built}):
			infoRead = true
		}
	}
	if runs == 0 {
		t.Errorf("press's log shows no run of the %s binary for its version", ran)
	}
	if !chipsRead || !infoRead {
		t.Errorf("press's log shows lipo -archs %v and go version -m %v of %s, want press to have read both", chipsRead, infoRead, built)
	}
	binary := filepath.Join(m.unpack(t, archives[other]), binaryName)
	if got := strings.Fields(m.run(t, runner.Command{Name: "lipo", Args: []string{"-archs", binary}}).Stdout); !slices.Equal(got, []string{gobuild.Chip(unrun)}) {
		t.Errorf("lipo -archs %s = %q, want %s alone", binary, got, gobuild.Chip(unrun))
	}
	r := runner.Exec{Env: m.tools}
	info, err := gobuild.ReadInfo(t.Context(), r, binary)
	if err != nil {
		t.Fatal(err)
	}
	native, err := gobuild.ReadInfo(t.Context(), r, filepath.Join(m.unpack(t, archives[runtime.GOARCH]), binaryName))
	if err != nil {
		t.Fatal(err)
	}
	if unlike, differs := info.Unlike(native); info.Target != unrun || info.Revision != native.Revision || differs || info.CGO != native.CGO || info.Modified || native.Modified {
		t.Errorf("ReadInfo(%s) = %+v, want it built for %s as the %s binary was, unmodified: %+v; unlike it in %+v", binary, info, unrun, ran, native, unlike)
	}
}

// loggedCommands are the commands press logged in the release's log, each
// as its argv: a line that doesn't split as a shell reads it is output that
// happens to begin "$ ", and is skipped.
func loggedCommands(t *testing.T, m *mac) [][]string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(m.logs, releaseLog))
	if err != nil {
		t.Fatal(err)
	}
	var argvs [][]string
	for line := range strings.Lines(string(text)) {
		command, logged := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "$ ")
		if !logged || strings.HasSuffix(command, " (secret)") {
			continue
		}
		if argv, err := shell.Split(command); err == nil && len(argv) > 0 {
			argvs = append(argvs, argv)
		}
	}
	return argvs
}

func TestSmoke_DevSigningWorksOfflineOnEveryPart(t *testing.T) {
	m := realMac(t)
	folder := m.scratch(t)
	goEnv := []string{"GOFLAGS=", "GOWORK=off"}
	for _, script := range []string{"scripts/app", "scripts/notify-app"} {
		m.run(t, runner.Command{Name: script, Args: []string{folder, version}, Dir: m.fixture, Env: goEnv})
	}
	binary := filepath.Join(folder, "darwin_"+runtime.GOARCH, binaryName)
	m.run(t, runner.Command{
		Name: "go",
		Args: []string{"build", "-trimpath", "-ldflags", "-X main.version=" + version, "-o", binary, "./cmd/smoke"},
		Dir:  m.fixture,
		Env:  goEnv,
	})

	m.pressOfflineOK(t, m.fixture, "sign", "--dev", folder)
	m.pressOfflineOK(t, m.fixture, "verify", "--dev", folder)

	parts := append(signedParts(m.project, folder, binary), embeddedPart(m.project, filepath.Join(folder, notifyName)))
	eachPartSigned(t, m, parts, codesign.TimestampNone)
}

func TestSmoke_PublishDryRunDiffsTheTapsFormula(t *testing.T) {
	m := realMac(t)
	kept := m.kept(t)
	tip := m.tapTip(t, m.tap)

	res := m.pressOK(t, m.fixture, "run", "publish", version, "--dry-run")

	for _, name := range []string{armArchive, intelArchive, sumsFile} {
		if !strings.Contains(res.Both(), name) {
			t.Errorf("press run publish %s --dry-run says nothing of %s", version, name)
		}
	}
	formula := shownFormula(t, res, m.tap, formulaFile)
	if want := filledFormula(t, m, kept); formula != want {
		t.Errorf("press run publish --dry-run shows the formula\n%s\nwant it filled from the kept sums, as\n%s", formula, want)
	}
	if got := m.tapTip(t, m.tap); got != tip {
		t.Errorf("press run publish --dry-run moved the tap from %s to %s, and a dry run pushes nothing", tip, got)
	}
	rb := filepath.Join(m.scratch(t), "smoke.rb")
	if err := os.WriteFile(rb, []byte(formula), 0o600); err != nil {
		t.Fatal(err)
	}
	m.run(t, runner.Command{Name: "ruby", Args: []string{"-c", rb}})
}

// shownFormula is the formula a dry run of the tap block showed it would
// add to the tap at url, at path: the file its diff adds.
func shownFormula(t *testing.T, res runner.Result, url, path string) string {
	t.Helper()
	heading := fmt.Sprintf("Would push %s at %s to the tap, %s, changing:", path, version, url)
	diff, err := smoke.Shown(res.Both(), heading)
	if err != nil {
		t.Fatal(err)
	}
	formula, err := smoke.Added(diff)
	if err != nil {
		t.Fatalf("the tap block's dry run showed\n%s\n%v", diff, err)
	}
	return formula
}

func TestSmoke_TapPushesToABareRepo(t *testing.T) {
	m := realMac(t)
	dir := m.scratch(t)
	seed, err := m.newTap(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(dir, tapName)
	project := filepath.Join(dir, "project")
	hook := m.hookIn(t, project)
	before := snapshot(t, project)
	start := time.Now().Truncate(time.Second)
	r := &racing{
		Runner: runner.Exec{Env: slices.Concat(m.tools, []string{"GIT_CONFIG_GLOBAL=" + asSomeoneGlobally(t, dir)}, hook)},
		other:  func() { anotherRelease(t, m, seed, bare) },
	}
	clone := taprepo.New(filepath.Join(dir, "cache"), config.Tap{URL: bare, Formula: "Formula/{token}.rb", Cask: "Casks/{token}.rb"}, r, func(s string) { t.Log(s) })
	release, err := clone.Hold(&work.Holds{}, 4242, func(int) bool { return false }, func(s string) { t.Log(s) })
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	const formula = "class Smoke < Formula\n  version \"0.0.1\"\nend\n"
	change := taprepo.Change{Path: formulaFile, Message: "Update smoke formula to 0.0.1", Make: func(taprepo.Tree) (taprepo.File, error) {
		return taprepo.File{Text: formula}, nil
	}}

	got, err := clone.Push(t.Context(), change)

	if err != nil || got != taprepo.OutcomePushed || r.pushes != 2 {
		t.Fatalf("Push() = %v, %v, pushing %d times; want it pushed again from the tap's fresh tip, twice in all", got, err, r.pushes)
	}
	if log := m.run(t, runner.Command{Name: "git", Args: []string{"log", "--format=%s", "main"}, Dir: bare}).Stdout; log != "Update smoke formula to 0.0.1\nAnother release\nStart the tap\n" {
		t.Errorf("the tap's history is\n%s\nwant the formula on the other release, nothing merged", log)
	}
	if file := m.run(t, runner.Command{Name: "git", Args: []string{"show", "main:" + formulaFile}, Dir: bare}).Stdout; file != formula {
		t.Errorf("the tap's %s is\n%s\nwant\n%s", formulaFile, file, formula)
	}
	if again, err := clone.Push(t.Context(), change); err != nil || again != taprepo.OutcomeHeld {
		t.Errorf("Push() again = %v, %v; want %v: the tap holds the file", again, err, taprepo.OutcomeHeld)
	}
	if after := snapshot(t, project); !maps.Equal(after, before) {
		t.Errorf("Push(), run from a git hook in %s, changed that repository", project)
	}
	checkMadeAfter(t, m, bare, start)
}

// hookIn makes the repository project and is the environment a git hook in
// it hands on to what it runs: its repository, work tree, index and refs,
// and an author and dates of its own.
func (m *mac) hookIn(t *testing.T, project string) []string {
	t.Helper()
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "README.md"), []byte("# A project\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.commitAll(t.Context(), project, "Start the project", "make the project a git hook runs in"); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(project, ".git")
	return []string{
		"GIT_DIR=" + repo, "GIT_WORK_TREE=" + project, "GIT_INDEX_FILE=" + filepath.Join(repo, "index"),
		"GIT_REFERENCE_BACKEND=files://" + repo,
		"GIT_AUTHOR_NAME=A hook", "GIT_AUTHOR_DATE=@0 +0000", "GIT_COMMITTER_DATE=@0 +0000",
	}
}

// snapshot is what each file under dir holds, by its path, hashed.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	held := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		held[path] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return held
}

// checkMadeAfter fails the test where the tap bare's tip wasn't authored
// and committed by someone, at start or after: by the identity and on the
// clock git's own config and the Mac give it, not a hook's.
func checkMadeAfter(t *testing.T, m *mac, bare string, start time.Time) {
	t.Helper()
	got := m.run(t, runner.Command{Name: "git", Args: []string{"log", "-1", "--format=%an %at %ct", "main"}, Dir: bare}).Stdout
	var (
		author              string
		authored, committed int64
	)
	if _, err := fmt.Sscanf(got, "%s %d %d", &author, &authored, &committed); err != nil {
		t.Fatalf("the tap's tip reads %q: %v", got, err)
	}
	if author != "Someone" || authored < start.Unix() || committed < start.Unix() {
		t.Errorf("the tap's tip was authored by %s at %d and committed at %d; want Someone, both at %d or after", author, authored, committed, start.Unix())
	}
}

// anotherRelease pushes another formula to the tap bare, from its seed, a
// commit on what the tap held.
func anotherRelease(t *testing.T, m *mac, seed, bare string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(seed, "Formula"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(seed, "Formula", "other.rb"), []byte("class Other < Formula\nend\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", "--all"},
		append(asSomeone(), "commit", "--quiet", "--no-verify", "--message", "Another release"),
		{"push", "--quiet", bare, "HEAD:main"},
	} {
		m.run(t, runner.Command{Name: "git", Args: args, Dir: seed})
	}
}

// racing is a runner on which another release pushes to the tap the first
// time git pushes, so that push is rejected, as behind the tap's tip. It
// counts the pushes.
type racing struct {
	runner.Runner
	other  func()
	once   sync.Once
	pushes int
}

func (r *racing) Run(ctx context.Context, c runner.Command) runner.Result {
	if c.Name == "git" && slices.Contains(c.Args, "push") {
		r.once.Do(r.other)
		r.pushes++
	}
	return r.Runner.Run(ctx, c)
}

// filledFormula is the fixture's template filled by the smoke test itself
// from the kept sums, each chip's by its archive's name.
func filledFormula(t *testing.T, m *mac, kept string) string {
	t.Helper()
	sums := keptSums(t, kept)
	return smoke.Fill(readFile(t, filepath.Join(m.fixture, "packaging", "homebrew", "smoke.rb")), map[string]string{
		"version":             version,
		"sha256_darwin_arm64": sums[armArchive],
		"sha256_darwin_amd64": sums[intelArchive],
	})
}

func TestSmoke_SignatureProblemsReadRealCodesign(t *testing.T) {
	m := realMac(t)
	s := releaseSigner(t, m)
	dir := m.unpack(t, native)

	for _, part := range signedParts(m.project, dir, filepath.Join(dir, binaryName)) {
		t.Run(part.name, func(t *testing.T) {
			problems, err := s.Problems(t.Context(), codeOf(m, part), codesign.TimestampSecure)
			if err != nil || len(problems) > 0 {
				t.Errorf("Problems(%s) = %q, %v, want none", part.name, problems, err)
			}
		})
	}
}

func TestSmoke_SignatureProblemsNameAnAdHocSignaturesAuthorityTeamRuntimeAndTimestamp(t *testing.T) {
	m := realMac(t)
	s := releaseSigner(t, m)
	binary := filepath.Join(m.scratch(t), binaryName)
	m.run(t, runner.Command{Name: "ditto", Args: []string{filepath.Join(m.unpack(t, native), binaryName), binary}})
	m.run(t, runner.Command{Name: "codesign", Args: []string{"--force", "--sign", "-", "--identifier", m.project.Binary.Identifier, binary}})

	problems, err := s.Problems(t.Context(), codesign.Code{Path: binary, Identifier: m.project.Binary.Identifier}, codesign.TimestampSecure)

	want := []string{"not signed by " + s.Identity.Name, "not of team " + m.account.Team, "no hardened runtime", "no secure timestamp"}
	if err != nil || !slices.Equal(problems, want) {
		t.Errorf("Problems(an ad hoc signed binary) = %q, %v, want %q", problems, err, want)
	}
}

// releaseSigner is press's signer with the signing keychain's Developer ID
// identity, as press finds it.
func releaseSigner(t *testing.T, m *mac) codesign.Signer {
	t.Helper()
	machine, err := config.LoadMachine(m.config, m.home)
	if err != nil {
		t.Fatal(err)
	}
	k := keychain.New(runner.Exec{Env: m.tools}, m.getenv, machine, "/usr/bin/true")
	id, err := k.One(t.Context(), m.account.DeveloperID, m.account.Team)
	if err != nil {
		t.Fatal(err)
	}
	return codesign.Signer{R: runner.Exec{Env: m.tools}, Identity: id, Team: m.account.Team, Temp: t.TempDir()}
}

// codeOf is the part as press's codesign takes it, its entitlements in the
// fixture.
func codeOf(m *mac, s signed) codesign.Code {
	c := codesign.Code{Path: s.path, Identifier: s.part.Identifier}
	if s.part.Entitlements != "" {
		c.Entitlements = filepath.Join(m.fixture, s.part.Entitlements)
	}
	return c
}

func TestSmoke_BuildInfoReadsARealRelease(t *testing.T) {
	m := realMac(t)
	head := strings.TrimSpace(m.run(t, runner.Command{Name: "git", Args: []string{"rev-parse", "HEAD"}, Dir: m.fixture}).Stdout)

	for name, arch := range map[string]string{armArchive: "arm64", intelArchive: "amd64"} {
		t.Run(name, func(t *testing.T) {
			info, err := gobuild.ReadInfo(t.Context(), runner.Exec{Env: m.tools}, filepath.Join(m.unpack(t, name), binaryName))
			if err != nil {
				t.Fatal(err)
			}
			want := config.Target{OS: "darwin", Arch: arch}
			if info.Package != "example.com/smoke/cmd/smoke" || info.Target != want || !slices.Equal(info.Tags, []string{"notifyapp"}) ||
				info.Revision != head || info.Modified || info.CGO != "0" || info.Alike["-trimpath"] != "true" {
				t.Errorf("ReadInfo(%s) = %+v, want example.com/smoke/cmd/smoke for %v, tags notifyapp, revision %s, unmodified, CGO_ENABLED=0, -trimpath", name, info, want, head)
			}
		})
	}
}

func TestSmoke_BuildInfoReadsARealBuildOfAModifiedCheckout(t *testing.T) {
	m := realMac(t)
	clone := filepath.Join(m.scratch(t), "clone")
	m.run(t, runner.Command{Name: "git", Args: []string{"clone", "--quiet", m.fixture, clone}})
	if err := os.WriteFile(filepath.Join(clone, "untracked.txt"), []byte("not committed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(clone, "smoke-built")
	m.run(t, runner.Command{Name: "go", Args: []string{"build", "-o", binary, "./cmd/smoke"}, Dir: clone, Env: []string{"GOFLAGS=", "GOWORK=off"}})

	info, err := gobuild.ReadInfo(t.Context(), runner.Exec{Env: m.tools}, binary)

	if err != nil || !info.Modified {
		t.Errorf("ReadInfo(a build beside an untracked file) = %+v, %v, want it modified", info, err)
	}
}

func TestSmoke_TarIsReproducible(t *testing.T) {
	m := realMac(t)
	stage := m.unpack(t, native)
	dir := m.scratch(t)
	var sums []string

	for _, name := range []string{"first.tar.gz", "second.tar.gz"} {
		into := filepath.Join(dir, name)
		if err := archive.Tar(t.Context(), runner.Exec{Env: m.tools}, into, stage, []string{binaryName, appName}); err != nil {
			t.Fatal(err)
		}
		holdsExactly(t, into, binaryName, appName)
		sums = append(sums, sha256Of(t, into))
	}

	if sums[0] != sums[1] {
		t.Errorf("archive.Tar of one stage twice gave SHA-256s %s and %s, want one", sums[0], sums[1])
	}
}
