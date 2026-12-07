package main

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func findings(path string, data []byte, deny *regexp.Regexp, honorAllow bool) []Finding {
	var found []Finding
	inspect(path, data, deny, honorAllow, func(f Finding) { found = append(found, f) })
	return found
}

func assertRules(t *testing.T, path, source string, deny *regexp.Regexp, honorAllow bool, expected ...string) {
	t.Helper()
	var actual []string
	for _, f := range findings(path, []byte(source), deny, honorAllow) {
		actual = append(actual, f.Rule)
	}
	slices.Sort(actual)
	slices.Sort(expected)
	if !slices.Equal(actual, expected) {
		t.Fatalf("検出 %v、期待値 %v", actual, expected)
	}
}

func put(t *testing.T, path string, contents []byte) {
	t.Helper()
	if err := os.WriteFile(path, contents, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestDetectionAndExamples(t *testing.T) {
	denyPath := filepath.Join(t.TempDir(), "deny.txt")
	put(t, denyPath, []byte("SYNTHETIC-MARKER"))
	deny, err := loadDenylist("", denyPath, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	mac := strings.Join([]string{"00", "00", "5e", "00", "52", "01"}, ":")
	ip := fmt.Sprintf("%d.%d.%d.%d", 100, 64, 0, 1)
	address := "test@" + "example.invalid"
	secret := "ghp_" + strings.Repeat("s", 36)
	home := strings.Join([]string{"X:", "Users", "sample"}, "\\")
	input := strings.Join([]string{mac, ip, "fe80" + "::1", address, secret, home,
		"-----BEGIN " + "PRIVATE KEY-----", fmt.Sprintf("password %d %s", 7, "synthetic-value"), "password" + "=synthetic-value",
		"# " + "serial number = synthetic-value", "synthetic-marker"}, "\n")
	assertRules(t, "sample.txt", input, deny, true, "MAC", "IPv4", "IPv6", "メール", "トークン", "ホームディレクトリ",
		"秘密鍵", "IOS type 7", "RouterOS 秘密パラメーター", "RouterOS 識別子", "拒否語")
	allowed := strings.Join([]string{"00:00:5e:00:53:01", "0000.5e00.5301", "192.0.2.0 198.51.100.7 203.0.113.0",
		"2001:db8::2", "test@example.com test@example.org test@example.net", "person@users.noreply.github.com noreply@anthropic.com",
		"/home/<user>", "private" + "-key=<REDACTED>", address + " privacy-check: allow"}, "\n")
	assertRules(t, "sample.txt", allowed, nil, true)
	if found := findings("sample.txt", []byte(secret), nil, true); !slices.Equal(found, []Finding{{"sample.txt", 1, "トークン"}}) {
		t.Fatal(found)
	}
}

func TestSensitiveCommands(t *testing.T) {
	cases := []struct{ prefix, rule string }{
		{"enable " + "secret 5", "IOS secret"}, {"enable " + "secret 8", "IOS secret"}, {"enable " + "secret 9", "IOS secret"},
		{"username sample privilege 15 " + "secret 9", "IOS secret"}, {"snmp-server " + "community", "IOS SNMP"},
		{"snmp-server " + "host 192.0.2.10", "IOS SNMP"}, {"snmp-server " + "host 192.0.2.10 vrf example informs version 2c", "IOS SNMP"},
		{"key 2 key-" + "string 7", "IOS 鍵"}, {"ip ospf message-digest-" + "key 1 md5", "IOS 鍵"},
		{"Power supply " + "serial number :", "IOS 識別子"}, {"Top Assembly " + "Serial Number :", "IOS 識別子"},
		{"PID: WS-C3560-24PS, VID: V01, SN" + string(':'), "IOS 識別子"}, {"password:", "YAML 秘密パラメーター"}, {"psk:", "YAML 秘密パラメーター"},
	}
	for _, c := range cases {
		source := fmt.Sprintf("%s %s", c.prefix, "start-SYNTHETIC-VALUE-end")
		found := findings("fixture.txt", []byte(source), nil, true)
		var matches []Finding
		for _, f := range found {
			if f.Rule == c.rule {
				matches = append(matches, f)
			}
		}
		if !slices.Equal(matches, []Finding{{"fixture.txt", 1, c.rule}}) {
			t.Errorf("%s: %v", c.prefix, matches)
		}
	}
}

func TestRouterOSSecrets(t *testing.T) {
	for _, field := range []string{"password", "secret", "private-key", "preshared-key", "pre-shared-key", "wpa-pre-shared-key",
		"wpa2-pre-shared-key", "passphrase", "authentication-key", "mac-address", "admin-mac", "serial-number", "auth-key",
		"authentication-password", "encryption-password", "tcp-md5-key", "public-key", "custompassphrase", "wifi-psk", "vpn-secret", "psk", "ssid"} {
		t.Run(field, func(t *testing.T) {
			assertRules(t, "fixture.txt", fmt.Sprintf("/interface ethernet set %s=%q", field, "synthetic value"), nil, true, "RouterOS 秘密パラメーター")
		})
	}
}

func TestIPClasses(t *testing.T) {
	cases := []struct {
		octets   [4]int
		reported bool
	}{
		{[4]int{10, 0, 0, 2}, false}, {[4]int{172, 16, 1, 2}, false}, {[4]int{192, 168, 1, 2}, false},
		{[4]int{100, 64, 0, 1}, true}, {[4]int{127, 1, 0, 2}, false}, {[4]int{169, 254, 0, 2}, false},
		{[4]int{224, 1, 0, 2}, false}, {[4]int{240, 1, 0, 2}, true}, {[4]int{255, 255, 255, 0}, false},
		{[4]int{0, 0, 0, 63}, false}, {[4]int{0, 0, 0, 0}, false}, {[4]int{255, 255, 255, 255}, false},
	}
	for _, c := range cases {
		a := c.octets
		address := fmt.Sprintf("%d.%d.%d.%d", a[0], a[1], a[2], a[3])
		if (len(findings("fixture.txt", []byte(address), nil, true)) > 0) != c.reported {
			t.Errorf("IPv4 分類: %v", a)
		}
	}
	for _, c := range []struct {
		address  string
		reported bool
	}{
		{"fe80" + "::1%eth0", true}, {"fd00::1", false}, {"::1", false},
		{"::ffff:" + fmt.Sprintf("%d.%d.%d.%d", 100, 64, 0, 1), true}, {"::ffff:192.0.2.2", false},
	} {
		if (len(findings("fixture.txt", []byte(c.address), nil, true)) > 0) != c.reported {
			t.Error("IPv6 分類が一致しません")
		}
	}
}

func TestWildcardAndCrypt(t *testing.T) {
	wildcard := fmt.Sprintf("%d.%d.%d.%d", 0, 255, 0, 255)
	acl := fmt.Sprintf("access-list 10 permit 192.0.2.1 %s\n permit ip host  192.0.2.2 198.51.100.3 %s", wildcard, wildcard)
	assertRules(t, "fixture.txt", acl, nil, true)
	assertRules(t, "fixture.txt", wildcard, nil, true, "IPv4")
	for _, suffix := range []string{"1", "5", "6", "8", "9", "y"} {
		assertRules(t, "fixture.txt", fmt.Sprintf("$%s$syntheticSalt$syntheticHash", suffix), nil, true, "パスワードハッシュ")
	}
}

func TestAddressBoundaries(t *testing.T) {
	// 最初の候補が直前の文字で除外されても、ハイフンの次に始まる候補を検査する。
	overlapping := "x" + strings.Join([]string{"00", "00", "5e", "00", "52", "01", "02"}, "-")
	assertRules(t, "fixture.txt", overlapping, nil, true, "MAC")
	assertRules(t, "fixture.txt", "fe80"+"::1%eth0:", nil, true, "IPv6")
}

func TestHTMLNumericReferences(t *testing.T) {
	token := "ghp_" + strings.Repeat("s", 16)
	for _, ref := range []string{"&#1;", "&#xFDD0;", "&amp;#x10FFFF;"} {
		t.Run(ref, func(t *testing.T) {
			assertRules(t, "fixture.txt", token[:8]+ref+token[8:], nil, true, "トークン")
		})
	}
	t.Run("email", func(t *testing.T) {
		assertRules(t, "fixture.txt", "sample&#1;@"+"example.invalid", nil, true, "メール")
	})
}

func TestIPv6AfterZone(t *testing.T) {
	address := "2001:db8::" + "200:5eff:fe00:5301"
	assertRules(t, "fixture.txt", "fd00::1%zone-"+address, nil, true, "IPv6")
}

func TestAdjacentSecretCandidates(t *testing.T) {
	t.Run("RouterOS", func(t *testing.T) {
		assertRules(t, "fixture.txt", fmt.Sprintf("%s=%q%s=%s", "password", "<REDACTED>", "psk", "synthetic-value"),
			nil, true, "RouterOS 秘密パラメーター")
	})
	t.Run("IOS", func(t *testing.T) {
		assertRules(t, "fixture.txt", "éusername x username sample "+fmt.Sprintf("secret %d %s", 0, "synthetic-value"),
			nil, true, "IOS secret")
	})
}

// 境界に合わない候補が長い行に並んでも、行の長さの 2 乗の時間はかからない。
func TestLongLineSecretCandidates(t *testing.T) {
	cases := []struct{ name, line, rule string }{
		{"IOS 識別子", "1" + strings.Repeat("a", 100_000) + " System serial " + "number: x", "IOS 識別子"},
		{"IOS secret", strings.Repeat("xusername a ", 10_000) + "username b " + fmt.Sprintf("secret %d %s", 0, "v"), "IOS secret"},
		{"RouterOS", strings.Repeat("xssid=", 20_000) + " ssid" + "=v", "RouterOS 秘密パラメーター"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			done := make(chan []Finding, 1)
			go func() { done <- findings("fixture.txt", []byte(c.line), nil, true) }()
			select {
			case found := <-done:
				if len(found) != 1 || found[0].Rule != c.rule {
					t.Fatalf("検出 %v、期待値 %s", found, c.rule)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("5 秒たっても終わりません")
			}
		})
	}
}

func TestUnicodeCaseMatching(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deny.txt")
	// 後ろの 3 組は、見た目が同じで符号が違う。片方を拒否語リストに、もう片方を本文に書く。
	put(t, path, []byte("fixture-marker\nunıque-marker\n\u0390-marker\n\u1fe3-marker\n\ufb05-marker"))
	deny, err := loadDenylist("", path, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"FİXTURE-MARKER", "fıxture-marker", "unique-marker", "\u1fd3-marker", "\u03b0-marker", "\ufb06-marker"} {
		t.Run(marker, func(t *testing.T) {
			assertRules(t, "fixture.txt", marker, deny, true, "拒否語")
		})
	}
	t.Run("email", func(t *testing.T) {
		assertRules(t, "fixture.txt", "sample@"+"users.noreply.gİthub.com", nil, true, "メール")
	})
	t.Run("wildcard", func(t *testing.T) {
		mask := fmt.Sprintf("%d.%d.%d.%d", 0, 255, 0, 255)
		assertRules(t, "fixture.txt", "permit ip hoſt 192.0.2.1 "+mask, nil, true, "IPv4")
	})
}

func TestRouterCommentUnicodeBoundary(t *testing.T) {
	assertRules(t, "fixture.txt", "# "+"serial numberé", nil, true)
}

func TestIdentifiersAndStrictMode(t *testing.T) {
	for _, host := range []string{"$", ".localhost"} {
		assertRules(t, "fixture.txt", strings.Repeat("\\", 2)+fmt.Sprintf("wsl%s\\TestDistro\\home\\sample", host), nil, true, "ホームディレクトリ")
	}
	assertRules(t, "fixture.txt", strings.Join([]string{"example-device", "sn", "mynetname", "net"}, "."), nil, true, "RouterOS DDNS 名")
	iid := "200:5eff:fe00:5301"
	for _, prefix := range []string{"2001:db8::", "fd" + "00::"} {
		assertRules(t, "fixture.txt", prefix+iid, nil, true, "IPv6")
	}
	assertRules(t, "fixture.txt", "user@"+"1000.service", nil, true)
	input := strings.Join([]string{"sample@" + "example.invalid", allow, allow}, " ")
	assertRules(t, "fixture.txt", input, nil, true)
	assertRules(t, "fixture.txt", input, nil, false, "メール", "許可マーカー")
}

func pngChunk(tag string, data []byte) []byte {
	body := append([]byte(tag), data...)
	result := binary.BigEndian.AppendUint32([]byte(pngHeader), uint32(len(data)))
	result = append(result, body...)
	return binary.BigEndian.AppendUint32(result, crc32.ChecksumIEEE(body))
}

func pack(t *testing.T, text string, raw bool) []byte {
	t.Helper()
	var result bytes.Buffer
	var writer io.WriteCloser
	if raw {
		w, err := flate.NewWriter(&result, flate.DefaultCompression)
		if err != nil {
			t.Fatal(err)
		}
		writer = w
	} else {
		writer = zlib.NewWriter(&result)
	}
	if _, err := io.WriteString(writer, text); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return result.Bytes()
}

func diagramXML(t *testing.T, address string) string {
	t.Helper()
	xml := fmt.Sprintf("<mxGraphModel><mxCell value=%q/></mxGraphModel>", address)
	encoded := base64.StdEncoding.EncodeToString(pack(t, url.PathEscape(xml), true))
	return "<mxfile><diagram>" + encoded + "</diagram></mxfile>"
}

func TestJPEGPNGSVGAndDrawio(t *testing.T) {
	jpeg := "\xff\xd8\xff\xe1\x00\x08Exif\x00\x00\xff\xd9"
	png := pngHeader + "\x00\x00\x00\x00eXIf\x00\x00\x00\x00"
	assertRules(t, "f.jpeg", jpeg, nil, true, "JPEG EXIF")
	assertRules(t, "f.png", png, nil, true, "PNG EXIF")
	assertRules(t, "clean.jpeg", strings.Replace(jpeg, "Exif", "XXXX", 1), nil, true)
	assertRules(t, "clean.png", string(pngChunk("tEXt", []byte("Comment\x00sample"))), nil, true)
	address := "sample&#64;" + "example.invalid"
	assertRules(t, "f.drawio", diagramXML(t, address), nil, true, "メール")
	assertRules(t, "f.svg", "<svg>"+address+"</svg>", nil, true, "メール")
}

func TestEmbeddedPNGText(t *testing.T) {
	address := "sample@" + "example.invalid"
	graph := url.PathEscape(diagramXML(t, address))
	packed := pack(t, graph, false)
	for _, c := range []struct{ tag, body string }{
		{"tEXt", "mxfile\x00" + graph}, {"zTXt", "mxfile\x00\x00" + string(packed)},
		{"iTXt", "mxfile\x00\x01\x00en\x00Diagram\x00" + string(packed)},
		{"iTXt", "Description\x00\x00\x00en\x00\x00" + address},
	} {
		assertRules(t, "test.png", string(pngChunk(c.tag, []byte(c.body))), nil, true, "メール")
	}
	assertRules(t, "test.png", string(pngChunk("zTXt", []byte("Comment\x00\x00bad"))), nil, true, "PNG の読み込み")
}

func TestDrawioNestedAndPartialPages(t *testing.T) {
	address := "sample@" + "example.invalid"
	page := strings.TrimSuffix(strings.TrimPrefix(diagramXML(t, address), "<mxfile>"), "</mxfile>")
	nested := "<mxfile><diagram><group>" + page + "</group></diagram></mxfile>"
	assertRules(t, "fixture.drawio", nested, nil, true, "メール")
	assertRules(t, "fixture.drawio", "<mxfile><x:diagram>"+page+"</x:diagram></mxfile>", nil, true, "Draw.io の読み込み")
	assertRules(t, "fixture.drawio", "<mxfile xmlns:x=\"urn:fixture\"><x:diagram>"+page+"</x:diagram></mxfile>", nil, true, "メール")

	root := t.TempDir()
	path := filepath.Join(root, "fixture.drawio")
	put(t, path, []byte("<mxfile>\n"+page+"\n<diagram>!</diagram></mxfile>"))
	t.Setenv("HOMELAB_PRIVACY_DENYLIST", filepath.Join(root, "missing.txt"))
	var stderr bytes.Buffer
	if code := run(root, []string{path}, io.Discard, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "fixture.drawio:2: メール") ||
		!strings.Contains(stderr.String(), "fixture.drawio:1: Draw.io の読み込み") {
		t.Fatalf("終了コード %d、出力 %q", code, stderr.String())
	}
}

// 名前空間の決まりは、Python 版（expat）と同じに扱う。draw.io と同じく、既定の名前空間があってもページを開く。
func TestDrawioNamespaces(t *testing.T) {
	address := "sample@" + "example.invalid"
	page := strings.TrimSuffix(strings.TrimPrefix(diagramXML(t, address), "<mxfile>"), "</mxfile>")
	t.Run("default", func(t *testing.T) {
		assertRules(t, "fixture.drawio", `<mxfile xmlns="urn:fixture">`+page+"</mxfile>", nil, true, "メール")
	})
	xmlURI, xmlnsURI := "http://www.w3.org/XML/1998/namespace", "http://www.w3.org/2000/xmlns/"
	for _, source := range []string{
		`<mxfile xmlns="" xmlns:xml="` + xmlURI + `" xml:lang="ja"><diagram/></mxfile>`,
		"<mxfile><diagram/></mxfile> \t\r\n",
	} {
		t.Run(source, func(t *testing.T) { assertRules(t, "fixture.drawio", source, nil, true) })
	}
	for _, source := range []string{
		`<mxfile a="1" a="2"><diagram/></mxfile>`,
		`<mxfile xmlns:x="urn:fixture" xmlns:y="urn:fixture" x:a="1" y:a="2"><diagram/></mxfile>`,
		`<mxfile xmlns:x="urn:fixture" xmlns:x="urn:fixture"><diagram/></mxfile>`,
		`<mxfile xmlns:x=""><diagram/></mxfile>`,
		`<mxfile xmlns:xml="urn:fixture"><diagram/></mxfile>`,
		`<mxfile xmlns:x="` + xmlURI + `"><diagram/></mxfile>`,
		`<mxfile xmlns="` + xmlURI + `"><diagram/></mxfile>`,
		`<mxfile xmlns:xmlns="urn:fixture"><diagram/></mxfile>`,
		`<mxfile xmlns="` + xmlnsURI + `"><diagram/></mxfile>`,
		`<mxfile xmlns:x="` + xmlnsURI + `"><diagram/></mxfile>`,
		`<mxfile><:diagram/></mxfile>`,
		`<mxfile><diagram :a="1"/></mxfile>`,
		"<mxfile><diagram/></mxfile>" + string(rune(0xa0)),
	} {
		t.Run(source, func(t *testing.T) { assertRules(t, "fixture.drawio", source, nil, true, "Draw.io の読み込み") })
	}
}

func TestDenylist(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOMELAB_PRIVACY_DENYLIST", filepath.Join(root, "missing.txt"))
	var stderr bytes.Buffer
	deny, err := loadDenylist(root, "", &stderr)
	if deny != nil || err != nil || stderr.String() != "注意: 拒否語リストが見つかりません\n" {
		t.Fatalf("%v %v %q", deny, err, stderr.String())
	}
	path := filepath.Join(root, "deny.txt")
	put(t, path, []byte("denyword"))
	deny, err = loadDenylist(root, path, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	assertRules(t, "sample.txt", "prefix-DENYWORD-suffix", deny, true, "拒否語")
	t.Setenv("HOMELAB_PRIVACY_DENYLIST", path)
	viaEnv, err := loadDenylist(root, "", io.Discard)
	if err != nil || viaEnv.String() != deny.String() {
		t.Fatalf("%v %v", viaEnv, err)
	}
}

func TestEmptyDenylistStops(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sample.txt")
	put(t, path, []byte("plain text"))
	t.Setenv("HOMELAB_PRIVACY_DENYLIST", filepath.Join(root, "missing.txt"))
	if code := run(root, []string{path}, io.Discard, io.Discard); code != 0 {
		t.Fatalf("拒否語リストが無いときは、注意を出して続けるはずです: %d", code)
	}
	var stderr bytes.Buffer
	if code := run(root, []string{"--denylist", "", path}, io.Discard, &stderr); code != 1 ||
		!strings.Contains(stderr.String(), "漏えい検査を完了できません") {
		t.Fatalf("空の --denylist で止まりません: %d %q", code, stderr.String())
	}
	t.Setenv("HOMELAB_PRIVACY_DENYLIST", "")
	if code := run(root, []string{path}, io.Discard, io.Discard); code != 1 {
		t.Fatalf("空の HOMELAB_PRIVACY_DENYLIST で止まりません: %d", code)
	}
}

func TestStagedReadsIndex(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOMELAB_PRIVACY_DENYLIST", filepath.Join(root, "missing.txt"))
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", output, err)
		}
	}
	check := func(option string, expected int) {
		t.Helper()
		if code := run(root, []string{option}, io.Discard, io.Discard); code != expected {
			t.Fatalf("%s: %d", option, code)
		}
	}
	git("init")
	const name = "sample file.txt"
	path := filepath.Join(root, name)
	put(t, path, []byte("test@"+"example.invalid"))
	git("add", "--", name)
	put(t, path, []byte("test@example.net"))
	check("--staged", 1)
	check("--all", 0)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check("--staged", 1)
	git("rm", "--cached", "-f", "--", name)
	check("--staged", 0)
}

func TestDefaultDenylist(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOMELAB_PRIVACY_DENYLIST", "unused")
	if err := os.Unsetenv("HOMELAB_PRIVACY_DENYLIST"); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "repo")
	var stderr bytes.Buffer
	deny, err := loadDenylist(repo, "", &stderr)
	if deny != nil || err != nil || stderr.String() != "注意: 拒否語リストが見つかりません\n" {
		t.Fatalf("%v %v %q", deny, err, stderr.String())
	}
	path := filepath.Join(root, "homelab-private/privacy/denylist.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	put(t, path, []byte("\ufeff default-marker \n"))
	deny, err = loadDenylist(repo, "", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	assertRules(t, "sample.txt", "prefix-DEFAULT-MARKER-suffix", deny, true, "拒否語")
}
