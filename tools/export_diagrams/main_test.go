package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"homelab/tools/internal/repo"
)

func put(t *testing.T, path string, contents []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, contents, 0644); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, root string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return output
}

func TestBinarySearchOrder(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DRAWIO_BIN", "")
	t.Setenv("ProgramFiles", "")
	t.Setenv("LOCALAPPDATA", root)
	fromPath := filepath.Join(root, "bin", "draw.io")
	lookup := func(name string) (string, error) {
		if name == "draw.io" {
			return fromPath, nil
		}
		return "", errors.New("見つかりません")
	}
	if path := findDrawio(lookup); path != fromPath {
		t.Fatal(path)
	}
	missing := func(string) (string, error) { return "", errors.New("見つかりません") }
	local := filepath.Join(root, "Programs/draw.io/draw.io.exe")
	put(t, local, nil)
	if path := findDrawio(missing); path != local {
		t.Fatal(path)
	}
	override := filepath.Join(root, "override")
	put(t, override, nil)
	t.Setenv("DRAWIO_BIN", override)
	if path := findDrawio(missing); path != override {
		t.Fatal(path)
	}
}

func TestExportMultiplePages(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "diagrams/example.drawio")
	contents := []byte("<mxfile><diagram><mxGraphModel value=\"image=data:xyz\"/></diagram><diagram><mxGraphModel/></diagram></mxfile>")
	put(t, path, contents)
	d, err := readDiagram(path, contents)
	if err != nil || d.pages != 2 {
		t.Fatalf("%+v %v", d, err)
	}
	if d.output(1) != filepath.Join(root, "diagrams/exports/example.svg") || d.output(2) != filepath.Join(root, "diagrams/exports/example-p2.svg") {
		t.Fatal("SVG のパスが違います")
	}
	standalone := diagram{path: filepath.Join(root, "s.drawio"), pages: 1}
	if standalone.output(1) != filepath.Join(root, "s.svg") {
		t.Fatal("SVG のパスが違います")
	}
	var commands [][]string
	launch := func(binary string, args []string) error {
		commands = append(commands, append([]string{binary}, args...))
		put(t, args[slices.Index(args, "-o")+1], nil)
		return nil
	}
	find := func() string { return "drawio" }
	check := func(expected int, args ...string) {
		t.Helper()
		if code := run(root, args, io.Discard, io.Discard, find, launch); code != expected {
			t.Fatalf("%v: %v", args, code)
		}
	}
	check(1, "--check", path)
	check(0, path)
	check(0, "--check", path)
	if !slices.Equal(commands[0][:8], []string{"drawio", "-x", "-f", "svg", "--border", "16", "--theme", "light"}) ||
		!slices.Contains(commands[0], "--embed-svg-images") || commands[1][slices.Index(commands[1], "--page-index")+1] != "2" {
		t.Fatal(commands)
	}
}

func TestStagedDiagramsRequireStagedExports(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init")
	const source = "diagrams/example.drawio"
	path := filepath.Join(root, source)
	put(t, path, []byte("<mxfile><diagram/><diagram/></mxfile>"))
	git(t, root, "add", source)
	put(t, path, []byte("<mxfile><diagram/></mxfile>"))
	const first = "diagrams/exports/example.svg"
	const second = "diagrams/exports/example-p2.svg"
	put(t, filepath.Join(root, first), []byte("<svg/>"))
	put(t, filepath.Join(root, second), []byte("<svg/>"))
	check := func(expected int) {
		t.Helper()
		if code := run(root, []string{"--staged"}, io.Discard, io.Discard, nil, nil); code != expected {
			t.Fatal(code)
		}
	}
	check(1)
	git(t, root, "add", first)
	check(1)
	git(t, root, "add", second)
	check(0)
}

func TestHookRejectsStaleIndex(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init")
	for _, path := range []string{".gitattributes", ".githooks/pre-commit"} {
		content, err := os.ReadFile(filepath.Join(repo.Root(), path))
		if err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(root, path), content)
	}
	put(t, filepath.Join(root, "go.mod"), []byte("module fixture\n\ngo 1.24\n"))
	for _, name := range []string{"privacy_check", "export_diagrams"} {
		put(t, filepath.Join(root, "tools", name, "main.go"), []byte("package main\nfunc main() {}\n"))
	}
	put(t, filepath.Join(root, "tools/gen_docs/main.go"), []byte("package main\nimport \"os\"\nfunc main(){ b,err:=os.ReadFile(\"docs/generated/example.md\"); if err!=nil || string(b)!=\"fresh\\n\" { os.Exit(1) } }\n"))
	const generated = "docs/generated/example.md"
	path := filepath.Join(root, generated)
	put(t, path, []byte("stale\r\n"))
	git(t, root, "-c", "core.autocrlf=true", "add", ".gitattributes", generated)
	if !bytes.Equal(git(t, root, "show", ":"+generated), []byte("stale\n")) {
		t.Fatal("インデックスの改行が LF ではありません")
	}
	put(t, path, []byte("fresh\n"))
	hook := func() ([]byte, error) {
		cmd := exec.Command("git", "-c", "alias.check-public=!sh .githooks/pre-commit", "check-public")
		cmd.Dir = root
		return cmd.CombinedOutput()
	}
	if output, err := hook(); err == nil || !bytes.Contains(output, []byte("ステージされていない変更")) {
		t.Fatalf("%s: %v", output, err)
	}
	git(t, root, "add", generated)
	if output, err := hook(); err != nil {
		t.Fatalf("%s: %v", output, err)
	}
}
