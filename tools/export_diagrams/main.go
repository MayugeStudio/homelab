package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"homelab/tools/internal/cli"
	"homelab/tools/internal/drawio"
	"homelab/tools/internal/repo"
)

type diagram struct {
	path     string
	pages    int
	embedded bool
}

func (d diagram) output(page int) string {
	folder := filepath.Dir(d.path)
	if filepath.Base(folder) == "diagrams" {
		folder = filepath.Join(folder, "exports")
	}
	name := strings.TrimSuffix(filepath.Base(d.path), filepath.Ext(d.path))
	if page > 1 {
		name += "-p" + strconv.Itoa(page)
	}
	return filepath.Join(folder, name+".svg")
}

func findDrawio(lookPath func(string) (string, error)) string {
	if override := os.Getenv("DRAWIO_BIN"); override != "" {
		if path, err := lookPath(override); err == nil {
			return path
		}
		if repo.IsFile(override) {
			if path, err := filepath.Abs(override); err == nil {
				return path
			}
		}
	}
	for _, name := range []string{"drawio", "draw.io"} {
		if path, err := lookPath(name); err == nil {
			return path
		}
	}
	var candidates []string
	if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
		candidates = append(candidates, filepath.Join(dir, "Programs/draw.io/draw.io.exe"))
	}
	if dir := os.Getenv("ProgramFiles"); dir != "" {
		candidates = append(candidates, filepath.Join(dir, "draw.io/draw.io.exe"))
	}
	candidates = append(candidates, "/Applications/draw.io.app/Contents/MacOS/draw.io")
	for _, path := range candidates {
		if repo.IsFile(path) {
			return path
		}
	}
	return ""
}

func readDiagram(path string, content []byte) (diagram, error) {
	text := strings.TrimPrefix(string(content), "\ufeff")
	file, err := drawio.Read(text)
	if err != nil {
		return diagram{}, err
	}
	if file.Pages == 0 {
		return diagram{}, errors.New("ページがありません")
	}
	embedded := strings.Contains(html.UnescapeString(text), "image=data:")
	for _, page := range file.Compressed {
		embedded = embedded || strings.Contains(html.UnescapeString(page.Text), "image=data:")
	}
	return diagram{path, file.Pages, embedded}, nil
}

func checkStaged(root string, stderr io.Writer) (bool, error) {
	paths, err := repo.Paths(root, true)
	if err != nil {
		return false, err
	}
	staged := make(map[string]bool)
	for _, path := range paths {
		staged[path] = true
	}
	var missing []string
	for _, label := range paths {
		if !strings.HasSuffix(strings.ToLower(label), ".drawio") {
			continue
		}
		content, err := repo.Git(root, "show", ":"+label)
		if err != nil {
			return false, err
		}
		d, err := readDiagram(label, content)
		if err != nil {
			return false, err
		}
		for page := 1; page <= d.pages; page++ {
			path := filepath.ToSlash(d.output(page))
			if !staged[path] {
				missing = append(missing, path)
			}
		}
	}
	slices.Sort(missing)
	for _, path := range slices.Compact(missing) {
		fmt.Fprintf(stderr, "SVG がステージされていません: %s\n", path)
	}
	return len(missing) == 0, nil
}

func export(binary string, d diagram, page int, launch func(string, []string) error) error {
	output := d.output(page)
	if err := os.MkdirAll(filepath.Dir(output), 0755); err != nil {
		return err
	}
	args := []string{"-x", "-f", "svg", "--border", "16", "--theme", "light"}
	if page > 1 {
		args = append(args, "--page-index", strconv.Itoa(page))
	}
	if d.embedded {
		args = append(args, "--embed-svg-images")
	}
	if err := launch(binary, append(args, "-o", output, d.path)); err != nil {
		return err
	}
	if !repo.IsFile(output) {
		return errors.New("SVG がありません")
	}
	return nil
}

func diagrams(root string, paths []string) ([]diagram, error) {
	if len(paths) == 0 {
		labels, err := repo.Paths(root, false)
		if err != nil {
			return nil, err
		}
		for _, label := range labels {
			path := filepath.Join(root, label)
			if strings.HasSuffix(strings.ToLower(label), ".drawio") && repo.IsFile(path) {
				paths = append(paths, path)
			}
		}
	}
	var result []diagram
	for _, path := range paths {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		absolute, err = filepath.EvalSymlinks(absolute)
		if err != nil {
			return nil, err
		}
		content, err := os.ReadFile(absolute)
		if err != nil {
			return nil, err
		}
		d, err := readDiagram(absolute, content)
		if err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, nil
}

func run(root string, args []string, stdout, stderr io.Writer, find func() string, launch func(string, []string) error) int {
	command := cli.Command{Name: "export_diagrams", Description: "Draw.io の図を SVG に書き出す", Positional: "drawio",
		Options:   []cli.Option{{Name: "--check", Help: "全ページの SVG が存在するか調べる"}, {Name: "--staged", Help: "ステージ済みの図と SVG を調べる"}},
		Exclusive: []string{"--check", "--staged"}}
	parsed, code := command.Parse(args, stdout, stderr)
	if code >= 0 {
		return code
	}
	failure := func() int {
		fmt.Fprintln(stderr, "図の読み込みまたは SVG の書き出しに失敗しました")
		return 1
	}
	if parsed.Flags["--staged"] {
		if len(parsed.Paths) > 0 {
			return command.Error(stderr, "--staged ではファイルを指定できません")
		}
		passed, err := checkStaged(root, stderr)
		if err != nil {
			return failure()
		}
		if !passed {
			return 1
		}
		return 0
	}
	sources, err := diagrams(root, parsed.Paths)
	if err != nil {
		return failure()
	}
	if len(sources) == 0 {
		return 0
	}
	binary := ""
	if !parsed.Flags["--check"] {
		binary = find()
		if binary == "" {
			fmt.Fprintln(stderr, "Draw.io CLI が見つかりません。DRAWIO_BIN に実行ファイルを指定してください")
			return 1
		}
	}
	missing := false
	for _, d := range sources {
		for page := 1; page <= d.pages; page++ {
			if binary != "" {
				if err := export(binary, d, page, launch); err != nil {
					return failure()
				}
			} else if path := d.output(page); !repo.IsFile(path) {
				label, err := filepath.Rel(root, path)
				if err != nil || strings.HasPrefix(label, ".."+string(filepath.Separator)) {
					label = filepath.Base(path)
				}
				fmt.Fprintf(stderr, "SVG がありません: %s\n", filepath.ToSlash(label))
				missing = true
			}
		}
	}
	if missing {
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(repo.Root(), os.Args[1:], os.Stdout, os.Stderr, func() string { return findDrawio(exec.LookPath) }, func(binary string, args []string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	}))
}
