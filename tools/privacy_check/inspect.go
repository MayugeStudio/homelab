package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"html"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"homelab/tools/internal/drawio"
)

const allow = "privacy-check: allow"
const pngHeader = "\x89PNG\r\n\x1a\n"

type Finding struct {
	Path string
	Line int
	Rule string
}

func splitLines(text string) []string {
	// splitlines と同じく CRLF を一つの改行として数える。
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\v", "\n", "\f", "\n", "\x1c", "\n", "\x1d", "\n", "\x1e", "\n", "\u0085", "\n", "\u2028", "\n", "\u2029", "\n").Replace(text)
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

func inspectText(path string, lines []string, deny *regexp.Regexp, containerLine int, honorAllow bool, report func(Finding)) {
	rules := make(map[string]bool)
	for i, line := range lines {
		if honorAllow && strings.Contains(line, allow) {
			continue
		}
		clear(rules)
		decoded := html.UnescapeString(html.UnescapeString(line))
		lineRules(line, deny, rules)
		if decoded != line {
			lineRules(decoded, deny, rules)
		}
		if !honorAllow && (strings.Contains(line, allow) || strings.Contains(decoded, allow)) {
			rules["許可マーカー"] = true
		}
		names := make([]string, 0, len(rules))
		for rule := range rules {
			names = append(names, rule)
		}
		slices.Sort(names)
		number := containerLine
		if number == 0 {
			number = i + 1
		}
		for _, rule := range names {
			report(Finding{path, number, rule})
		}
	}
}

func inspect(path string, data []byte, deny *regexp.Regexp, honorAllow bool, report func(Finding)) {
	switch {
	case bytes.HasPrefix(data, []byte(pngHeader)):
		if err := inspectPNG(path, data, deny, report); err != nil {
			report(Finding{path, 1, "PNG の読み込み"})
		}
		return
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		if jpegEXIF(data) {
			report(Finding{path, 1, "JPEG EXIF"})
		}
		return
	}
	isDiagram := strings.HasSuffix(strings.ToLower(path), ".drawio")
	isSVG := strings.HasSuffix(strings.ToLower(path), ".svg")
	if bytes.IndexByte(data, 0) >= 0 && !isDiagram && !isSVG && honorAllow {
		return
	}
	if !utf8.Valid(data) {
		if isDiagram || isSVG || !honorAllow {
			report(Finding{path, 1, "テキストの読み込み"})
		}
		return
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	inspectText(path, splitLines(text), deny, 0, honorAllow, report)
	if isDiagram {
		diagram, err := drawio.Read(text)
		for _, page := range diagram.Compressed {
			inspectText(path, splitLines(page.Text), deny, page.Line, honorAllow, report)
		}
		if err != nil {
			report(Finding{path, 1, "Draw.io の読み込み"})
		}
	}
}

func jpegEXIF(data []byte) bool {
	cursor := 2
	for cursor < len(data) && data[cursor] == 0xff {
		for cursor < len(data) && data[cursor] == 0xff {
			cursor++
		}
		if cursor == len(data) {
			break
		}
		marker := data[cursor]
		cursor++
		if marker == 0xda || marker == 0xd9 {
			break
		}
		if marker == 1 || (marker >= 0xd0 && marker <= 0xd7) {
			continue
		}
		if cursor+2 > len(data) {
			break
		}
		size := int(binary.BigEndian.Uint16(data[cursor:]))
		if size < 2 || cursor+size > len(data) {
			break
		}
		if marker == 0xe1 && bytes.HasPrefix(data[cursor+2:cursor+size], []byte("Exif\x00\x00")) {
			return true
		}
		cursor += size
	}
	return false
}

func inspectPNG(path string, data []byte, deny *regexp.Regexp, report func(Finding)) error {
	for cursor := len(pngHeader); cursor+12 <= len(data); {
		length := int64(binary.BigEndian.Uint32(data[cursor:]))
		if length > int64(len(data)-cursor-12) {
			return errors.New("PNG チャンクが途中で終わっています")
		}
		tag := string(data[cursor+4 : cursor+8])
		end := cursor + 8 + int(length)
		body := data[cursor+8 : end]
		cursor = end + 4
		switch tag {
		case "eXIf":
			report(Finding{path, 1, "PNG EXIF"})
		case "IEND":
			return nil
		case "tEXt", "zTXt", "iTXt":
			keyword, translated, content, err := pngText(tag, body)
			if err != nil {
				return err
			}
			decoded, err := drawio.Unquote(content)
			if err != nil {
				return err
			}
			inspectText(path, append([]string{keyword, translated}, splitLines(decoded)...), deny, 1, false, report)
			trimmed := strings.TrimSpace(decoded)
			if strings.HasPrefix(trimmed, "<mxfile") || strings.HasPrefix(trimmed, "<?xml") {
				file, err := drawio.Read(trimmed)
				for _, page := range file.Compressed {
					inspectText(path, splitLines(page.Text), deny, 1, false, report)
				}
				if err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func latin1(data []byte) string {
	var text strings.Builder
	for _, b := range data {
		text.WriteRune(rune(b))
	}
	return text.String()
}

func pngText(tag string, data []byte) (string, string, string, error) {
	invalid := errors.New("PNG のテキストが正しくありません")
	keyword, body, ok := bytes.Cut(data, []byte{0})
	if !ok {
		return "", "", "", invalid
	}
	if tag == "tEXt" {
		return latin1(keyword), "", latin1(body), nil
	}
	var translated []byte
	compressed := true
	if tag == "iTXt" {
		if len(body) < 2 || body[0] > 1 || body[1] != 0 {
			return "", "", "", invalid
		}
		compressed = body[0] == 1
		_, body, ok = bytes.Cut(body[2:], []byte{0})
		if !ok {
			return "", "", "", invalid
		}
		translated, body, ok = bytes.Cut(body, []byte{0})
		if !ok {
			return "", "", "", invalid
		}
	} else {
		if len(body) == 0 || body[0] != 0 {
			return "", "", "", invalid
		}
		body = body[1:]
	}
	if compressed {
		reader, err := zlib.NewReader(bytes.NewReader(body))
		if err != nil {
			return "", "", "", err
		}
		body, err = drawio.Inflate(reader)
		if err != nil {
			return "", "", "", err
		}
	}
	if tag == "zTXt" {
		return latin1(keyword), "", latin1(body), nil
	}
	if !utf8.Valid(translated) || !utf8.Valid(body) {
		return "", "", "", invalid
	}
	return latin1(keyword), string(translated), string(body), nil
}
