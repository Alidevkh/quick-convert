package media

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"quickconvert/internal/actions"
	"quickconvert/internal/app"
	"quickconvert/internal/engines"
	"quickconvert/internal/testutil"
)

// soundThroughApp runs "Send to → Replace video sound" on files, the same
// way the Send to menu does, and returns the exit code and last notification.
func soundThroughApp(t *testing.T, files ...string) (int, [2]string) {
	t.Helper()
	var last [2]string
	code := app.RunMany(context.Background(), "sound", files, app.Deps{
		Notify:     func(title, body string) { last = [2]string{title, body} },
		Acquire:    func(actions.Kind) func() { return func() {} },
		Log:        &bytes.Buffer{},
		Eng:        engines.Default(),
		Handlers:   func(actions.Action, string) app.Handler { return ReplaceSound },
		StartDelay: time.Hour,
	})
	return code, last
}

// The picture is always copied as it is; the new sound is copied too when
// the video type accepts it, and converted otherwise. The result is cut at
// the video's length, so a longer sound never makes the video longer.
func TestReplaceSoundArgs(t *testing.T) {
	video := Info{HasVideo: true, VideoCodec: "h264", Duration: 12.5, Streams: []Stream{
		{Index: 0, Type: "data", Codec: "none"},
		{Index: 1, Type: "video", Codec: "h264"},
		{Index: 2, Type: "audio", Codec: "aac"},
	}}
	cases := []struct {
		ext, sound string
		want       string
	}{
		{".mp4", "pcm_s16le", "-c:a aac -b:a 192k"},
		{".mp4", "aac", "-c:a copy"},
		{".mov", "mp3", "-c:a aac -b:a 192k"},
		{".m4v", "aac", "-c:a copy"},
		{".3gp", "flac", "-c:a aac -b:a 192k"},
		{".mts", "aac", "-c:a copy"},
		{".flv", "opus", "-c:a aac -b:a 192k"},
		{".mkv", "flac", "-c:a copy"}, // MKV holds any sound
		{".webm", "opus", "-c:a copy"},
		{".webm", "vorbis", "-c:a copy"},
		{".webm", "aac", "-c:a libopus -b:a 192k"}, // WebM only takes Opus or Vorbis
		{".avi", "mp3", "-c:a copy"},
		{".avi", "pcm_s16le", "-c:a libmp3lame -b:a 192k"},
		{".wmv", "wmav2", "-c:a copy"},
		{".wmv", "aac", "-c:a wmav2 -b:a 192k"},
		{".mpg", "mp2", "-c:a copy"},
		{".mpeg", "aac", "-c:a mp2 -b:a 192k"},
	}
	for _, c := range cases {
		args := strings.Join(ReplaceSoundArgs("in-001"+c.ext, "in-002.x", "out"+c.ext, video, Info{HasAudio: true, AudioCodec: c.sound}), " ")
		for _, want := range []string{"-i in-001" + c.ext + " -i in-002.x", "-map 0:1 -map 1:a:0", "-c:v copy", c.want, "-t 12.500", "-map_metadata 0"} {
			if !strings.Contains(args, want) {
				t.Errorf("%s + %s: missing %q in %s", c.ext, c.sound, want, args)
			}
		}
		if strings.Contains(args, "-shortest") || strings.Contains(args, "0:2") {
			t.Errorf("%s + %s: %s", c.ext, c.sound, args)
		}
	}
}

// HEVC (iPhone) keeps the label Windows, Apple and editors need.
func TestReplaceSoundArgsHEVC(t *testing.T) {
	video := Info{HasVideo: true, VideoCodec: "hevc", Duration: 3, Streams: []Stream{{Index: 0, Type: "video", Codec: "hevc"}}}
	args := strings.Join(ReplaceSoundArgs("v.mov", "s.wav", "out.mov", video, Info{AudioCodec: "pcm_s16le"}), " ")
	for _, want := range []string{"-tag:v hvc1", "-strict unofficial", "use_metadata_tags"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q in %s", want, args)
		}
	}
	mkv := strings.Join(ReplaceSoundArgs("v.mkv", "s.wav", "out.mkv", video, Info{AudioCodec: "pcm_s16le"}), " ")
	if strings.Contains(mkv, "hvc1") || strings.Contains(mkv, "movflags") {
		t.Errorf("mkv: %s", mkv)
	}
}

