package fakemac

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/leeovery/press/internal/runner"
)

// ticketFile is where a bundle's stapled ticket is kept: in its own
// signature's folder, which its seal leaves out, as codesign's seal leaves
// out a real ticket, so stapling breaks no signature and a copy carries it.
const ticketFile = "fake-ticket"

// stapler simulates xcrun stapler: staple writes Apple's ticket into a
// bundle Apple notarised as it's signed now, and validate checks the ticket
// a bundle holds is for its signature as it is now.
func (m *Mac) stapler(c runner.Command) runner.Result {
	if len(c.Args) != 3 {
		return m.unexpected(c)
	}
	switch path := c.Args[2]; c.Args[1] {
	case "staple":
		return m.Notary.staple(path)
	case "validate":
		return validate(path)
	}
	return m.unexpected(c)
}

func (n *Notary) staple(path string) runner.Result {
	ticket, token, res := ticketOf(path)
	if res != nil {
		return *res
	}
	if !n.notarised(token) {
		return failed(65, "Processing: "+path+"\nCloudKit query for "+filepath.Base(path)+" failed due to \"Record not found\".\nThe staple and validate action failed! Error 65.")
	}
	if err := os.WriteFile(ticket, []byte(token), 0o644); err != nil {
		return failed(1, "fakemac: "+err.Error())
	}
	return ok("Processing: " + path + "\nThe staple and validate action worked!\n")
}

func validate(path string) runner.Result {
	ticket, token, res := ticketOf(path)
	if res != nil {
		return *res
	}
	stapled, err := os.ReadFile(ticket)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return failed(1, "fakemac: "+err.Error())
	}
	if token == "" || string(stapled) != token {
		return failed(65, "Processing: "+path+"\n"+path+" does not have a ticket stapled to it.")
	}
	return ok("Processing: " + path + "\nThe validate action worked!\n")
}

// ticketOf is where the bundle at path keeps its ticket, and its
// signature's token, "" where it's unsigned; or what stapler says of a path
// that's no bundle.
func ticketOf(path string) (string, string, *runner.Result) {
	b, isBundle, err := bundleAt(path)
	switch {
	case err != nil:
		refused := failed(1, err.Error())
		return "", "", &refused
	case !isBundle:
		refused := failed(68, "Processing: "+path+"\n"+path+" isn't a bundle stapler can staple: a bare binary can't hold a ticket.")
		return "", "", &refused
	}
	built, err := ReadBuilt(path)
	if err != nil {
		refused := failed(1, err.Error())
		return "", "", &refused
	}
	token := ""
	if built.Signature != nil {
		token = built.Signature.Token
	}
	return filepath.Join(b.own, ticketFile), token, nil
}
