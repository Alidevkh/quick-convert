package media

// This file picks how a video is re-made (encoded): with the graphics card
// when the computer has one that can do it (NVIDIA, AMD or Intel: 3 to 10
// times faster), otherwise with the processor (libx264), as before.
//
// Which one works is found by trying: a card the computer doesn't have
// fails within a second. The answer is remembered in EncoderCache, so the
// next videos start with the right one straight away.

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"quickconvert/internal/app"
)

// Encoder is an ffmpeg H.264 video encoder.
type Encoder string

const (
	NVIDIA   Encoder = "h264_nvenc"
	AMD      Encoder = "h264_amf"
	Intel    Encoder = "h264_qsv"
	Software Encoder = "libx264" // the processor: works everywhere
)

// cards is the order the graphics cards are tried in.
var cards = []Encoder{NVIDIA, AMD, Intel}

// EncoderCache is the file that remembers which encoder works on this
// computer (main sets it to %LOCALAPPDATA%\QuickConvert\encoder.txt).
// Empty: nothing is remembered (tests).
var EncoderCache string

// noCardRetry: after finding no usable graphics card, look again after
// this long (a new card or driver may have been installed).
const noCardRetry = 7 * 24 * time.Hour

// IsCard reports whether e uses the graphics card.
func (e Encoder) IsCard() bool { return e != Software }

// Quality returns the ffmpeg options for good quality at a reasonable
// size (like libx264's -crf 23, which WhatsApp MP4 always used).
func (e Encoder) Quality() []string {
	switch e {
	case NVIDIA:
		return []string{"-c:v", string(e), "-preset", "p5", "-rc", "vbr", "-cq", "23", "-b:v", "0", "-profile:v", "high"}
	case AMD:
		return []string{"-c:v", string(e), "-quality", "balanced", "-rc", "cqp", "-qp_i", "22", "-qp_p", "24", "-qp_b", "26", "-profile:v", "high"}
	case Intel:
		return []string{"-c:v", string(e), "-preset", "medium", "-global_quality", "23", "-profile:v", "high"}
	}
	return []string{"-c:v", "libx264", "-profile:v", "high", "-preset", "medium", "-crf", "23"}
}

// Bitrate returns the ffmpeg options for an average of kbps kilobits per
// second, used to make a video fit a size.
func (e Encoder) Bitrate(kbps int) []string {
	rate := []string{
		"-b:v", strconv.Itoa(kbps) + "k",
		"-maxrate", strconv.Itoa(kbps*3/2) + "k", // short peaks allowed...
		"-bufsize", strconv.Itoa(kbps*2) + "k", // ...but the average holds
		"-profile:v", "high",
	}
	switch e {
	case NVIDIA:
		return append([]string{"-c:v", string(e), "-preset", "p5", "-rc", "vbr"}, rate...)
	case AMD:
		return append([]string{"-c:v", string(e), "-quality", "balanced", "-rc", "vbr_peak"}, rate...)
	case Intel:
		return append([]string{"-c:v", string(e), "-preset", "medium"}, rate...)
	}
	return append([]string{"-c:v", "libx264", "-preset", "medium"}, rate...)
}

// encoderOrder returns the encoders to try, given what EncoderCache holds:
// the card that worked last time first; only the processor if no card
// worked recently (or QC_NO_GPU is set, to turn the card off).
func encoderOrder(cache string, now time.Time) []Encoder {
	if os.Getenv("QC_NO_GPU") != "" {
		return []Encoder{Software}
	}
	fields := strings.Fields(cache)
	if len(fields) == 2 && fields[0] == "none" {
		if since, err := strconv.ParseInt(fields[1], 10, 64); err == nil && now.Sub(time.Unix(since, 0)) < noCardRetry {
			return []Encoder{Software}
		}
	}
	order := []Encoder{}
	if len(fields) == 1 {
		for _, c := range cards {
			if string(c) == fields[0] {
				order = append(order, c) // the one that worked last time
			}
		}
	}
	for _, c := range cards {
		if len(order) == 0 || c != order[0] {
			order = append(order, c)
		}
	}
	return append(order, Software)
}

// encode runs ffmpeg with the arguments build makes for each encoder in
// turn, until one works, and returns the encoder that did.
func encode(ctx context.Context, j app.Job, build func(Encoder) []string) (Encoder, error) {
	var cache []byte
	if EncoderCache != "" {
		cache, _ = os.ReadFile(EncoderCache)
	}
	order := encoderOrder(string(cache), time.Now())
	for _, e := range order {
		_, err := j.Eng.Run(ctx, j.Work.Dir, "ffmpeg", build(e)...)
		switch {
		case err == nil && e.IsCard():
			remember(string(e))
		case err == nil && len(order) > 1: // every card failed, the processor worked
			remember("none " + strconv.FormatInt(time.Now().Unix(), 10))
		case err != nil && e.IsCard() && ctx.Err() == nil:
			continue // this computer has no such card: try the next
		}
		return e, err
	}
	return Software, nil // not reached: Software is always last
}

// remember writes what works into EncoderCache.
func remember(s string) {
	if EncoderCache != "" {
		_ = os.WriteFile(EncoderCache, []byte(s), 0o644)
	}
}

// cardNote is the extra text of the "Done" notification when the graphics
// card made the video.
func cardNote(e Encoder) string {
	if e.IsCard() {
		return "graphics card"
	}
	return ""
}
