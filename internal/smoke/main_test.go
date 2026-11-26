//go:build !smoke

package smoke_test

import (
	"testing"

	"github.com/leeovery/press/internal/testguard"
)

// The harness's own tests run guarded; the smoke test, built under its tag,
// runs outside the guard, against the real tools.
func TestMain(m *testing.M) { testguard.Main(m) }
