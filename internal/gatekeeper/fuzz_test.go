package gatekeeper_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/press/internal/gatekeeper"
)

func FuzzAcceptedAsNotarised(f *testing.F) {
	for _, seed := range []string{
		"/Users/someone/kit.app: accepted\nsource=Notarized Developer ID\norigin=Developer ID Application: Example Ltd (ABCDE12345)\n",
		"/Users/someone/kit.app: rejected\nsource=Unnotarized Developer ID\norigin=Developer ID Application: Example Ltd (ABCDE12345)\n",
		"/Users/someone/kit.app: rejected (the code is valid but does not seem to be an app)\norigin=Developer ID Application: Example Ltd (ABCDE12345)\n",
		"/Users/someone/kit.app: code object is not signed at all",
		"",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, verdict string) {
		accepted := gatekeeper.AcceptedAsNotarised(verdict)
		lines := strings.Split(verdict, "\n")
		backwards := slices.Clone(lines)
		slices.Reverse(backwards)
		reversed := strings.Join(backwards, "\n")
		if got := gatekeeper.AcceptedAsNotarised(reversed); got != accepted {
			t.Errorf("AcceptedAsNotarised(%q) = %t, but %t of its lines reversed", verdict, accepted, got)
		}
		unsourced := strings.Join(slices.DeleteFunc(lines, func(l string) bool { return l == "source=Notarized Developer ID" }), "\n")
		if gatekeeper.AcceptedAsNotarised(unsourced) {
			t.Errorf("AcceptedAsNotarised(%q) = true, want false: no line says it's notarised", unsourced)
		}
	})
}
