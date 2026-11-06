package media

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Картинка без -ss: единственный кадр не должен пропускаться.
func TestMakeThumbnailImage(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.jpg")
	cmd := exec.Command("ffmpeg", "-y", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=1:size=320x240:rate=1",
		"-frames:v", "1", src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	im := &Importer{FFmpegPath: "ffmpeg", DerivedDir: filepath.Join(dir, "derived")}
	thumb, err := im.MakeThumbnail(context.Background(), dir, src, "test123", 0, "image")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(thumb); err != nil {
		t.Fatalf("thumb file missing: %s", err)
	}
}
