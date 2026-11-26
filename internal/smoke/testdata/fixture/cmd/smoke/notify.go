//go:build notifyapp

package main

import _ "embed"

// notifyApp is SmokeNotify.app, signed and zipped into the tree by press as
// it builds, before the binary.
//
//go:embed SmokeNotify.app.zip
var notifyApp []byte
