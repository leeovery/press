package fakemac

import (
	"slices"
	"strings"

	"github.com/leeovery/press/internal/runner"
)

// spctl simulates spctl -a -vvv -t exec, Gatekeeper's verdict on an app, on
// its stderr: accepted as notarised where its signature verifies, by a
// Developer ID, and Apple notarised it as it's signed now, its ticket
// stapled or not, as Gatekeeper asks Apple of one without; else rejected,
// saying why.
func (m *Mac) spctl(c runner.Command) runner.Result {
	if len(c.Args) != 5 || !slices.Equal(c.Args[:4], []string{"-a", "-vvv", "-t", "exec"}) {
		return m.unexpected(c)
	}
	return m.Notary.assess(c.Args[4])
}

func (n *Notary) assess(path string) runner.Result {
	broken, err := verifying{strict: true, deep: true}.fault(path)
	switch {
	case err != nil:
		return failed(1, err.Error())
	case broken != "":
		return failed(3, broken)
	}
	_, isBundle, err := bundleAt(path)
	if err != nil {
		return failed(1, err.Error())
	}
	built, err := ReadBuilt(path)
	if err != nil {
		return failed(1, err.Error())
	}
	sig := built.Signature
	origin := "origin=" + sig.Authority
	switch {
	case !isBundle:
		return failed(3, path+": rejected (the code is valid but does not seem to be an app)\n"+origin)
	case !isDeveloperID(sig.Authority):
		kind, _, _ := strings.Cut(sig.Authority, ":")
		return failed(3, path+": rejected\nsource="+kind+"\n"+origin)
	case !n.notarised(sig.Token):
		return failed(3, path+": rejected\nsource=Unnotarized Developer ID\n"+origin)
	}
	return runner.Result{Stderr: path + ": accepted\nsource=Notarized Developer ID\n" + origin + "\n"}
}
