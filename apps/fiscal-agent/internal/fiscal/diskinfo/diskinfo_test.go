package diskinfo

import (
	"path/filepath"
	"testing"
)

func TestFreeAndSameDisk(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if n, err := Free(a); err != nil || n == 0 {
		t.Fatalf("%d %v", n, err)
	}
	if same, err := SameDisk(a, b); err != nil || !same {
		t.Fatalf("%v %v", same, err)
	}
	if _, err := Free(filepath.Join(a, "gone")); err == nil {
		t.Fatal("no error for a missing folder")
	}
	if _, err := SameDisk(a, filepath.Join(a, "gone")); err == nil {
		t.Fatal("no error for a missing folder")
	}
}
