package config

import (
	"path/filepath"
	"testing"
)

func TestWithinRoots(t *testing.T) {
	root := t.TempDir()
	c := &Config{DataDir: t.TempDir(), Roots: []string{root}}
	for _, p := range []string{root, filepath.Join(root, "a"), filepath.Join(root, "v1"), filepath.Join(root, "sub", "clip.mp4")} {
		if !c.WithinRoots(p) {
			t.Errorf("внутри корня, но отвергнут: %s", p)
		}
	}
	for _, p := range []string{filepath.Dir(root), filepath.Join(root, "..", "x"), root + "-sibling", "/etc/hosts"} {
		if c.WithinRoots(p) {
			t.Errorf("вне корня, но принят: %s", p)
		}
	}
}
