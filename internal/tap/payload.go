package tap

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"

	"github.com/leeovery/press/internal/config"
)

// Payload is what the tap's workflow reads from a dispatch: the tool, the
// kind of file and the version, the file whole, and the random part of the
// run's title that tells this dispatch's run from any other.
type Payload struct {
	Tool    string
	Kind    config.TapKind
	Version string
	// Content is the file as the tap is to hold it.
	Content  string
	Dispatch string
	// DryRun has the workflow show what it would write, and write nothing.
	DryRun bool
}

// dispatchBody is a repository dispatch's body as GitHub reads it.
type dispatchBody struct {
	EventType     string        `json:"event_type"`
	ClientPayload clientPayload `json:"client_payload"`
}

// clientPayload is the payload as write-formula.yml reads it.
type clientPayload struct {
	Tool          string         `json:"tool"`
	Kind          config.TapKind `json:"kind"`
	Version       string         `json:"version"`
	Content       string         `json:"content"`
	ContentSHA256 string         `json:"content_sha256"`
	Dispatch      string         `json:"dispatch"`
	DryRun        bool           `json:"dry_run"`
}

// NewDispatch is a dispatch's random part: 8 hex digits.
func NewDispatch() string {
	var b [4]byte
	_, _ = rand.Read(b[:]) // crypto/rand's Read never fails: it crashes the program first.
	return hex.EncodeToString(b[:])
}

// JSON is the dispatch's body, its event type event: the content in base64,
// beside its sha256 in hex, which the workflow checks it against.
func (p Payload) JSON(event string) ([]byte, error) {
	sum := sha256.Sum256([]byte(p.Content))
	return json.Marshal(dispatchBody{
		EventType: event,
		ClientPayload: clientPayload{
			Tool:          p.Tool,
			Kind:          p.Kind,
			Version:       p.Version,
			Content:       base64.StdEncoding.EncodeToString([]byte(p.Content)),
			ContentSHA256: hex.EncodeToString(sum[:]),
			Dispatch:      p.Dispatch,
			DryRun:        p.DryRun,
		},
	})
}

// RunTitle is the title of the run the dispatch starts, as write-formula.yml's
// run-name gives it.
func (p Payload) RunTitle() string {
	return fmt.Sprintf("Write %s %s v%s (%s)", p.Kind, p.Tool, p.Version, p.Dispatch)
}

// File is the tap's file a tool's output of kind is written to, as the tap's
// workflow derives it; "" for a kind that's neither formula nor cask.
func File(kind config.TapKind, token string) string {
	switch kind {
	case config.TapKindFormula:
		return "Formula/" + token + ".rb"
	case config.TapKindCask:
		return "Casks/" + token + ".rb"
	}
	return ""
}