// A 3-second video and a shorter cleaned-up sound: the picture is copied
// unchanged, the video keeps its full length, and the old sound is gone.
func TestReplaceSound(t *testing.T) {
	testutil.Need(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	video := filepath.Join(dir, "trip.mov")
	testutil.Run(t, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=d=3:r=25:s=640x360", "-f", "lavfi", "-i", "sine=f=440:d=3",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest", video)
	sound := filepath.Join(dir, "a voice (clean).wav") // sorts before the video
	testutil.Run(t, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "sine=f=880:d=2", sound)

	code, last := soundThroughApp(t, sound, video)
	if code != 0 || last[0] != "Done: trip (new sound).mov" {
		t.Fatalf("code %d notify %v", code, last)
	}
	out := filepath.Join(dir, "trip (new sound).mov")
	if c := testutil.Codecs(t, out); c["video"] != "h264" || c["audio"] != "aac" || len(c) != 2 {
		t.Errorf("codecs = %v", c)
	}
	// Same picture: identical video packets, not just the same codec.
	packets := func(p string) string {
		return testutil.Run(t, "ffprobe", "-v", "error", "-select_streams", "v:0",
			"-show_entries", "packet=size,pts", "-of", "csv=p=0", p)
	}
	if packets(out) != packets(video) {
		t.Error("the picture was changed")
	}
	if w, h := testutil.Dims(t, out); w != 640 || h != 360 {
		t.Errorf("size %dx%d", w, h)
	}
	if d := duration(t, out); math.Abs(d-3) > 0.1 {
		t.Errorf("length %.2f s, want 3 (the video must not be cut)", d)
	}
	// The new sound (2 s long), not the old one (3 s), and from the start.
	if got := audioStart(t, out); got != "0.000000" {
		t.Errorf("sound starts at %s", got)
	}
	if d := audioLength(t, out); math.Abs(d-2) > 0.1 {
		t.Errorf("sound is %.2f s long, want 2 (the new sound)", d)
	}
}

// A sound longer than the video is cut at the end of the video.
func TestReplaceSoundLongerSound(t *testing.T) {
	testutil.Need(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	video := testutil.MakeVideo(t, dir, "clip.webm", "libvpx-vp9", false) // 1 s, no sound at all
	sound := filepath.Join(dir, "music.m4a")
	testutil.Run(t, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "sine=d=4", "-c:a", "aac", sound)

	code, last := soundThroughApp(t, video, sound)
	if code != 0 {
		t.Fatalf("code %d notify %v", code, last)
	}
	out := filepath.Join(dir, "clip (new sound).webm")
	if c := testutil.Codecs(t, out); c["video"] != "vp9" || c["audio"] != "opus" {
		t.Errorf("codecs = %v", c)
	}
	if d := duration(t, out); d > 1.2 {
		t.Errorf("length %.2f s, want about 1 (the video's length)", d)
	}
}

// Anything but exactly one video and one sound is refused, and nothing is
// left behind.
func TestReplaceSoundNeedsOneOfEach(t *testing.T) {
	testutil.Need(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	v1 := testutil.MakeVideo(t, dir, "a.mp4", "libx264", true)
	v2 := testutil.MakeVideo(t, dir, "b.mp4", "libx264", true)
	s1 := testutil.MakeAudio(t, dir, "c.wav")
	s2 := testutil.MakeAudio(t, dir, "d.mp3")
	for _, files := range [][]string{{v1}, {s1}, {v1, v2}, {s1, s2}, {v1, s1, s2}, {v1, v2, s1}} {
		code, last := soundThroughApp(t, files...)
		if code != 1 || last[1] != "Select one video and one sound file" {
			t.Errorf("%v: code %d notify %v", files, code, last)
		}
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*new sound*"))
	parts, _ := filepath.Glob(filepath.Join(dir, ".qc-*.part"))
	if len(left)+len(parts) != 0 {
		t.Errorf("left behind: %v %v", left, parts)
	}
}

// A "video" with no picture (e.g. a sound saved as .mp4) or a sound file
// with no sound is refused with a plain message naming the file.
func TestReplaceSoundBadFiles(t *testing.T) {
	testutil.Need(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	noPicture := filepath.Join(dir, "voice.mp4")
	testutil.Run(t, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "sine=d=1", "-c:a", "aac", noPicture)
	sound := testutil.MakeAudio(t, dir, "s.wav")
	if code, last := soundThroughApp(t, noPicture, sound); code != 1 || last[1] != "voice.mp4: This file has no video picture" {
		t.Errorf("code %d notify %v", code, last)
	}
	video := testutil.MakeVideo(t, dir, "v.mp4", "libx264", true)
	silent := filepath.Join(dir, "silent.mp3")
	if err := os.WriteFile(silent, []byte("not really a sound"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, last := soundThroughApp(t, video, silent); code != 1 || last[1] != "silent.mp3: This doesn't look like a sound file" {
		t.Errorf("code %d notify %v", code, last)
	}
}

func duration(t *testing.T, path string) float64 {
	t.Helper()
	out := testutil.Run(t, "ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "csv=p=0", path)
	d, err := strconv.ParseFloat(strings.TrimSpace(out), 64)
	if err != nil {
		t.Fatalf("duration of %s: %q", path, out)
	}
	return d
}

func audioLength(t *testing.T, path string) float64 {
	t.Helper()
	out := testutil.Run(t, "ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=duration", "-of", "csv=p=0", path)
	d, _ := strconv.ParseFloat(strings.TrimSpace(out), 64)
	return d
}

func audioStart(t *testing.T, path string) string {
	t.Helper()
	return strings.TrimSpace(testutil.Run(t, "ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=start_time", "-of", "csv=p=0", path))
}
