package devid

import (
	"context"

	"github.com/leeovery/press/internal/job"
)

// CheckNotary is the check item that the App Store Connect key can be read,
// and notarytool signs in with it, unlocking no keychain.
func CheckNotary(ctx context.Context, j *job.Job) ([]job.Finding, error) {
	tool := notaryTool(j)
	if err := tool.Readable(); err != nil {
		return nil, err
	}
	if err := tool.History(ctx); err != nil {
		return nil, err
	}
	return []job.Finding{{Label: "notarytool", Text: "signs in with App Store Connect key " + j.Account.ASC.KeyID}}, nil
}
