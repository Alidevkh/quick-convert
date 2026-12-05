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

// LibreOffice is the engine name of LibreOffice, used for Word, Excel and
// PowerPoint files when Microsoft Office isn't installed.
const LibreOffice = "libreoffice"

// PowerShell runs the scripts that drive Microsoft Office.
const PowerShell = "powershell"

// libreOfficePaths lists where LibreOffice is installed on Windows.
func libreOfficePaths() []string {
	var out []string
	for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)")} {
		if root != "" {
			out = append(out, filepath.Join(root, "LibreOffice", "program", "soffice.exe"))
		}
	}
	return out
}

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

// findInstalled returns the full path of a program installed on the
// computer (not bundled): first where its installer puts it on Windows,
// then by one of its names on the PATH.
func findInstalled(engine string, windowsPaths []string, names ...string) (string, error) {
	if runtime.GOOS == "windows" {
		for _, p := range windowsPaths {
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p, nil
			}
		}
	}
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil {
			return p, nil
		}
	}
	return "", &MissingError{Name: engine}
}
