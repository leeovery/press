package fakemac

import (
	"fmt"
	"slices"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// codesign simulates codesign, by its mode: --sign signs, by codesignSign;
// --extract-certificates writes the signer's certificate, by codesignCerts;
// --verify checks the seal of what a path holds, by verify, its links with
// --strict and its parts with --deep; -dvv and -d --entitlements read the
// signature it carries.
func (m *Mac) codesign(c runner.Command) runner.Result {
	args := c.Args
	if len(args) == 0 {
		return m.unexpected(c)
	}
	path := args[len(args)-1]
	switch {
	case slices.Contains(args, "--sign"):
		return m.codesignSign(c)
	case slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--extract-certificates") }):
		return m.codesignCerts(c)
	case slices.Contains(args, "--verify"):
		return verify(path, verifying{strict: slices.Contains(args, "--strict"), deep: slices.Contains(args, "--deep")})
	}
	built, err := ReadBuilt(path)
	if err != nil {
		return failed(1, err.Error())
	}
	sig := built.Signature
	if sig == nil {
		return failed(1, path+": code object is not signed at all")
	}
	switch {
	case args[0] == "-dvv":
		return runner.Result{Stderr: details(path, sig)}
	case args[0] == "-d" && slices.Contains(args, "--entitlements"):
		return ok(sig.Entitlements)
	}
	return m.unexpected(c)
}

// details is what codesign -dvv says of a signature, on its stderr.
func details(path string, sig *Signature) string {
	flags := "0x0(none)"
	if sig.Runtime {
		flags = "0x10000(runtime)"
	}
	when := "Signed Time=20 Nov 2026 at 10:00:00"
	if sig.Timestamp {
		when = "Timestamp=20 Nov 2026 at 10:00:00"
	}
	lines := []string{
		"Executable=" + path,
		"Identifier=" + sig.Identifier,
		fmt.Sprintf("CodeDirectory v=20500 size=1 flags=%s hashes=1+7 location=embedded", flags),
		"Authority=" + sig.Authority,
		"Authority=Developer ID Certification Authority",
		"Authority=Apple Root CA",
		when,
		"TeamIdentifier=" + sig.Team,
	}
	return strings.Join(lines, "\n") + "\n"
}
