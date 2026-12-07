package drawio

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxExpanded = 16 * 1024 * 1024

type Page struct {
	Line int
	Text string
}

type File struct {
	Pages      int
	Compressed []Page
}

func Inflate(reader io.ReadCloser) ([]byte, error) {
	defer reader.Close()
	data, err := io.ReadAll(io.LimitReader(reader, maxExpanded+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxExpanded {
		return nil, errors.New("展開サイズが上限を超えています")
	}
	return data, nil
}

func Unquote(value string) (string, error) {
	// 不完全な % エスケープはそのまま残す。
	var decoded strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '%' && i+2 < len(value) {
			if part, err := url.PathUnescape(value[i : i+3]); err == nil {
				decoded.WriteString(part)
				i += 2
				continue
			}
		}
		decoded.WriteByte(value[i])
	}
	if !utf8.ValidString(decoded.String()) {
		return "", errors.New("UTF-8 ではありません")
	}
	return decoded.String(), nil
}

func Read(text string) (File, error) {
	if !utf8.ValidString(text) {
		return File{}, errors.New("UTF-8 ではありません")
	}
	var file File
	var root string
	var depth, pageDepth, pageOffset int
	var children bool
	var payload strings.Builder
	decoder := xml.NewDecoder(strings.NewReader(text))
	for {
		offset := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return File{}, err
		}
		switch token := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if root != "" {
					return File{}, errors.New("ルートが複数あります")
				}
				root = token.Name.Local
				if root != "mxfile" {
					file.Pages = 1
				}
			}
			if depth == 2 && root == "mxfile" && token.Name.Local == "diagram" {
				file.Pages++
			}
			if pageDepth != 0 {
				children = true
			}
			if token.Name.Local == "diagram" && token.Name.Space == "" && pageDepth == 0 {
				pageDepth, pageOffset = depth, int(decoder.InputOffset())
				children = false
				payload.Reset()
			}
		case xml.CharData:
			if pageDepth != 0 && depth == pageDepth {
				payload.WriteString(string(token))
			}
			if depth == 0 && strings.TrimSpace(string(token)) != "" {
				return File{}, errors.New("ルートの外に文字があります")
			}
		case xml.EndElement:
			if pageDepth == depth {
				value := strings.TrimSpace(payload.String())
				if !children && value != "" && !strings.HasPrefix(value, "<") {
					compressed, err := base64.StdEncoding.DecodeString(strings.Map(func(r rune) rune {
						if unicode.IsSpace(r) {
							return -1
						}
						return r
					}, value))
					if err != nil {
						return File{}, err
					}
					data, err := Inflate(flate.NewReader(bytes.NewReader(compressed)))
					if err != nil {
						return File{}, err
					}
					if !utf8.Valid(data) {
						return File{}, errors.New("UTF-8 ではありません")
					}
					decoded, err := Unquote(string(data))
					if err != nil {
						return File{}, err
					}
					start := strings.Index(text[pageOffset:offset], value)
					if start < 0 {
						start = 0
					}
					line := 1 + strings.Count(text[:pageOffset+start], "\n")
					file.Compressed = append(file.Compressed, Page{line, decoded})
				}
				pageDepth = 0
			}
			depth--
		}
	}
	if root == "" {
		return File{}, errors.New("ルートがありません")
	}
	return file, nil
}
