package pdf

// This file turns web pages (.html, .htm, and single-file pages saved by a
// browser: .mhtml, .mht) into PDFs with Microsoft Edge, which draws the
// page exactly as it looks when browsing: Arabic, colours, modern layouts,
// and pages that need their scripts to run.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"quickconvert/internal/app"
	"quickconvert/internal/engines"
)

// webTimeout is how long a page may take to open and print. Saved pages
// that load pictures or fonts from the internet can be slow; a page that
// never finishes loading is stopped.
var webTimeout = 2 * time.Minute

// IsWebPage reports whether ext is a web page type.
func IsWebPage(ext string) bool {
	switch ext {
	case ".html", ".htm", ".mhtml", ".mht":
		return true
	}
	return false
}

// WebPage prints a web page to "page.pdf" on A4 paper (unless the page
// asks for another size itself), with its background colours and
// pictures, and without the date and file name Edge normally adds at the
// top and bottom of each sheet.
func WebPage(ctx context.Context, j app.Job) (app.Result, error) {
	src, err := os.ReadFile(filepath.Join(j.Work.Dir, j.Work.In))
	if err != nil {
		return app.Result{}, err
	}
	page := "page" + j.Ext
	if err := os.WriteFile(filepath.Join(j.Work.Dir, page), PreparePage(src, j.Ext), 0o644); err != nil {
		return app.Result{}, err
	}

	// A fresh, throw-away browser profile: never the user's own (which may
	// be open in Edge right now), and nothing is left behind.
	profile, err := os.MkdirTemp("", "qc-browser-")
	if err != nil {
		return app.Result{}, err
	}
	defer removeProfile(profile)

	ctx, cancel := context.WithTimeout(ctx, webTimeout)
	defer cancel()
	_, err = j.Eng.Run(ctx, j.Work.Dir, engines.Browser,
		browserArgs(profile, filepath.Join(j.Work.Dir, page), filepath.Join(j.Work.Dir, "out.pdf"))...)
	var missing *engines.MissingError
	switch {
	case errors.As(err, &missing):
		return app.Result{}, &app.UserError{Msg: missing.Error(), Err: err}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return app.Result{}, &app.UserError{Msg: "This page took too long to open", Err: ctx.Err()}
	case err != nil:
		return app.Result{}, &app.UserError{Msg: "Couldn't turn this page into a PDF", Err: err}
	}
	if info, err := os.Stat(filepath.Join(j.Work.Dir, "out.pdf")); err != nil || info.Size() == 0 {
		return app.Result{}, &app.UserError{Msg: "Couldn't turn this page into a PDF", Err: err}
	}
	return save(j, "out.pdf", ".pdf")
}

// browserArgs prints page to pdf. Both must be full paths: on Windows,
// Edge moves to its own program folder as it starts, so a short name like
// "out.pdf" would point there instead of the work folder.
func browserArgs(profile, page, pdf string) []string {
	args := []string{
		"--headless",
		"--user-data-dir=" + profile,
		"--no-first-run", "--no-default-browser-check",
		"--disable-extensions", "--disable-sync", "--disable-background-networking",
		"--disable-component-update", "--mute-audio",
		"--no-pdf-header-footer", "--print-to-pdf-no-header", // no date and file name on each sheet (new and old Edge)
		"--run-all-compositor-stages-before-draw",
		"--virtual-time-budget=5000", // let the page's scripts finish drawing
		"--print-to-pdf=" + pdf,
	}
	if runtime.GOOS != "windows" && os.Geteuid() == 0 {
		args = append(args, "--no-sandbox") // the browser refuses to run as root otherwise (test machines)
	}
	return append(args, page)
}

// removeProfile deletes the throw-away profile. The browser's helper
// programs can take a moment to let go of their files after it ends.
func removeProfile(dir string) {
	for i := 0; i < 10; i++ {
		if os.RemoveAll(dir) == nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// PreparePage adds two things at the start of the page's <head>:
//
//   - <base href="../">: the copy is printed from the work folder, which
//     sits inside the page's own folder, so pictures and styles next to the
//     page ("images/logo.png", "page_files/style.css") are still found.
//     Not for .mhtml, which holds its pictures inside, nor for a page that
//     sets its own <base>.
//   - A4 paper. It comes before the page's own styles, so a page that asks
//     for a paper size (an invoice set to A5, a US Letter report) keeps it.
//
// A page whose text can't be read this way (UTF-16, or an .mhtml packed
// as base64) is printed unchanged, on the browser's default paper.
func PreparePage(src []byte, ext string) []byte {
	if bytes.HasPrefix(src, []byte{0xFF, 0xFE}) || bytes.HasPrefix(src, []byte{0xFE, 0xFF}) {
		return src // UTF-16: adding plain text would break it
	}
	add := `<style>@page{size:A4}</style>`
	saved := ext == ".mhtml" || ext == ".mht"
	if !saved && findTag(src, "base") < 0 {
		add = `<base href="../">` + add
	}
	at := -1
	for _, tag := range []string{"head", "html"} {
		if at = afterTag(src, tag); at >= 0 {
			break
		}
	}
	if at < 0 {
		if saved {
			return src // no readable page inside
		}
		at = afterDoctype(src) // a page fragment: no <html> or <head>
	}
	out := make([]byte, 0, len(src)+len(add))
	out = append(out, src[:at]...)
	out = append(out, add...)
	return append(out, src[at:]...)
}

// findTag returns where the first <tag ...> starts (any letter case;
// <header> is not <head>), or -1.
func findTag(src []byte, tag string) int {
	lower := bytes.ToLower(src)
	open := []byte("<" + tag)
	for from := 0; ; {
		i := bytes.Index(lower[from:], open)
		if i < 0 {
			return -1
		}
		i += from
		if end := i + len(open); end < len(lower) {
			switch lower[end] {
			case '>', ' ', '\t', '\r', '\n', '/':
				return i
			}
		}
		from = i + 1
	}
}

// afterTag returns the position just after the first <tag ...>, or -1.
func afterTag(src []byte, tag string) int {
	i := findTag(src, tag)
	if i < 0 {
		return -1
	}
	end := bytes.IndexByte(src[i:], '>')
	if end < 0 {
		return -1
	}
	return i + end + 1
}

// afterDoctype returns the position just after <!DOCTYPE ...> (adding
// anything before it would change how the page is laid out), or 0.
func afterDoctype(src []byte) int {
	if i := bytes.Index(bytes.ToLower(src), []byte("<!doctype")); i >= 0 {
		if end := bytes.IndexByte(src[i:], '>'); end >= 0 {
			return i + end + 1
		}
	}
	return 0
}
