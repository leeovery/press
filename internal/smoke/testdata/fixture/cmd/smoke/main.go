// Command smoke is the smoke test's binary: it prints its version, and
// writes out the notifications' app it embeds, as switchboard does.
package main

import (
	"fmt"
	"os"
)

// version is stamped by the build's -ldflags.
var version = "dev"

func main() {
	switch {
	case len(os.Args) == 2 && os.Args[1] == "--version":
		fmt.Println("smoke version " + version)
	case len(os.Args) == 3 && os.Args[1] == "--notify-app":
		if err := writeNotifyApp(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, "smoke:", err)
			os.Exit(1)
		}
	default:
		fmt.Println("smoke")
	}
}

// writeNotifyApp writes the zip of the notifications' app the binary embeds
// to path.
func writeNotifyApp(path string) error {
	if len(notifyApp) == 0 {
		return fmt.Errorf("built without the notifyapp tag, so it holds no notifications' app")
	}
	return os.WriteFile(path, notifyApp, 0o644)
}
