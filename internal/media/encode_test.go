package media

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"quickconvert/internal/app"
	"quickconvert/internal/engines"
	"quickconvert/internal/outpath"
)

func TestEncoderOrder(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	recent := "none " + strconv.FormatInt(now.Add(-time.Hour).Unix(), 10)
	old := "none " + strconv.FormatInt(now.Add(-8*24*time.Hour).Unix(), 10)
	cases := map[string][]Encoder{
		"":           {NVIDIA, AMD, Intel, Software},
		"h264_amf":   {AMD, NVIDIA, Intel, Software}, // the one that worked last time first
		"h264_qsv\n": {Intel, NVIDIA, AMD, Software},
		recent:       {Software},                     // no card found lately
		old:          {NVIDIA, AMD, Intel, Software}, // look again after a week
		"rubbish":    {NVIDIA, AMD, Intel, Software},
	}
	for cache, want := range cases {
		if got := encoderOrder(cache, now); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: %v, want %v", cache, got, want)
		}
	}
	t.Setenv("QC_NO_GPU", "1")
	if got := encoderOrder("h264_amf", now); !reflect.DeepEqual(got, []Encoder{Software}) {
		t.Errorf("QC_NO_GPU: %v", got)
	}
}

// Every encoder gets its own options; none of them is the processor's.
func TestEncoderOptions(t *testing.T) {
	for _, e := range []Encoder{NVIDIA, AMD, Intel, Software} {
		for _, args := range [][]string{e.Quality(), e.Bitrate(2000)} {
			s := strings.Join(args, " ")
			if !strings.HasPrefix(s, "-c:v "+string(e)+" ") || !strings.Contains(s, "-profile:v high") {
				t.Errorf("%s: %s", e, s)
			}
		}
		if s := strings.Join(e.Bitrate(2000), " "); !strings.Contains(s, "-b:v 2000k -maxrate 3000k -bufsize 4000k") {
			t.Errorf("%s: %s", e, s)
		}
	}
}

// fakeFFmpeg installs an "ffmpeg" that works only with the encoders in
// works, and writes the encoder of every attempt to calls.txt.
func fakeFFmpeg(t *testing.T, works ...Encoder) (*engines.Set, string) {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls.txt")
	var ok []string
	for _, e := range works {
		ok = append(ok, string(e))
	}
	script := `#!/bin/sh
enc=""
prev=""
for a in "$@"; do [ "$prev" = "-c:v" ] && enc="$a"; prev="$a"; done
echo "$enc" >> "` + calls + `"
case " ` + strings.Join(ok, " ") + ` " in *" $enc "*) exit 0;; esac
echo "Cannot load $enc" >&2
exit 1
`
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &engines.Set{Dirs: []string{dir}}, calls
}

func encodeWith(t *testing.T, eng *engines.Set) Encoder {
	t.Helper()
	w, err := outpath.NewWork(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer w.Cleanup()
	e, err := encode(context.Background(), app.Job{Work: w, Eng: eng}, func(e Encoder) []string { return e.Quality() })
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func readCalls(t *testing.T, path string) []string {
	t.Helper()
	data, _ := os.ReadFile(path)
	os.Remove(path)
	return strings.Fields(string(data))
}

// On a computer with an AMD card: NVIDIA is tried and fails, AMD works and
// is remembered, and the next video goes straight to AMD.
func TestEncodeFindsTheCard(t *testing.T) {
	EncoderCache = filepath.Join(t.TempDir(), "encoder.txt")
	defer func() { EncoderCache = "" }()
	eng, calls := fakeFFmpeg(t, AMD, Software)

	if e := encodeWith(t, eng); e != AMD {
		t.Errorf("used %s", e)
	}
	if got := readCalls(t, calls); !reflect.DeepEqual(got, []string{"h264_nvenc", "h264_amf"}) {
		t.Errorf("tried %v", got)
	}
	if cache, _ := os.ReadFile(EncoderCache); string(cache) != "h264_amf" {
		t.Errorf("remembered %q", cache)
	}
	encodeWith(t, eng)
	if got := readCalls(t, calls); !reflect.DeepEqual(got, []string{"h264_amf"}) {
		t.Errorf("second video tried %v", got)
	}
}

// Without a usable card the processor does the work, and the cards are not
// tried again for the next videos.
func TestEncodeFallsBackToProcessor(t *testing.T) {
	EncoderCache = filepath.Join(t.TempDir(), "encoder.txt")
	defer func() { EncoderCache = "" }()
	eng, calls := fakeFFmpeg(t, Software)

	if e := encodeWith(t, eng); e != Software {
		t.Errorf("used %s", e)
	}
	if got := readCalls(t, calls); !reflect.DeepEqual(got, []string{"h264_nvenc", "h264_amf", "h264_qsv", "libx264"}) {
		t.Errorf("tried %v", got)
	}
	if cache, _ := os.ReadFile(EncoderCache); !strings.HasPrefix(string(cache), "none ") {
		t.Errorf("remembered %q", cache)
	}
	encodeWith(t, eng)
	if got := readCalls(t, calls); !reflect.DeepEqual(got, []string{"libx264"}) {
		t.Errorf("second video tried %v", got)
	}
}

// A broken video fails with every encoder: the error is returned, and
// nothing wrong is remembered.
func TestEncodeBrokenVideo(t *testing.T) {
	EncoderCache = filepath.Join(t.TempDir(), "encoder.txt")
	defer func() { EncoderCache = "" }()
	eng, _ := fakeFFmpeg(t) // nothing works
	w, _ := outpath.NewWork(t.TempDir())
	defer w.Cleanup()
	if _, err := encode(context.Background(), app.Job{Work: w, Eng: eng}, func(e Encoder) []string { return e.Quality() }); err == nil {
		t.Error("no error")
	}
	if _, err := os.Stat(EncoderCache); err == nil {
		t.Error("remembered something")
	}
}
