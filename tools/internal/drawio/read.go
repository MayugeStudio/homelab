package drawio

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"io"
	"maps"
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
	var pageDepth, pageOffset int
	var payload strings.Builder
	type element struct {
		name       xml.Name
		namespaces map[string]string
	}
	var stack []element
	xmlNamespace := map[string]string{"xml": "http://www.w3.org/XML/1998/namespace"}
	decoder := xml.NewDecoder(strings.NewReader(text))
	for {
		offset := int(decoder.InputOffset())
		// Token は未宣言の接頭辞を名前空間として通す。接頭辞を保って検査する。
		token, err := decoder.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return file, err
		}
		switch token := token.(type) {
		case xml.StartElement:
			namespaces := xmlNamespace
			if len(stack) != 0 {
				namespaces = stack[len(stack)-1].namespaces
			}
			namespaces, err = readNamespaces(token, namespaces)
			if err != nil {
				return file, err
			}
			stack = append(stack, element{token.Name, namespaces})
			depth := len(stack)
			if depth == 1 {
				if root != "" {
					return file, errors.New("ルートが複数あります")
				}
				root = token.Name.Local
				if root != "mxfile" {
					file.Pages = 1
				}
			}
			if depth == 2 && root == "mxfile" && token.Name.Local == "diagram" {
				file.Pages++
			}
			// 子を持つ diagram は展開対象から外し、子孫の diagram は個別に調べる。
			pageDepth = 0
			if token.Name.Local == "diagram" && token.Name.Space == "" && namespaces[""] == "" {
				pageDepth, pageOffset = depth, int(decoder.InputOffset())
				payload.Reset()
			}
		case xml.CharData:
			if pageDepth != 0 {
				payload.Write(token)
			}
			if len(stack) == 0 && strings.TrimSpace(string(token)) != "" {
				return file, errors.New("ルートの外に文字があります")
			}
		case xml.EndElement:
			depth := len(stack)
			if depth == 0 || stack[depth-1].name != token.Name {
				return file, errors.New("XML の終了タグが一致しません")
			}
			if pageDepth == depth {
				value := strings.TrimSpace(payload.String())
				if value != "" && !strings.HasPrefix(value, "<") {
					decoded, err := decodePage(value)
					if err != nil {
						return file, err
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
			stack = stack[:depth-1]
		}
	}
	if root == "" {
		return file, errors.New("ルートがありません")
	}
	if len(stack) != 0 {
		return file, io.ErrUnexpectedEOF
	}
	return file, nil
}

func readNamespaces(element xml.StartElement, inherited map[string]string) (map[string]string, error) {
	namespaces := inherited
	cloned := false
	for _, attr := range element.Attr {
		var prefix string
		switch {
		case attr.Name.Space == "xmlns":
			prefix = attr.Name.Local
		case attr.Name.Space == "" && attr.Name.Local == "xmlns":
			prefix = ""
		default:
			continue
		}
		if !cloned {
			namespaces = maps.Clone(inherited)
			cloned = true
		}
		namespaces[prefix] = attr.Value
	}
	err := errors.New("XML の接頭辞が宣言されていません")
	if element.Name.Space != "" && namespaces[element.Name.Space] == "" {
		return nil, err
	}
	for _, attr := range element.Attr {
		if prefix := attr.Name.Space; prefix != "" && prefix != "xmlns" && namespaces[prefix] == "" {
			return nil, err
		}
	}
	return namespaces, nil
}

func decodePage(value string) (string, error) {
	compressed, err := base64.StdEncoding.DecodeString(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, value))
	if err != nil {
		return "", err
	}
	data, err := Inflate(flate.NewReader(bytes.NewReader(compressed)))
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", errors.New("UTF-8 ではありません")
	}
	return Unquote(string(data))
}
