package smoke

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// notarised is the source Gatekeeper names for an app Apple notarised.
const notarised = "source=Notarized Developer ID"

// Accepted reads what spctl -a -vvv -t exec said of an app, refusing it
// unless Gatekeeper accepted it as notarised: a line ending ": accepted",
// and the line naming its source. It's the smoke test's own reading, so
// press's is judged against it, never by it.
func Accepted(spctl string) error {
	var accepted, fromApple bool
	for line := range strings.Lines(spctl) {
		line = strings.TrimSpace(line)
		accepted = accepted || strings.HasSuffix(line, ": accepted")
		fromApple = fromApple || line == notarised
	}
	switch {
	case !accepted:
		return fmt.Errorf("gatekeeper didn't accept it: %s", strings.TrimSpace(spctl))
	case !fromApple:
		return fmt.Errorf("gatekeeper accepted it, but not as notarised (%s): %s", notarised, strings.TrimSpace(spctl))
	}
	return nil
}

// sumLine is a line of a sums file as shasum -a 256 writes it.
var sumLine = regexp.MustCompile(`^([0-9a-f]{64})  (\S.*)$`)

// Sums reads a sums file as shasum -a 256 writes it, each archive's name to
// its SHA-256, refusing a line of another shape or a name given twice.
func Sums(text string) (map[string]string, error) {
	sums := make(map[string]string)
	for line := range strings.Lines(text) {
		line = strings.TrimSuffix(line, "\n")
		m := sumLine.FindStringSubmatch(line)
		if m == nil {
			return nil, fmt.Errorf("a sums line isn't as shasum -a 256 writes it: %q", line)
		}
		if _, twice := sums[m[2]]; twice {
			return nil, fmt.Errorf("the sums name %s twice", m[2])
		}
		sums[m[2]] = m[1]
	}
	if len(sums) == 0 {
		return nil, errors.New("the sums file is empty")
	}
	return sums, nil
}
