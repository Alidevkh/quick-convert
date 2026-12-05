// Package platform holds the small pieces that talk to Windows itself:
// showing notifications and limiting how many heavy jobs run at once.
// Each has a Windows version (*_windows.go) and a stand-in used when the
// code is built and tested on other systems (*_other.go).
package platform

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

// ToastScript is the PowerShell script that shows a Windows notification.
// The title and text are read from the environment variables QC_TITLE and
// QC_BODY, so file names with quotes or other symbols cannot break it.
//
// Windows only shows notifications for registered apps. install.cmd
// registers the name "QuickConvert"; without it (an older install) we
// borrow the registration of Windows PowerShell.
//
// When QC_OPEN holds a file path, clicking the notification opens the
// link quickconvert:<path>, which install.cmd hands to
// "quickconvert.exe show": the file is shown selected in its folder.
const ToastScript = `
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
$template = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$texts = $template.GetElementsByTagName('text')
$texts.Item(0).AppendChild($template.CreateTextNode($env:QC_TITLE)) > $null
$texts.Item(1).AppendChild($template.CreateTextNode($env:QC_BODY)) > $null
if ($env:QC_OPEN) {
    $template.DocumentElement.SetAttribute('activationType', 'protocol')
    $template.DocumentElement.SetAttribute('launch', 'quickconvert:' + [uri]::EscapeDataString($env:QC_OPEN))
}
$appId = '{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe'
if (Test-Path 'HKCU:\Software\Classes\AppUserModelId\QuickConvert') { $appId = 'QuickConvert' }
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appId).Show([Windows.UI.Notifications.ToastNotification]::new($template))
`

// encodeCommand prepares a script for "powershell -EncodedCommand", which
// expects the text as UTF-16 little-endian bytes, base64-encoded.
func encodeCommand(script string) string {
	units := utf16.Encode([]rune(script))
	bytes := make([]byte, 0, len(units)*2)
	for _, u := range units {
		bytes = append(bytes, byte(u), byte(u>>8))
	}
	return base64.StdEncoding.EncodeToString(bytes)
}

// AskScript shows a small "Which pages?" box in front of other windows and
// prints what the user typed (nothing if they pressed Cancel). Texts come
// from QC_PROMPT and QC_TITLE; the answer is printed as UTF-8 without a
// byte-order mark, so Arabic digits survive.
const AskScript = `
Add-Type -AssemblyName System.Windows.Forms
[Console]::OutputEncoding = New-Object System.Text.UTF8Encoding $false
$form = New-Object System.Windows.Forms.Form
$form.Text = $env:QC_TITLE
$form.TopMost = $true
$form.StartPosition = 'CenterScreen'
$form.FormBorderStyle = 'FixedDialog'
$form.MinimizeBox = $false
$form.MaximizeBox = $false
$form.ClientSize = New-Object System.Drawing.Size(360, 150)
$label = New-Object System.Windows.Forms.Label
$label.Text = $env:QC_PROMPT
$label.SetBounds(12, 10, 336, 60)
$box = New-Object System.Windows.Forms.TextBox
$box.SetBounds(12, 75, 336, 24)
$ok = New-Object System.Windows.Forms.Button
$ok.Text = 'OK'
$ok.DialogResult = 'OK'
$ok.SetBounds(192, 110, 75, 28)
$cancel = New-Object System.Windows.Forms.Button
$cancel.Text = 'Cancel'
$cancel.DialogResult = 'Cancel'
$cancel.SetBounds(273, 110, 75, 28)
$form.Controls.AddRange(@($label, $box, $ok, $cancel))
$form.AcceptButton = $ok
$form.CancelButton = $cancel
$box.Text = $env:QC_DEFAULT
$form.Add_Shown({ $form.Activate(); $box.Focus(); $box.SelectAll() })
if ($form.ShowDialog() -eq 'OK') { [Console]::Out.Write($box.Text) }
`

// askProcessFlags says how the PowerShell that shows the box is started:
// CREATE_NO_WINDOW hides its console. HideWindow must NOT be used: Windows
// would apply it to the first window the process shows — the box itself.
func askProcessFlags() (hideWindow bool, creationFlags uint32) {
	return false, 0x08000000
}

// SizePrompt is the question shown in the box of a video's "Reduce size...".
const SizePrompt = "Make the video smaller than how many MB?\n\nExamples:  25 (e-mail),  16 (WhatsApp)"

// AskPrompt is the question shown in the "Which pages?" box.
func AskPrompt(pages int) string {
	return fmt.Sprintf("Which pages? (1-%d)\n\nExamples:  1-3, 5   or   5, 1-3", pages)
}

// LinkScheme is the start of the link a "Done" notification opens.
const LinkScheme = "quickconvert:"

// PathFromLink reads the file path back from a quickconvert:<path> link
// (the path is percent-encoded, e.g. C%3A%5CPhotos%5Ca.jpg). Only a full
// path is accepted.
func PathFromLink(link string) (string, bool) {
	if len(link) < len(LinkScheme) || !strings.EqualFold(link[:len(LinkScheme)], LinkScheme) {
		return "", false
	}
	path, err := url.PathUnescape(strings.TrimPrefix(link[len(LinkScheme):], "//"))
	if err != nil || !filepath.IsAbs(path) && !strings.HasPrefix(path, `\\`) {
		return "", false
	}
	return path, true
}

// parentDir is the folder holding path ("C:\\a\\b.jpg" -> "C:\\a").
func parentDir(path string) string { return filepath.Dir(path) }
