package notes

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadSkipsHiddenAndNonMarkdown(t *testing.T) {
	v := t.TempDir()
	os.MkdirAll(filepath.Join(v, ".obsidian"), 0o700)
	os.WriteFile(filepath.Join(v, ".obsidian", "data.json"), []byte("key"), 0o600)
	os.WriteFile(filepath.Join(v, ".obsidian", "x.md"), []byte("key"), 0o600)
	for _, title := range []string{"data", "data.json", "x"} {
		if n, _ := Read(v, title); n != nil {
			t.Errorf("%s must not be readable", title)
		}
	}
}
