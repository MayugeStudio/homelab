package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"homelab/tools/internal/cli"
	"homelab/tools/internal/repo"
)

func loadDenylist(root, path string, stderr io.Writer) (*regexp.Regexp, error) {
	if path == "" {
		var set bool
		path, set = os.LookupEnv("HOMELAB_PRIVACY_DENYLIST")
		if set && path == "" {
			return nil, fmt.Errorf("HOMELAB_PRIVACY_DENYLIST が空です")
		}
		if !set {
			path = filepath.Join(filepath.Dir(root), "homelab-private", "privacy", "denylist.txt")
		}
	}
	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		fmt.Fprintln(stderr, "注意: 拒否語リストが見つかりません")
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(content) {
		return nil, fmt.Errorf("UTF-8 ではありません")
	}
	var words []string
	for _, line := range splitLines(strings.TrimPrefix(string(content), "\ufeff")) {
		if word := strings.TrimSpace(line); word != "" {
			words = append(words, foldPython.Replace(word))
		}
	}
	if len(words) == 0 {
		return nil, nil
	}
	slices.SortFunc(words, func(a, b string) int {
		if length := utf8.RuneCountInString(b) - utf8.RuneCountInString(a); length != 0 {
			return length
		}
		return strings.Compare(a, b)
	})
	words = slices.Compact(words)
	for i, word := range words {
		words[i] = regexp.QuoteMeta(word)
	}
	return regexp.Compile("(?i)" + strings.Join(words, "|"))
}

func inspectFile(path, label string, honorMissing bool, deny *regexp.Regexp, report func(Finding)) error {
	info, err := os.Lstat(path)
	if honorMissing && os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var content []byte
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		content = []byte(filepath.ToSlash(target))
	case info.Mode().IsRegular():
		content, err = os.ReadFile(path)
		if err != nil {
			return err
		}
	default:
		return nil
	}
	inspect(label, content, deny, true, report)
	return nil
}

func scan(root string, paths []string, staged, all bool, deny *regexp.Regexp, report func(Finding)) error {
	if staged || all {
		labels, err := repo.Paths(root, staged)
		if err != nil {
			return err
		}
		for _, label := range labels {
			if staged {
				data, err := repo.Git(root, "show", ":"+label)
				if err != nil {
					return err
				}
				inspect(label, data, deny, true, report)
			} else if err := inspectFile(filepath.Join(root, label), label, true, deny, report); err != nil {
				return err
			}
		}
		return nil
	}
	for _, candidate := range paths {
		absolute, err := filepath.Abs(candidate)
		if err != nil {
			return err
		}
		if err := filepath.WalkDir(absolute, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			label, err := filepath.Rel(root, path)
			if err != nil {
				label = filepath.Base(path)
			}
			return inspectFile(path, filepath.ToSlash(label), false, deny, report)
		}); err != nil {
			return err
		}
	}
	return nil
}

func run(root string, args []string, stdout, stderr io.Writer) int {
	command := cli.Command{Name: "privacy_check", Description: "公開ファイルに含まれる情報を検査する", Positional: "paths",
		Options:   []cli.Option{{Name: "--staged"}, {Name: "--all"}, {Name: "--denylist", Value: "DENYLIST"}},
		Exclusive: []string{"--staged", "--all"}}
	parsed, code := command.Parse(args, stdout, stderr)
	if code >= 0 {
		return code
	}
	staged, all := parsed.Flags["--staged"], parsed.Flags["--all"]
	if (len(parsed.Paths) > 0) == (staged || all) {
		fmt.Fprintln(stderr, "--staged、--all、またはファイルやフォルダを指定してください")
		return 1
	}
	var deny *regexp.Regexp
	var err error
	if parsed.Flags["--denylist"] && parsed.Values["--denylist"] == "" {
		err = fmt.Errorf("--denylist が空です")
	} else {
		deny, err = loadDenylist(root, parsed.Values["--denylist"], stderr)
	}
	found := false
	if err == nil {
		err = scan(root, parsed.Paths, staged, all, deny, func(f Finding) {
			fmt.Fprintf(stderr, "%s:%d: %s\n", f.Path, f.Line, f.Rule)
			found = true
		})
	}
	if err != nil {
		fmt.Fprintln(stderr, "漏えい検査を完了できません。対象ファイル、Git、拒否語リストを確認してください")
		return 1
	}
	if found {
		return 1
	}
	return 0
}

func main() { os.Exit(run(repo.Root(), os.Args[1:], os.Stdout, os.Stderr)) }
