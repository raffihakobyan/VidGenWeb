package media

import "testing"

func TestParseFFmpegMajor(t *testing.T) {
	for out, want := range map[string]int{
		"ffmpeg version 9.0.2 Copyright (c) 2000-2026": 9,
		"ffmpeg version 8.1.2-tessus":                  8,
		"ffmpeg version n7.1 Copyright":                7,
		"ffmpeg version 6.1.1-3ubuntu5":                6,
		"ffmpeg version 4.4.2-0ubuntu0.22.04.1":        4,
		"ffmpeg version N-118000-gabcdef":              99,
		"мусор":                                        99,
	} {
		if got := parseFFmpegMajor(out); got != want {
			t.Errorf("%q → %d, ждали %d", out, got, want)
		}
	}
}

// Установленный ffmpeg понимает выбранный ключ графа из файла.
func TestFilterScriptArgsAccepted(t *testing.T) {
	args := FilterScriptArgs("", "x.txt")
	if ffmpegMajor("") >= 7 && args[0] != "-/filter_complex" {
		t.Fatalf("новый ffmpeg, а ключ старый: %v", args)
	}
}
