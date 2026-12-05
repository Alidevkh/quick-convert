package platform

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
)

// The notification text must only come from environment variables, never
// be pasted into the script: a file name like  it's "mine".mov  must not be
// able to break (or inject into) the PowerShell script.
func TestToastScriptUsesEnvOnly(t *testing.T) {
	for _, want := range []string{"$env:QC_TITLE", "$env:QC_BODY"} {
		if !strings.Contains(ToastScript, want) {
			t.Errorf("script does not use %s", want)
		}
	}
	for _, bad := range []string{"%s", "{0}", "%v"} {
		if strings.Contains(ToastScript, bad) {
			t.Errorf("script contains placeholder %q", bad)
		}
	}
}

func TestEncodeCommandIsUTF16Base64(t *testing.T) {
	// "A" in UTF-16LE is 0x41 0x00, which is "QQA=" in base64.
	if got := encodeCommand("A"); got != "QQA=" {
		t.Errorf("got %q", got)
	}
}

// The "Which pages?" box: text comes from environment variables (never
// pasted into the script), and the answer is printed as UTF-8 so Arabic
// digits survive.
func TestAskScript(t *testing.T) {
	for _, want := range []string{"$env:QC_PROMPT", "$env:QC_TITLE", "ShowDialog", "UTF8"} {
		if !strings.Contains(AskScript, want) {
			t.Errorf("AskScript does not contain %s", want)
		}
	}
	if got := AskPrompt(12); got != "Which pages? (1-12)\n\nExamples:  1-3, 5   or   5, 1-3" {
		t.Errorf("prompt = %q", got)
	}
}

// The box must be visible and in front: no HideWindow (it would hide the
// box itself), a TopMost form, and UTF-8 without a byte-order mark.
func TestAskBoxVisibleAndClean(t *testing.T) {
	if hide, flags := askProcessFlags(); hide || flags != 0x08000000 {
		t.Errorf("hide=%v flags=%#x, want no HideWindow and CREATE_NO_WINDOW only", hide, flags)
	}
	for _, want := range []string{"TopMost = $true", "Activate()", "UTF8Encoding $false"} {
		if !strings.Contains(AskScript, want) {
			t.Errorf("AskScript does not contain %q", want)
		}
	}
}

// A notification opens its file only through the QC_OPEN variable, never
// by pasting the path into the script.
func TestToastScriptOpensFromEnv(t *testing.T) {
	for _, want := range []string{"$env:QC_OPEN", "EscapeDataString", "'quickconvert:'", `AppUserModelId\QuickConvert`} {
		if !strings.Contains(ToastScript, want) {
			t.Errorf("script does not contain %s", want)
		}
	}
}

func TestPathFromLink(t *testing.T) {
	abs, _ := filepath.Abs(filepath.Join("photos", "my trip", "صورة.jpg"))
	link := LinkScheme + url.PathEscape(abs)
	if got, ok := PathFromLink(link); !ok || got != abs {
		t.Errorf("%s -> %q %v, want %q", link, got, ok, abs)
	}
	if got, ok := PathFromLink("QuickConvert:" + url.PathEscape(abs)); !ok || got != abs {
		t.Errorf("upper case: %q %v", got, ok)
	}
	for _, bad := range []string{"", "quickconvert:", "quickconvert:relative%2Fa.jpg", "https://example.com", "quickconvert:%zz"} {
		if got, ok := PathFromLink(bad); ok {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}
