package repo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRootWithoutGit(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module sample\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(root, "tools", "sample")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	// Git の作業コピーではない状態にする
	t.Setenv("GIT_DIR", filepath.Join(root, "no-git"))
	t.Chdir(inner)
	got, err := filepath.EvalSymlinks(Root())
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("go.mod のあるフォルダを返しません: %s", got)
	}
}
