package tap

import (
	"github.com/leeovery/press/internal/config"
	"github.com/leeovery/press/internal/failure"
)

// Patch changes current, the tap's file of kind, to values' version and
// sums.
func Patch(kind config.TapKind, current string, values Values) (string, error) {
	return "", failure.Failf("%s isn't built yet", "tap.Patch")
}
