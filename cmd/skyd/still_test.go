package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skyd has no flag for a still world. Options.Still of internal/sim is
// for a test that says each delay itself: a world that a person runs has
// its weather, its defects and its airports. The program's files do not
// name the option.
func TestSkydHasNoFlagForAStillWorld(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("the files of skyd: %v, %v", files, err)
	}
	read := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		read++
		if strings.Contains(string(raw), "Still") {
			t.Errorf("%s names Still: skyd does not start a still world", name)
		}
	}
	if read == 0 {
		t.Fatal("no file of skyd was read")
	}
}
