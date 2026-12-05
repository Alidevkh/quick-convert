package platform

// The small "Which pages?" box (Windows).

import (
	"bytes"

	"quickconvert/internal/procjob"

	"context"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// askTimeout: if nobody answers for this long, give up (so a box that got
// lost behind other windows can't keep QuickConvert waiting forever).
const askTimeout = 15 * time.Minute

// AskPages shows the "Which pages?" box for a PDF with `pages` pages and
// waits for the answer. ok is false if the user cancelled. err is set if
// the box could not be shown at all (e.g. PowerShell blocked by policy).
func AskPages(pages int) (answer string, ok bool, err error) {
	return ask("QuickConvert - Extract pages", AskPrompt(pages), "")
}

// AskSize shows the box of a video's "Reduce size...", with def already
// typed in.
func AskSize(def string) (answer string, ok bool, err error) {
	return ask("QuickConvert - Reduce size", SizePrompt, def)
}

// ask shows a small box with a question and a text field, and waits.
func ask(title, prompt, def string) (answer string, ok bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), askTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe",
		"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", encodeCommand(AskScript),
	)
	cmd.Env = append(os.Environ(), "QC_PROMPT="+prompt, "QC_TITLE="+title, "QC_DEFAULT="+def)
	hide, flags := askProcessFlags()
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: hide, CreationFlags: flags}
	var out bytes.Buffer
	cmd.Stdout = &out
	err = cmd.Start()
	if err == nil {
		procjob.Track(cmd) // the box closes if QuickConvert is killed
		err = cmd.Wait()
	}
	if err != nil {
		return "", false, err
	}
	answer = out.String()
	return answer, answer != "", nil
}
