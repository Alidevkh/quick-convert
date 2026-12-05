package media

// This file makes a video smaller than a size the user chooses (e.g. 25 MB
// to send it by e-mail): right-click a video > "Reduce size...".

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"quickconvert/internal/app"
	"quickconvert/internal/pdf"
)

// AskSize asks the user for the size in MB, showing def already typed in.
// ok is false if the user cancelled. main sets it to the Windows box.
var AskSize = func(def string) (answer string, ok bool, err error) { return def, true, nil }

// defaultMB is the size offered in the box: what most e-mail allows.
const defaultMB = "25"

// maxMB is the largest size accepted (4 GB).
const maxMB = 4000

// ParseMB reads the size typed in the box: "25", "25 MB", "7.5", Arabic
// digits "٢٥" or a comma "7,5".
func ParseMB(s string) (float64, bool) {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		case r >= '۰' && r <= '۹': // Persian digits
			return '0' + (r - '۰')
		case r == ',' || r == '٫':
			return '.'
		}
		return r
	}, strings.TrimSpace(s))
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(s), "mb"), "m"))
	mb, err := strconv.ParseFloat(s, 64)
	if err != nil || mb < 1 || mb > maxMB || math.IsNaN(mb) {
		return 0, false
	}
	return mb, true
}

// fitPlan is how a video is made to fit a size.
type fitPlan struct {
	videoKbps int     // average video bitrate
	audioKbps int     // sound bitrate (0: no sound)
	shortSide int     // short side of the picture, in pixels
	maxFPS    float64 // frames per second
}

// planFit shares the size between picture and sound. Fewer bits get a
// smaller picture, so it stays sharp instead of blocky. ok is false when
// the video is too long to fit at all.
func planFit(bytes int64, seconds float64, hasAudio bool) (fitPlan, bool) {
	// 4% is kept free for the MP4 file's own bookkeeping.
	total := int(float64(bytes) * 8 * 0.96 / seconds / 1000)
	p := fitPlan{maxFPS: 60}
	if hasAudio {
		switch {
		case total >= 1000:
			p.audioKbps = 128
		case total >= 400:
			p.audioKbps = 96
		default:
			p.audioKbps = 64
		}
	}
	p.videoKbps = total - p.audioKbps
	switch {
	case p.videoKbps >= 3000:
		p.shortSide = 1080
	case p.videoKbps >= 1500:
		p.shortSide = 720
	case p.videoKbps >= 600:
		p.shortSide, p.maxFPS = 480, 30
	default:
		p.shortSide, p.maxFPS = 360, 30
	}
	return p, p.videoKbps >= 150
}

// FitArgs builds the ffmpeg command for plan with encoder e.
func FitArgs(in, out string, i Info, p fitPlan, e Encoder) []string {
	return shareArgs(in, out, i, p.shortSide, p.maxFPS, e.Bitrate(p.videoKbps), strconv.Itoa(max(p.audioKbps, 32))+"k")
}

// FitVideo asks for a size in MB and saves "<name> (small).mp4" smaller
// than that. Like WhatsApp MP4, it plays everywhere and carries no hidden
// information (location, dates).
func FitVideo(ctx context.Context, j app.Job) (app.Result, error) {
	info, err := Probe(ctx, j.Eng, j.Work.Dir, j.Work.In)
	if err != nil || !info.HasVideo || info.Duration <= 0 {
		return app.Result{}, &app.UserError{Msg: "This doesn't look like a video file", Err: err}
	}

	answer, ok, err := AskSize(defaultMB)
	if err != nil {
		return app.Result{}, &app.UserError{Msg: "Couldn't show the size box", Err: err}
	}
	if !ok {
		return app.Result{}, &app.Info{} // cancelled: say nothing
	}
	mb, ok := ParseMB(answer)
	if !ok {
		return app.Result{}, &app.UserError{Msg: fmt.Sprintf("%q isn't a size in MB (e.g. 25)", answer)}
	}
	target := int64(mb * 1000 * 1000)
	label := strconv.FormatFloat(mb, 'f', -1, 64) + " MB"

	original, err := os.Stat(filepath.Join(j.Work.Dir, j.Work.In))
	if err != nil {
		return app.Result{}, err
	}
	if original.Size() <= target {
		return app.Result{}, &app.Info{Msg: "This video is already smaller than " + label}
	}
	plan, ok := planFit(target, info.Duration, info.HasAudio)
	if !ok {
		return app.Result{}, &app.UserError{Msg: "This video is too long to fit in " + label}
	}

	if j.Slot != nil { // the question is answered: now wait for a free slot
		release := j.Slot()
		defer release()
	}
	const out = "out.mp4"
	e, err := encode(ctx, j, func(e Encoder) []string { return FitArgs(j.Work.In, out, info, plan, e) })
	if err != nil {
		return app.Result{}, err
	}
	// The bitrate is an average: a video can still come out a little too
	// big. Then once more, with the bitrate lowered by the difference.
	size, err := fileSize(filepath.Join(j.Work.Dir, out))
	if err != nil {
		return app.Result{}, err
	}
	if size > target {
		plan.videoKbps = int(float64(plan.videoKbps) * float64(target) / float64(size) * 0.92)
		if _, err := j.Eng.Run(ctx, j.Work.Dir, "ffmpeg", FitArgs(j.Work.In, out, info, plan, e)...); err != nil {
			return app.Result{}, err
		}
		if size, err = fileSize(filepath.Join(j.Work.Dir, out)); err != nil {
			return app.Result{}, err
		}
		if size > target {
			return app.Result{}, &app.UserError{Msg: "Couldn't make this video smaller than " + label}
		}
	}

	saved, err := j.Work.Commit(out, j.Base+j.Action.Tag, ".mp4")
	if err != nil {
		return app.Result{}, err
	}
	detail := sizeText(original.Size()) + " → " + sizeText(size)
	if note := cardNote(e); note != "" {
		detail += ", " + note
	}
	return app.Result{Outputs: []string{saved}, Detail: detail}, nil
}

func fileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// sizeText writes a file size for people: "4.2 MB" or "850 KB".
func sizeText(bytes int64) string { return pdf.FormatSize(bytes) }
