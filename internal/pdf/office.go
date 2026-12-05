package pdf

// This file turns Word, Excel and PowerPoint files into PDFs with the
// program that made them: Microsoft Office, if it is installed (exactly
// the same result as "Save as PDF" in Office), otherwise LibreOffice (free).
// Neither is bundled with QuickConvert.

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"quickconvert/internal/app"
	"quickconvert/internal/engines"
)

// officeTimeout is how long one file may take. A file that opens a
// question nobody sees (a password, a broken link) is stopped.
var officeTimeout = 3 * time.Minute

// officeApp says which Office program opens each file type.
var officeApp = map[string]string{
	".doc": "Word", ".docx": "Word", ".rtf": "Word", ".odt": "Word",
	".xls": "Excel", ".xlsx": "Excel", ".ods": "Excel",
	".ppt": "PowerPoint", ".pptx": "PowerPoint", ".odp": "PowerPoint",
}

// IsOffice reports whether ext is a Word, Excel or PowerPoint type.
func IsOffice(ext string) bool { _, ok := officeApp[ext]; return ok }

// Office makes "<name>.pdf" from a Word document (every page), an Excel
// workbook (every sheet) or a PowerPoint presentation (every slide).
func Office(ctx context.Context, j app.Job) (app.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, officeTimeout)
	defer cancel()
	in := filepath.Join(j.Work.Dir, j.Work.In)
	out := filepath.Join(j.Work.Dir, "out.pdf")

	err := errNoOffice
	if runtime.GOOS == "windows" {
		err = msOffice(ctx, j, officeApp[j.Ext], in, out)
	}
	if errors.Is(err, errNoOffice) {
		err = libreOffice(ctx, j, in, out)
	}
	var missing *engines.MissingError
	switch {
	case errors.As(err, &missing):
		return app.Result{}, &app.UserError{Msg: missing.Error(), Err: err}
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return app.Result{}, &app.UserError{Msg: "This file took too long to open (does it ask for a password?)", Err: err}
	case errors.Is(err, errLocked):
		return app.Result{}, &app.UserError{Msg: "Couldn't open this file (is it protected with a password?)", Err: err}
	case err != nil:
		return app.Result{}, &app.UserError{Msg: "Couldn't turn this file into a PDF", Err: err}
	}
	if info, err := os.Stat(out); err != nil || info.Size() == 0 {
		return app.Result{}, &app.UserError{Msg: "Couldn't turn this file into a PDF", Err: err}
	}
	return save(j, "out.pdf", ".pdf")
}

var (
	errNoOffice = errors.New("Microsoft Office is not installed")
	errLocked   = errors.New("the file could not be opened")
)

// officeScript drives Word, Excel or PowerPoint without showing them:
// open the file read-only, with macros off and no questions, save it as a
// PDF, and close only what it opened. QC_APP, QC_IN and QC_OUT are
// replaced (base64-encoded, so no file name can break the script).
const officeScript = `
$ErrorActionPreference = 'Stop'
function Text($b64) { [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($b64)) }
$kind = Text 'QC_APP'; $in = Text 'QC_IN'; $out = Text 'QC_OUT'
try { $app = New-Object -ComObject ($kind + '.Application') } catch { [Console]::Error.WriteLine('QC:NOAPP'); exit 1 }
$quit = $true
try {
    if ($kind -eq 'Word') {
        $app.Visible = $false
        $app.DisplayAlerts = 0          # no questions
        $app.AutomationSecurity = 3     # macros off
        # Open(file, ConfirmConversions, ReadOnly, AddToRecentFiles, PasswordDocument, PasswordTemplate):
        # a wrong password makes a protected file fail instead of asking.
        try { $doc = $app.Documents.Open($in, $false, $true, $false, 'qc-no-password', 'qc-no-password') } catch { [Console]::Error.WriteLine('QC:LOCKED'); exit 1 }
        $doc.ExportAsFixedFormat($out, 17)  # 17 = PDF
        $doc.Close($false)
    } elseif ($kind -eq 'Excel') {
        $app.Visible = $false
        $app.DisplayAlerts = $false
        $app.AutomationSecurity = 3
        # Open(file, UpdateLinks, ReadOnly, Format, Password)
        try { $book = $app.Workbooks.Open($in, 0, $true, [Type]::Missing, 'qc-no-password') } catch { [Console]::Error.WriteLine('QC:LOCKED'); exit 1 }
        $book.ExportAsFixedFormat(0, $out)  # 0 = PDF, every sheet
        $book.Close($false)
    } else {
        # PowerPoint has one window for everyone: never close the user's own.
        $quit = ($app.Presentations.Count -eq 0)
        $app.DisplayAlerts = 1
        $app.AutomationSecurity = 3
        # Open(file, ReadOnly, Untitled, WithWindow)
        try { $show = $app.Presentations.Open($in, -1, 0, 0) } catch { [Console]::Error.WriteLine('QC:LOCKED'); exit 1 }
        $show.SaveAs($out, 32)  # 32 = PDF
        $show.Close()
    }
} finally {
    if ($quit) { $app.Quit() }
    [void][Runtime.InteropServices.Marshal]::ReleaseComObject($app)
}
`

// msOffice converts with Microsoft Office. errNoOffice: it isn't installed.
func msOffice(ctx context.Context, j app.Job, kind, in, out string) error {
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	script := strings.NewReplacer("'QC_APP'", "'"+b64(kind)+"'", "'QC_IN'", "'"+b64(in)+"'", "'QC_OUT'", "'"+b64(out)+"'").Replace(officeScript)
	_, err := j.Eng.Run(ctx, j.Work.Dir, engines.PowerShell,
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encodeUTF16(script))
	var ee *engines.EngineError
	if errors.As(err, &ee) {
		switch {
		case strings.Contains(ee.Stderr, "QC:NOAPP"):
			return errNoOffice
		case strings.Contains(ee.Stderr, "QC:LOCKED"):
			return errLocked
		}
	}
	var missing *engines.MissingError
	if errors.As(err, &missing) {
		return errNoOffice
	}
	return err
}

// libreOffice converts with LibreOffice, using a throw-away profile (never
// the user's own, which may be open right now).
func libreOffice(ctx context.Context, j app.Job, in, out string) error {
	profile, err := os.MkdirTemp("", "qc-office-")
	if err != nil {
		return err
	}
	defer removeProfile(profile)
	_, err = j.Eng.Run(ctx, j.Work.Dir, engines.LibreOffice,
		"-env:UserInstallation="+fileURL(profile),
		"--headless", "--norestore", "--nolockcheck",
		"--convert-to", "pdf", "--outdir", j.Work.Dir, in)
	if err != nil {
		return err
	}
	made := strings.TrimSuffix(in, filepath.Ext(in)) + ".pdf" // in.docx -> in.pdf
	if _, err := os.Stat(made); err != nil {
		return errLocked // LibreOffice says nothing when it can't open a file
	}
	return os.Rename(made, out)
}

// fileURL turns a folder path into a file:// address.
func fileURL(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/Users/... -> /C:/Users/...
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// encodeUTF16 prepares a script for "powershell -EncodedCommand".
func encodeUTF16(script string) string {
	b := make([]byte, 0, len(script)*2)
	for _, r := range script {
		if r > 0xFFFF {
			r = '?'
		}
		b = append(b, byte(r), byte(r>>8))
	}
	return base64.StdEncoding.EncodeToString(b)
}
