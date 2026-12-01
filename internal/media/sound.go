package media

// Send to → Replace video sound: put a new sound track on a video, for
// example the same sound after cleaning it up in another program.
//
// The picture is copied exactly as it is (no re-encoding), so this takes
// seconds and the quality cannot change. The new sound is copied too when
// the video's type can hold it, and converted otherwise.

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"

	"quickconvert/internal/actions"
	"quickconvert/internal/app"
)

// ReplaceSound saves "<video> (new sound).<same type>" next to the video.
// It needs exactly one video and one sound file.
func ReplaceSound(ctx context.Context, j app.Job) (app.Result, error) {
	video, sound := -1, -1
	for k, p := range j.Inputs {
		ext := filepath.Ext(p)
		switch {
		case actions.IsVideo(ext) && video < 0:
			video = k
		case actions.IsAudio(ext) && sound < 0:
			sound = k
		default: // a second video, a second sound, or another type
			return app.Result{}, errOneOfEach
		}
	}
	if video < 0 || sound < 0 {
		return app.Result{}, errOneOfEach
	}
	videoName, soundName := filepath.Base(j.Inputs[video]), filepath.Base(j.Inputs[sound])
	videoIn, soundIn := j.Work.Ins[video], j.Work.Ins[sound]

	v, err := Probe(ctx, j.Eng, j.Work.Dir, videoIn)
	if err != nil {
		return app.Result{}, app.ForFile(videoName, &app.UserError{Msg: "This doesn't look like a video file", Err: err})
	}
	if !v.HasVideo {
		return app.Result{}, app.ForFile(videoName, &app.UserError{Msg: "This file has no video picture"})
	}
	s, err := Probe(ctx, j.Eng, j.Work.Dir, soundIn)
	if err != nil || !s.HasAudio {
		return app.Result{}, app.ForFile(soundName, &app.UserError{Msg: "This doesn't look like a sound file", Err: err})
	}

	ext := strings.ToLower(filepath.Ext(videoName))
	out := "out" + ext
	if _, err := j.Eng.Run(ctx, j.Work.Dir, "ffmpeg", ReplaceSoundArgs(videoIn, soundIn, out, v, s)...); err != nil {
		return app.Result{}, err
	}
	base := strings.TrimSuffix(videoName, filepath.Ext(videoName))
	saved, err := j.Work.Commit(out, base+j.Action.Tag, ext)
	if err != nil {
		return app.Result{}, err
	}
	return app.Result{Outputs: []string{saved}}, nil
}

var errOneOfEach = &app.UserError{Msg: "Select one video and one sound file"}

// ReplaceSoundArgs builds the ffmpeg command: the picture of video, copied,
// with the first sound track of sound. The type of out (its extension)
// decides how the sound is stored. The result is cut at the video's length:
// a longer sound never makes it longer, and a shorter one never cuts the
// video (the end is then silent).
func ReplaceSoundArgs(video, sound, out string, v, s Info) []string {
	ext := strings.ToLower(filepath.Ext(out))
	args := []string{"-hide_banner", "-nostdin", "-y", "-i", video, "-i", sound}

	picture := "0:v:0"
	for _, st := range v.Streams {
		if st.Type == "video" && !st.Cover {
			picture = "0:" + strconv.Itoa(st.Index) // the real picture, not a cover image
			break
		}
	}
	args = append(args,
		"-map", picture, // the picture of the video...
		"-map", "1:a:0", // ...and the first sound track of the sound file (the old sound is dropped)
		"-c:v", "copy", // picture copied exactly: no quality change, takes seconds
	)
	appleType := isAppleType(ext)
	if v.VideoCodec == "hevc" && appleType {
		args = append(args, "-tag:v", "hvc1") // label HEVC so Windows, Apple and editors accept it
	}
	args = append(args, soundCodec(ext, s.AudioCodec)...)
	if v.Duration > 0 {
		args = append(args, "-t", strconv.FormatFloat(v.Duration, 'f', 3, 64)) // the video's length
	}
	args = append(args, "-map_metadata", "0") // keep the video's date, location, phone model...
	if appleType {
		args = append(args,
			"-strict", "unofficial", // also keep Dolby Vision (iPhone HDR) information
			"-movflags", "+faststart+use_metadata_tags") // start playing before fully loaded; keep Apple's metadata
	}
	return append(args, out)
}

// isAppleType reports whether ext is MP4 or one of its relatives.
func isAppleType(ext string) bool {
	switch ext {
	case ".mp4", ".m4v", ".mov", ".3gp":
		return true
	}
	return false
}

// soundCodec says how a sound with codec is stored in a video of type ext:
// copied as it is when that type can hold it, converted otherwise.
func soundCodec(ext, codec string) []string {
	copyIf := func(ok bool, encoder string) []string {
		if ok {
			return []string{"-c:a", "copy"} // no conversion at all
		}
		return []string{"-c:a", encoder, "-b:a", "192k"}
	}
	switch ext {
	case ".mkv": // MKV holds any sound
		return []string{"-c:a", "copy"}
	case ".webm": // WebM only takes Opus or Vorbis
		return copyIf(codec == "opus" || codec == "vorbis", "libopus")
	case ".avi":
		return copyIf(codec == "mp3", "libmp3lame")
	case ".wmv":
		return copyIf(codec == "wmav2", "wmav2")
	case ".mpg", ".mpeg":
		return copyIf(codec == "mp2", "mp2")
	default: // MP4, MOV, M4V, 3GP, camcorder (.mts .m2ts), FLV: AAC
		return copyIf(codec == "aac", "aac")
	}
}
