//go:build !windows

package platform

// Stand-in for notifications when running outside Windows.

import (
	"fmt"
	"os"
)

// Notify prints the message instead of showing a notification (used when
// running outside Windows, e.g. during development).
func Notify(title, body string) {
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, body)
}

// NotifyDone is Notify for a finished job.
func NotifyDone(title, body, open string) {
	fmt.Fprintf(os.Stderr, "%s: %s (%s)\n", title, body, open)
}

// ShowFile only prints the path outside Windows.
func ShowFile(path string) {
	fmt.Fprintln(os.Stderr, "show:", path, parentDir(path))
}
