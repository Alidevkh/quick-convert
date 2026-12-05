package media

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quickconvert/internal/app"
	"quickconvert/internal/testutil"
)

func TestParseMB(t *testing.T) {
	good := map[string]float64{"25": 25, " 16 ": 16, "7.5": 7.5, "7,5": 7.5, "25 MB": 25, "25mb": 25, "٢٥": 25, "۱۶": 16, "٧٫٥": 7.5}
	for in, want := range good {
		if got, ok := ParseMB(in); !ok || got != want {
			t.Errorf("%q = %v %v, want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "abc", "0", "0.5", "-3", "5000", "NaN", "1e9"} {
		if got, ok := ParseMB(in); ok {
			t.Errorf("%q accepted as %v", in, got)
		}
	}
}

// Fewer bits per second: a smaller picture and fewer frames, so the video
// stays sharp instead of blocky.
func TestPlanFit(t *testing.T) {
	cases := []struct {
		mb, seconds float64
		side        int
		fps         float64
		ok          bool
	}{
		{25, 60, 1080, 60, true}, // about 3.2 Mbps
		{25, 100, 720, 60, true}, // about 1.9 Mbps
		{16, 150, 480, 30, true}, // about 0.8 Mbps
		{25, 600, 360, 30, true}, // 10 minutes: about 0.32 Mbps
		{16, 3600, 0, 0, false},  // an hour can't fit in 16 MB
	}
	for _, c := range cases {
		p, ok := planFit(int64(c.mb*1e6), c.seconds, true)
		if ok != c.ok || (ok && (p.shortSide != c.side || p.maxFPS != c.fps)) {
			t.Errorf("%v MB, %v s: %+v %v", c.mb, c.seconds, p, ok)
		}
		if ok {
			bits := float64(p.videoKbps+p.audioKbps) * 1000 * c.seconds
			if bits > c.mb*8e6 {
				t.Errorf("%v MB, %v s: plan needs %.1f MB", c.mb, c.seconds, bits/8e6)
			}
		}
	}
}

// fitThroughApp runs "Reduce size..." on a video, answering mb in the box.
func fitThroughApp(t *testing.T, in, mb string) (app.Result, error) {
	t.Helper()
	old := AskSize
	AskSize = func(def string) (string, bool, error) {
		if def != "25" {
			t.Errorf("box offers %q", def)
		}
		return mb, mb != "", nil
	}
	defer func() { AskSize = old }()
	return convert(t, FitVideo, in, "fit")
}

// A 10-second Full HD video of about 15 MB, made smaller than 2 MB: it fits,
// keeps its length and sound, and gets a smaller picture.
func TestFitVideo(t *testing.T) {
	testutil.Need(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	in := filepath.Join(dir, "trip.mov")
	testutil.Run(t, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=d=10:s=1920x1080:r=30,noise=alls=30:allf=t",
		"-f", "lavfi", "-i", "sine=d=10",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "20", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", in)
	before, _ := os.Stat(in)
	if before.Size() < 4e6 {
		t.Fatalf("sample too small: %d", before.Size())
	}

	r, err := fitThroughApp(t, in, "2")
	if err != nil {
		t.Fatal(err)
	}
	if r.Outputs[0] != filepath.Join(dir, "trip (small).mp4") {
		t.Fatalf("output %v", r.Outputs)
	}
	after, _ := os.Stat(r.Outputs[0])
	if after.Size() > 2e6 || after.Size() < 1e6 {
		t.Errorf("size %d, want just under 2 MB", after.Size())
	}
	if d := duration(t, r.Outputs[0]); math.Abs(d-10) > 0.2 {
		t.Errorf("length %.2f s", d)
	}
	if c := testutil.Codecs(t, r.Outputs[0]); c["video"] != "h264" || c["audio"] != "aac" {
		t.Errorf("codecs %v", c)
	}
	if w, h := testutil.Dims(t, r.Outputs[0]); h != 480 || w != 854 {
		t.Errorf("size %dx%d, want 854x480 for about 1.5 Mbps", w, h)
	}
	if !strings.Contains(r.Detail, "→") {
		t.Errorf("detail %q", r.Detail)
	}
}

func TestFitVideoAlreadySmall(t *testing.T) {
	testutil.Need(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	in := testutil.MakeVideo(t, dir, "clip.mp4", "libx264", true)
	_, err := fitThroughApp(t, in, "25")
	var info *app.Info
	if !errors.As(err, &info) || info.Msg != "This video is already smaller than 25 MB" {
		t.Errorf("got %v", err)
	}
	// Cancel: nothing said, nothing made.
	if _, err := fitThroughApp(t, in, ""); !errors.As(err, &info) || info.Msg != "" {
		t.Errorf("cancel: %v", err)
	}
	if _, err := fitThroughApp(t, in, "lots"); err == nil || err.Error() != `"lots" isn't a size in MB (e.g. 25)` {
		t.Errorf("bad answer: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*small*")); len(left) > 0 {
		t.Errorf("left %v", left)
	}
}

// A long video can't fit in a very small size: said plainly.
func TestFitVideoTooLong(t *testing.T) {
	testutil.Need(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	in := filepath.Join(dir, "lecture.mp4")
	testutil.Run(t, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=d=90:s=320x240:r=10,noise=alls=40:allf=t",
		"-f", "lavfi", "-i", "sine=d=90",
		"-c:v", "libx264", "-preset", "ultrafast", "-crf", "10", "-c:a", "aac", "-shortest", in)
	_, err := fitThroughApp(t, in, "1")
	if err == nil || err.Error() != "This video is too long to fit in 1 MB" {
		t.Errorf("got %v", err)
	}
}
