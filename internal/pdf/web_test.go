package pdf

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"quickconvert/internal/engines"
	"quickconvert/internal/testutil"
)

// needBrowser skips the test when no Edge or Chrome is installed.
func needBrowser(t *testing.T) {
	t.Helper()
	testutil.Need(t, "mutool")
	if _, err := engines.Default().Path(engines.Browser); err != nil {
		t.Skip("no Edge or Chrome installed")
	}
}

func TestPreparePage(t *testing.T) {
	const a4 = `<style>@page{size:A4}</style>`
	cases := []struct{ name, ext, in, want string }{
		{"head", ".html", `<!DOCTYPE html><html><head><title>x</title></head><body>hi</body></html>`,
			`<!DOCTYPE html><html><head><base href="../">` + a4 + `<title>x</title></head><body>hi</body></html>`},
		{"head with attributes, upper case", ".htm", "<HTML dir=rtl><HEAD lang=ar>\n<body>",
			"<HTML dir=rtl><HEAD lang=ar><base href=\"../\">" + a4 + "\n<body>"},
		{"<header> is not <head>", ".html", `<html lang="ar"><body><header>top</header>`,
			`<html lang="ar"><base href="../">` + a4 + `<body><header>top</header>`},
		{"fragment after doctype", ".html", "<!doctype html>\n<p>hi</p>",
			"<!doctype html><base href=\"../\">" + a4 + "\n<p>hi</p>"},
		{"bare fragment", ".html", `<p>hi</p>`, `<base href="../">` + a4 + `<p>hi</p>`},
		{"own base kept", ".html", `<head><base href="https://example.com/"></head>`,
			`<head>` + a4 + `<base href="https://example.com/"></head>`},
		{"saved single-file page", ".mhtml", "Content-Type: text/html\r\n\r\n<html><head><meta charset=3D\"utf-8\">",
			"Content-Type: text/html\r\n\r\n<html><head>" + a4 + "<meta charset=3D\"utf-8\">"},
		{"saved page packed as base64", ".mht", "Content-Transfer-Encoding: base64\r\n\r\nPGh0bWw+", "Content-Transfer-Encoding: base64\r\n\r\nPGh0bWw+"},
		{"UTF-16", ".html", "\xff\xfe<\x00h\x00", "\xff\xfe<\x00h\x00"},
	}
	for _, c := range cases {
		if got := string(PreparePage([]byte(c.in), c.ext)); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// An Arabic invoice with a picture in a sub-folder, two columns side by
// side and a line written by a script: printed on A4, with no date or file
// name added at the top and bottom.
func TestWebPage(t *testing.T) {
	needBrowser(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "images"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.MakeImage(t, filepath.Join(dir, "images"), "logo.png", 200, 100, false)
	in := filepath.Join(dir, "فاتورة.html")
	page := `<!DOCTYPE html><html lang="ar" dir="rtl"><head><meta charset="utf-8"><title>Invoice</title>
<style>.row{display:flex} .box{flex:1;background:#ddd}</style></head><body>
<h1>فاتورة رقم 7</h1><img src="images/logo.png">
<div class="row"><div class="box">Left column</div><div class="box">Right column</div></div>
<script>document.write('<p>Written by script</p>')</script></body></html>`
	if err := os.WriteFile(in, []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := testutil.RunHandler(t, WebPage, in, "pdf")
	if err != nil {
		t.Fatal(err)
	}
	if r.Outputs[0] != filepath.Join(dir, "فاتورة.pdf") {
		t.Fatalf("output %v", r.Outputs)
	}
	info := testutil.Run(t, "mutool", "info", r.Outputs[0])
	if !strings.Contains(info, "Pages: 1") || !isA4(info) {
		t.Errorf("want one A4 page: %s", info)
	}
	if !strings.Contains(info, "] 200x100 ") {
		t.Errorf("the picture next to the page is missing: %s", info)
	}
	text := testutil.Run(t, "mutool", "draw", "-q", "-F", "txt", "-o", "-", r.Outputs[0])
	for _, want := range []string{"Written by script", "Left column", "Right column"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
	// Arabic comes back as joined letter shapes (U+FE70-U+FEFF).
	if !strings.ContainsAny(text, "ﻓﺗﺎ") {
		t.Errorf("Arabic text missing: %s", text)
	}
	stext := testutil.Run(t, "mutool", "draw", "-q", "-F", "stext", "-o", "-", r.Outputs[0])
	if !sideBySide(stext) {
		t.Errorf("columns not side by side: %s", text)
	}
	for _, unwanted := range []string{"Invoice", ".html", ".qc-", "/"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("header or footer added (%q): %s", unwanted, text)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "qc-browser-*")); len(left) > 0 {
		t.Errorf("browser profile left behind: %v", left)
	}
}

// isA4 reports whether mutool info shows an A4 page (595 x 842 points).
func isA4(info string) bool {
	return strings.Contains(info, "[ 0 0 594.9") && strings.Contains(info, " 841.9")
}

// sideBySide reports whether two lines of text in MuPDF's structured text
// start at the same height (the two columns of a flex row).
func sideBySide(stext string) bool {
	seen := map[string]bool{}
	for _, m := range regexp.MustCompile(`<line bbox="[0-9.]+ ([0-9.]+) `).FindAllStringSubmatch(stext, -1) {
		if seen[m[1]] {
			return true
		}
		seen[m[1]] = true
	}
	return false
}

// A page that sets its own paper size keeps it.
func TestWebPageOwnPaperSize(t *testing.T) {
	needBrowser(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "receipt.htm")
	if err := os.WriteFile(in, []byte(`<html><head><style>@page{size:A5}</style></head><body>Receipt</body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := testutil.RunHandler(t, WebPage, in, "pdf")
	if err != nil {
		t.Fatal(err)
	}
	if info := testutil.Run(t, "mutool", "info", r.Outputs[0]); !strings.Contains(info, "[ 0 0 420 594.9") {
		t.Errorf("want A5: %s", info)
	}
}

// A page saved by the browser as a single file (.mhtml), with its picture
// packed inside.
func TestWebPageMHTML(t *testing.T) {
	needBrowser(t)
	dir := t.TempDir()
	logo, err := os.ReadFile(testutil.MakeImage(t, t.TempDir(), "logo.png", 120, 60, false))
	if err != nil {
		t.Fatal(err)
	}
	mhtml := strings.ReplaceAll(`From: <Saved by Blink>
Snapshot-Content-Location: https://example.com/article
Subject: Article
MIME-Version: 1.0
Content-Type: multipart/related;
	type="text/html";
	boundary="----MultipartBoundary--x"

------MultipartBoundary--x
Content-Type: text/html
Content-ID: <frame-1@mhtml.blink>
Content-Transfer-Encoding: quoted-printable
Content-Location: https://example.com/article

<!DOCTYPE html><html><head><meta http-equiv=3D"Content-Type" content=3D"text/html; charset=3DUTF-8"></head><body><p>Saved article text</p><img src=3D"https://example.com/logo.png"></body></html>
------MultipartBoundary--x
Content-Type: image/png
Content-Transfer-Encoding: base64
Content-Location: https://example.com/logo.png

`+base64.StdEncoding.EncodeToString(logo)+`

------MultipartBoundary--x--
`, "\n", "\r\n")
	in := filepath.Join(dir, "article.mhtml")
	if err := os.WriteFile(in, []byte(mhtml), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := testutil.RunHandler(t, WebPage, in, "pdf")
	if err != nil {
		t.Fatal(err)
	}
	info := testutil.Run(t, "mutool", "info", r.Outputs[0])
	if !isA4(info) || !strings.Contains(info, "] 120x60 ") {
		t.Errorf("want A4 with the packed picture: %s", info)
	}
	if text := testutil.Run(t, "mutool", "draw", "-q", "-F", "txt", "-o", "-", r.Outputs[0]); !strings.Contains(text, "Saved article text") {
		t.Errorf("text: %s", text)
	}
}

// A page that never finishes is stopped, with a plain message.
func TestWebPageTooSlow(t *testing.T) {
	needBrowser(t)
	old := webTimeout
	webTimeout = 5 * time.Second
	defer func() { webTimeout = old }()
	dir := t.TempDir()
	in := filepath.Join(dir, "stuck.html")
	if err := os.WriteFile(in, []byte(`<html><body><script>while(true){}</script></body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := testutil.RunHandler(t, WebPage, in, "pdf")
	if err == nil || err.Error() != "This page took too long to open" {
		t.Errorf("got %v", err)
	}
	if time.Since(start) > 20*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.pdf")); len(left) > 0 {
		t.Errorf("left %v", left)
	}
}

// Without Edge (or Chrome), the message says what is needed.
func TestWebPageNoBrowser(t *testing.T) {
	if runtime := os.Getenv("OS"); runtime == "Windows_NT" {
		t.Skip("Edge is in Program Files")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "a.html")
	if err := os.WriteFile(in, []byte(`<p>hi</p>`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", "")
	_, err := testutil.RunHandler(t, WebPage, in, "pdf")
	if err == nil || err.Error() != "Microsoft Edge is needed for this (it comes with Windows)" {
		t.Errorf("got %v", err)
	}
}

// Edge is given full paths (see browserArgs).
func TestBrowserArgsFullPaths(t *testing.T) {
	args := browserArgs("prof", filepath.Join("C:", "x", "page.html"), filepath.Join("C:", "x", "out.pdf"))
	if last := args[len(args)-1]; last != filepath.Join("C:", "x", "page.html") {
		t.Errorf("page %q", last)
	}
	found := false
	for _, a := range args {
		if a == "--print-to-pdf="+filepath.Join("C:", "x", "out.pdf") {
			found = true
		}
	}
	if !found {
		t.Errorf("args %v", args)
	}
}
