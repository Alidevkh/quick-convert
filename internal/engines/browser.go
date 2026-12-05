package engines

// The web browser turns web pages (HTML) into PDFs. It is not bundled:
// Microsoft Edge comes with every Windows 10 and 11, and it draws a page
// exactly as you see it when browsing (Arabic, modern layouts, scripts).

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// Browser is the engine name of the web browser, for Run and Path.
const Browser = "browser"

// browserPaths lists where Edge (then Chrome) is installed on Windows.
func browserPaths() []string {
	var out []string
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")} {
		if root == "" {
			continue
		}
		out = append(out, filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"))
	}
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LocalAppData")} {
		if root == "" {
			continue
		}
		out = append(out, filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"))
	}
	return out
}

// browserNames are the browser program names looked for on the PATH
// (on Linux and macOS, where the tests run).
var browserNames = []string{"msedge", "microsoft-edge", "google-chrome", "chromium", "chromium-browser"}

// findBrowser returns the full path of Edge or Chrome.
func findBrowser() (string, error) {
	if runtime.GOOS == "windows" {
		for _, p := range browserPaths() {
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p, nil
			}
		}
	}
	for _, name := range browserNames {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", &MissingError{Name: Browser}
}
