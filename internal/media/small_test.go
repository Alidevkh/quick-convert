package media

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"quickconvert/internal/app"
	"quickconvert/internal/testutil"
)

// A big phone photo, stored sideways with a GPS location: the smaller copy
// is upright, 1920 pixels on its longest side, much smaller, and has no
// location.
func TestSmallPhoto(t *testing.T) {
	testutil.Need(t, "ffmpeg", "ffprobe", "exiftool")
	dir := t.TempDir()
	in := filepath.Join(dir, "IMG_1.jpg")
	testutil.Run(t, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi",
		"-i", "testsrc2=s=4032x3024", "-frames:v", "1", "-q:v", "1", in)
	testutil.Run(t, "exiftool", "-q", "-overwrite_original", "-GPSLatitude=25.2", "-GPSLongitude=55.2", "-Orientation#=6", in)

	r, err := convert(t, SmallPhoto, in, "small")
	if err != nil {
		t.Fatal(err)
	}
	if r.Outputs[0] != filepath.Join(dir, "IMG_1 (small).jpg") {
		t.Fatalf("output %v", r.Outputs)
	}
	if w, h := testutil.Dims(t, r.Outputs[0]); w != 1440 || h != 1920 {
		t.Errorf("got %dx%d, want upright 1440x1920", w, h)
	}
	before, _ := os.Stat(in)
	after, _ := os.Stat(r.Outputs[0])
	if after.Size()*3 > before.Size() {
		t.Errorf("%d → %d bytes: not much smaller", before.Size(), after.Size())
	}
	if !strings.Contains(r.Detail, "MB →") && !strings.Contains(r.Detail, "KB →") {
		t.Errorf("detail %q", r.Detail)
	}
	if gps := testutil.Run(t, "exiftool", "-GPSLatitude", r.Outputs[0]); strings.TrimSpace(gps) != "" {
		t.Errorf("location kept: %s", gps)
	}
}

// A transparent PNG (a logo) becomes a JPG on white.
func TestSmallPhotoTransparentPNG(t *testing.T) {
	testutil.Need(t, "ffmpeg", "ffprobe", "exiftool")
	dir := t.TempDir()
	in := filepath.Join(dir, "screen.png")
	testutil.Run(t, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi",
		"-i", "testsrc2=s=3000x2000,format=rgba,colorchannelmixer=aa=0.5", "-frames:v", "1", in)
	r, err := convert(t, SmallPhoto, in, "small")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(r.Outputs[0]) != "screen (small).jpg" {
		t.Errorf("output %v", r.Outputs)
	}
	if w, h := testutil.Dims(t, r.Outputs[0]); w != 1920 || h != 1280 {
		t.Errorf("got %dx%d", w, h)
	}
}

// A photo that is already small is left alone: no file, and a plain message.
func TestSmallPhotoAlreadySmall(t *testing.T) {
	testutil.Need(t, "ffmpeg", "ffprobe", "exiftool")
	dir := t.TempDir()
	in := filepath.Join(dir, "icon.jpg")
	testutil.Run(t, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi",
		"-i", "color=c=blue:s=300x200", "-frames:v", "1", "-q:v", "10", in)
	_, err := convert(t, SmallPhoto, in, "small")
	var info *app.Info
	if !errors.As(err, &info) || info.Msg != "This photo is already small — no smaller file made" {
		t.Errorf("got %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*small*")); len(left) > 0 {
		t.Errorf("left %v", left)
	}
}

// An iPhone photo (HEIC, stored as tiles) comes out upright.
func TestSmallPhotoIPhoneHEIC(t *testing.T) {
	testutil.NeedHEIC(t)
	testutil.Need(t, "exiftool")
	dir := t.TempDir()
	in := testutil.IPhoneHEIC(t, dir, "IMG_6736.HEIC")
	r, err := convert(t, SmallPhoto, in, "small")
	if err != nil {
		t.Fatal(err)
	}
	if w, h := testutil.Dims(t, r.Outputs[0]); w != 1440 || h != 1920 {
		t.Errorf("got %dx%d, want portrait 1440x1920", w, h)
	}
}
