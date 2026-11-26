package xcode

import (
	"fmt"
	"strings"
)

// Destination is where an export sends the archive, as ExportOptions names
// it.
type Destination string

// The destinations.
const (
	// DestinationExport writes an .ipa.
	DestinationExport Destination = "export"
	// DestinationUpload sends it to App Store Connect.
	DestinationUpload Destination = "upload"
)

// Options are the ExportOptions of an App Store Connect export.
type Options struct {
	// Team is the team it's signed for.
	Team string
	// InternalOnly is a build for internal testing alone on TestFlight.
	InternalOnly bool
	Destination  Destination
}

// option is one of ExportOptions' keys and its value, a string or a bool.
type option struct {
	key   string
	value any
}

// options are o's keys and values, by key, as a plist orders them: automatic
// signing, symbols uploaded, and the version and build number left as press
// set them, which Xcode would otherwise change as it uploads.
func (o Options) options() []option {
	return []option{
		{"destination", string(o.Destination)},
		{"manageAppVersionAndBuildNumber", false},
		{"method", "app-store-connect"},
		{"signingStyle", "automatic"},
		{"teamID", o.Team},
		{"testFlightInternalTestingOnly", o.InternalOnly},
		{"uploadSymbols", true},
	}
}

// Plist is o as the plist xcodebuild -exportOptionsPlist reads, written as
// the Python press's plistlib wrote it.
func (o Options) Plist() []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n<dict>\n")
	for _, opt := range o.options() {
		b.WriteString("\t<key>" + escape(opt.key) + "</key>\n")
		switch v := opt.value.(type) {
		case bool:
			fmt.Fprintf(&b, "\t<%t/>\n", v)
		default:
			b.WriteString("\t<string>" + escape(fmt.Sprint(v)) + "</string>\n")
		}
	}
	b.WriteString("</dict>\n</plist>\n")
	return []byte(b.String())
}

// String is o as press says it: each key and its value.
func (o Options) String() string {
	said := make([]string, 0, len(o.options()))
	for _, opt := range o.options() {
		said = append(said, fmt.Sprint(opt.key, " ", opt.value))
	}
	return strings.Join(said, ", ")
}

// escape is text as plist XML writes it.
func escape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}
