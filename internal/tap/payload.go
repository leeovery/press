package tap

import (
	"github.com/leeovery/press/internal/failure"
)

// Payload is what the tap's workflow reads from a dispatch.
type Payload struct {
	Tool, Kind, Version, Content, ContentSHA256, Dispatch string
	DryRun                                                bool
}

// JSON is the dispatch's body, its event type event.
func (p Payload) JSON(event string) ([]byte, error) {
	return nil, failure.Failf("%s isn't built yet", "tap.Payload.JSON")
}
