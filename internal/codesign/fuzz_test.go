package codesign_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/codesign"
	"github.com/leeovery/press/internal/keychain"
)

// signedAsWanted are the lines codesign -dvv prints of a signature with
// nothing for Problems to find: the identifier, identity and team its
// fuzz target asks for, the hardened runtime and a secure timestamp.
const signedAsWanted = `Identifier=com.example.kit.cli
CodeDirectory v=20500 size=1 flags=0x10000(runtime) hashes=1+7 location=embedded
Authority=Developer ID Application: Example Ltd (ABCDE12345)
Timestamp=26 Nov 2026 at 09:30:00
TeamIdentifier=ABCDE12345`

// wantedLine is a line codesign -dvv prints of a signature as Problems
// wants it: says reports whether a line could be it, as broadly as any
// reading of codesign's words might take it, and problem is what Problems
// says where no line is.
type wantedLine struct {
	says    func(line string) bool
	problem string
}

func wantedLines() []wantedLine {
	holds := func(text string) func(string) bool {
		return func(line string) bool { return strings.Contains(line, text) }
	}
	return []wantedLine{
		{says: holds("Identifier=com.example.kit.cli"), problem: "not signed as com.example.kit.cli"},
		{says: holds("Authority=Developer ID Application: Example Ltd (ABCDE12345)"), problem: "not signed by Developer ID Application: Example Ltd (ABCDE12345)"},
		{says: holds("TeamIdentifier=ABCDE12345"), problem: "not of team ABCDE12345"},
		{says: holds("(runtime)"), problem: "no hardened runtime"},
		{says: holds("Timestamp="), problem: "no secure timestamp"},
	}
}

func FuzzDetailProblems(f *testing.F) {
	for _, seed := range []string{
		"Executable=/Users/someone/kit\n" + signedAsWanted + "\nRuntime Version=15.0.0\nSealed Resources=none\nInternal requirements count=1 size=180\n",
		"Executable=/Users/someone/kit\nIdentifier=com.example.kit.cli\nCodeDirectory v=20400 size=1 flags=0x0(none) hashes=1+2 location=embedded\nSignature=adhoc\nTeamIdentifier=not set\n",
		"/Users/someone/kit: code object is not signed at all",
		"",
	} {
		f.Add(seed)
	}
	s := codesign.Signer{Identity: keychain.Identity{Name: "Developer ID Application: Example Ltd (ABCDE12345)"}, Team: "ABCDE12345"}
	c := codesign.Code{Path: "/Users/someone/kit", Identifier: "com.example.kit.cli"}
	f.Fuzz(func(t *testing.T, shown string) {
		codesign.DetailProblems(s, shown, c, codesign.TimestampSecure)
		lines := strings.Split(shown+"\n"+signedAsWanted, "\n")
		for _, w := range wantedLines() {
			without := strings.Join(slices.DeleteFunc(slices.Clone(lines), w.says), "\n")
			if got := codesign.DetailProblems(s, without, c, codesign.TimestampSecure); !slices.Contains(got, w.problem) {
				t.Errorf("DetailProblems(%q) = %q, want %q among them: no line could say otherwise", without, got, w.problem)
			}
		}
	})
}
