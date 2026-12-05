package platform

// Windows notifications (the pop-ups in the corner of the screen).

import (
	"os"
	"os/exec"
	"syscall"
)

// Notify shows a Windows notification. It starts a hidden PowerShell and
// does not wait for it, so QuickConvert can exit right away.
func Notify(title, body string) { notify(title, body, "") }

// NotifyDone is Notify for a finished job: clicking the notification shows
// the file open in its folder.
func NotifyDone(title, body, open string) { notify(title, body, open) }

func notify(title, body, open string) {
	cmd := exec.Command("powershell.exe",
		"-NoProfile",                 // skip the user's PowerShell profile (faster)
		"-NonInteractive",            // never wait for input
		"-ExecutionPolicy", "Bypass", // allow our one script even if scripts are blocked
		"-EncodedCommand", encodeCommand(ToastScript),
	)
	cmd.Env = append(os.Environ(), "QC_TITLE="+title, "QC_BODY="+body, "QC_OPEN="+open)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	_ = cmd.Start()
}

// ShowFile opens File Explorer with the file selected. If the file is gone
// (moved or deleted since), its folder is opened instead, if it still exists.
func ShowFile(path string) {
	line := `explorer.exe /select,"` + path + `"`
	if _, err := os.Stat(path); err != nil {
		dir := parentDir(path)
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return
		}
		line = `explorer.exe "` + dir + `"`
	}
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: line} // explorer needs exactly /select,"path"
	_ = cmd.Start()
}
