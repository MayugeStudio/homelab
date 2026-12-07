package repo

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Root は、リポジトリのいちばん上のフォルダを返す。
// Git の作業コピーでないとき（ZIP で取り出したときなど）は、作業フォルダから上へ go.mod を探す。
func Root() string {
	output, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err == nil {
		return filepath.FromSlash(strings.TrimRight(string(output), "\r\n"))
	}
	dir, err := os.Getwd()
	if err != nil {
		return "."
	}
	for {
		if IsFile(filepath.Join(dir, "go.mod")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "."
		}
		dir = parent
	}
}

func Git(root string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	return cmd.Output()
}

func Paths(root string, staged bool) ([]string, error) {
	args := []string{"ls-files", "--cached", "--others", "--exclude-standard", "-z"}
	if staged {
		args = []string{"diff", "--cached", "--name-only", "--diff-filter=ACMRT", "-z"}
	}
	output, err := Git(root, args...)
	if err != nil {
		return nil, err
	}
	paths := strings.Split(strings.TrimSuffix(string(output), "\x00"), "\x00")
	if len(output) == 0 {
		return nil, nil
	}
	slices.Sort(paths)
	return slices.Compact(paths), nil
}

func IsFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
