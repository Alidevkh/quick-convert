package pdf

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"quickconvert/internal/testutil"
)

// needLibreOffice skips the test without LibreOffice (Microsoft Office
// only runs on Windows; the self-test checks it there).
func needLibreOffice(t *testing.T) {
	t.Helper()
	testutil.Need(t, "mutool", "soffice")
}

// makeOffice writes a document from plain text with LibreOffice itself:
// the type comes from name, e.g. "report.docx".
func makeOffice(t *testing.T, dir, name, source, text string) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), source)
	if err := os.WriteFile(src, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	ext := strings.TrimPrefix(filepath.Ext(name), ".")
	format := ext
	if ext == "docx" {
		format = "docx:MS Word 2007 XML" // needed when the source is a web page
	}
	profile := t.TempDir()
	cmd := exec.Command("soffice", "-env:UserInstallation="+fileURL(profile), "--headless", "--convert-to", format, "--outdir", dir, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("soffice: %v\n%s", err, out)
	}
	made := filepath.Join(dir, strings.TrimSuffix(source, filepath.Ext(source))+"."+ext)
	if err := os.Rename(made, filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, name)
}

func TestWordToPDF(t *testing.T) {
	needLibreOffice(t)
	dir := t.TempDir()
	in := makeOffice(t, dir, "تقرير.docx", "r.html",
		`<html><body><h1>Annual report</h1><p>مرحبا بالعالم</p><p style="page-break-before:always">Second page</p></body></html>`)
	r, err := testutil.RunHandler(t, Office, in, "pdf")
	if err != nil {
		t.Fatal(err)
	}
	if r.Outputs[0] != filepath.Join(dir, "تقرير.pdf") {
		t.Fatalf("output %v", r.Outputs)
	}
	text := testutil.Run(t, "mutool", "draw", "-q", "-F", "txt", "-o", "-", r.Outputs[0])
	for _, want := range []string{"Annual report", "Second page"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q: %s", want, text)
		}
	}
	if info := testutil.Run(t, "mutool", "info", r.Outputs[0]); !strings.Contains(info, "Pages: 2") {
		t.Errorf("want 2 pages: %s", info)
	}
	if left, _ := filepath.Glob(filepath.Join(os.TempDir(), "qc-office-*")); len(left) > 0 {
		t.Errorf("profile left behind: %v", left)
	}
}

func TestExcelToPDF(t *testing.T) {
	needLibreOffice(t)
	dir := t.TempDir()
	in := makeOffice(t, dir, "budget.xlsx", "b.csv", "Item,Price\nCoffee,15\nTea,9\n")
	r, err := testutil.RunHandler(t, Office, in, "pdf")
	if err != nil {
		t.Fatal(err)
	}
	if text := testutil.Run(t, "mutool", "draw", "-q", "-F", "txt", "-o", "-", r.Outputs[0]); !strings.Contains(text, "Coffee") {
		t.Errorf("text: %s", text)
	}
}

// A file that isn't really a document: a plain message, nothing saved.
func TestOfficeBrokenFile(t *testing.T) {
	needLibreOffice(t)
	dir := t.TempDir()
	in := filepath.Join(dir, "broken.pptx")
	if err := os.WriteFile(in, []byte("PK\x03\x04 not really a presentation"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := testutil.RunHandler(t, Office, in, "pdf")
	if err == nil {
		t.Fatal("no error")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.pdf")); len(left) > 0 {
		t.Errorf("left %v", left)
	}
}

func TestOfficeMissing(t *testing.T) {
	if os.Getenv("OS") == "Windows_NT" {
		t.Skip("Windows looks in Program Files")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "a.docx")
	os.WriteFile(in, []byte("x"), 0o644)
	t.Setenv("PATH", "")
	_, err := testutil.RunHandler(t, Office, in, "pdf")
	if err == nil || err.Error() != "Microsoft Office or LibreOffice is needed for this" {
		t.Errorf("got %v", err)
	}
}

// File names are passed to the Office script base64-encoded: a name with
// quotes can't break it.
func TestOfficeScriptPlaceholders(t *testing.T) {
	for _, p := range []string{"'QC_APP'", "'QC_IN'", "'QC_OUT'"} {
		if strings.Count(officeScript, p) != 1 {
			t.Errorf("%s appears %d times", p, strings.Count(officeScript, p))
		}
	}
	if got := encodeUTF16("A"); got != "QQA=" {
		t.Errorf("encodeUTF16: %q", got)
	}
	if got := fileURL(`/tmp/a b`); got != "file:///tmp/a%20b" {
		t.Errorf("fileURL: %q", got)
	}
}
