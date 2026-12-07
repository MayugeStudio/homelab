package main

import (
	"encoding/binary"
	"net/netip"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const word = `\p{L}\p{N}_`
const space = `\p{Z}\t-\r\x1c-\x1f\x85`
const ip4Atom = `(?:[0-9]{1,3}\.){3}[0-9]{1,3}`
const secretValue = `("[^"]+"|'[^']+'|[^\s"'\x60,;}#]+)`

// Python の re は、大文字と小文字を区別しないとき、次の文字を同じ文字として扱う。
// Go の (?i) では同じにならないものがあるので、照合の前にそろえる。
// Unicode の全部の文字で、そろえたあとの扱いが Python 3.13 と同じになることを確かめた。
var foldPython = strings.NewReplacer(
	"ı", "i", "İ", "i", "ſ", "s",
	"\u1fd3", "\u0390", // どちらも ΐ
	"\u1fe3", "\u03b0", // どちらも ΰ
	"\ufb06", "\ufb05", // ﬆ（st）と ﬅ（ſt）
)

func lowerASCII(text string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, text)
}

// Python の \s、\S と同じ空白文字を扱う。
func compile(pattern string) *regexp.Regexp {
	pattern = strings.NewReplacer(`[^\s`, "[^"+space, `\s`, "["+space+"]", `\S`, "[^"+space+"]").Replace(pattern)
	return regexp.MustCompile(pattern)
}

var (
	mac           = compile(`(?i)(?:^|[^` + word + `:])([0-9a-f]{2}(?::[0-9a-f]{2}){5}|[0-9a-f]{2}(?:-[0-9a-f]{2}){5}|[0-9a-f]{4}(?:\.[0-9a-f]{4}){2})`)
	email         = compile(`[` + word + `.!#$%&'*+?^\x60{|}~-]+@[` + word + `-]+(?:\.[` + word + `-]+)+`)
	userUnit      = compile(`^user@[0-9]+\.service$`)
	uuid          = compile(`(?i)systemd-fsck@dev-disk-by\\x2duuid-[0-9a-f]{4,}(?:(?:-|\\x2d)[0-9a-f]+)*\.service`)
	ipv4          = compile(ip4Atom)
	ipv6          = compile(`(?i)(?:[0-9a-f]{0,4}:){2,7}(?:[0-9]{1,3}(?:\.[0-9]{1,3}){3}|[0-9a-f]{0,4})`)
	wildcardLine  = compile(`(?im)^[ \t]*(?:(?:access-list \S+ |\p{Nd}+ +)?(?:permit|deny) |(?:no )?network )[^\r\n]*`)
	wildcardNamed = compile(`(?i)wildcard(?:[ -]mask)?[ \t:=]+(` + ip4Atom + ")")
	wildcardGap   = compile(`^[ \t]+$`)
	routerComment = compile(`(?im)^[ \t]*#[ \t]*(?:serial number|software id)`)
	tokens        = compile(`(?:gh[pos]_[` + word + `]{16,}|github_pat_[` + word + `]{16,}|sk-ant-[` + word + `-]{12,}|sk-[` + word + `-]{16,}|AIza[0-9A-Za-z_-]{35}|AKIA[A-Z0-9]{16}|xox[baprs]-[` + word + `-]{12,})`)
	key           = compile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)
	home          = compile(`(?i)(?:[a-z]:[\\/]+Users[\\/]+|/(?:Users|home)/|\\\\wsl\$\\+[^\\\r\n]+\\+home\\+|\\\\wsl\.localhost\\+)([^\s\\/"'<>\x60]+)`) // privacy-check: allow
	crypt         = compile(`\$(?:1|5|6|8|9|y)\$[./0-9A-Za-z+=-]+\$[./0-9A-Za-z$+=-]+`)
	cloud         = compile(`(?i)[` + word + `.-]+\.sn\.mynetname\.net`)
)

// 秘密の型は、頭で直前の 1 文字を読む。その文字が語の文字（RouterOS と YAML では - も）なら、
// そこからは照合を始めない。Python 版の \b と (?<![\w-]) に当たる。
// 境界を型の中で調べるので、境界に合わない候補から探し直さずに済む。
func secretPattern(extra, body string) *regexp.Regexp {
	return compile(`[^` + word + extra + `]` + body)
}

var secrets = []struct {
	rule    string
	pattern *regexp.Regexp
}{
	{"IOS type 7", secretPattern("", `(?i)(?:secret|password)\s+7\s+("[^"]+"|'[^']+'|[^\s"'\x60]+)`)},
	{"RouterOS 秘密パラメーター", secretPattern("-", `(?i)(?:[`+word+`-]*?(?:password|secret|key|passphrase|psk)|mac-address|admin-mac|serial-number|ssid)=("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^\s;"']+)`)},
	{"IOS secret", secretPattern("", `(?i)(?:enable\s+secret(?:\s+level\s+\p{Nd}+)?|username\s+\S+[^\r\n]*?\s+secret)\s+(?:\p{Nd}\s+)?`+secretValue)},
	{"IOS SNMP", secretPattern("", `(?i)snmp-server\s+(?:community|host\s+\S+(?:\s+vrf\s+\S+)?(?:\s+(?:traps|informs))?(?:\s+version\s+(?:1|2c|3\s+(?:auth|noauth|priv)))?)\s+`+secretValue)},
	{"IOS 鍵", secretPattern("", `(?i)(?:key-string(?:\s+\p{Nd})?|ip\s+ospf\s+message-digest-key\s+\p{Nd}+\s+\S+(?:\s+\p{Nd})?)\s+`+secretValue)},
	{"IOS 識別子", secretPattern("", `(?i)(?:(?:power supply|top assembly)\s+serial number\s*:?\s+|[A-Z][`+word+` ]*serial number\s*:\s*|processor board ID\s+|S[N]:\s*)`+secretValue)},
	{"YAML 秘密パラメーター", secretPattern("-", `(?i)["']?(?:password|psk)["']?:[ \t]+`+secretValue)},
}

var ignoredV4 = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
}

var (
	globalV6  = netip.MustParsePrefix("2000::/3")  // privacy-check: allow (network classification)
	localV6   = netip.MustParsePrefix("fe80::/10") // privacy-check: allow (network classification)
	exampleV6 = netip.MustParsePrefix("2001:db8::/32")
)

func sensitiveV4(ip netip.Addr) bool {
	if !ip.Is4() {
		return false
	}
	for _, prefix := range ignoredV4 {
		if prefix.Contains(ip) {
			return false
		}
	}
	octets := ip.As4()
	number := binary.BigEndian.Uint32(octets[:])
	inverse := ^number
	return number&(number+1) != 0 && inverse&(inverse+1) != 0
}

func sensitiveV6(ip netip.Addr) bool {
	if !ip.Is6() {
		return false
	}
	if ip.Is4In6() {
		return sensitiveV4(ip.Unmap())
	}
	octets := ip.As16()
	if octets[11] == 0xff && octets[12] == 0xfe {
		return true
	}
	return (globalV6.Contains(ip) || localV6.Contains(ip)) && !exampleV6.Contains(ip)
}

func before(text string, index int) rune {
	r, _ := utf8.DecodeLastRuneInString(text[:index])
	return r
}

func after(text string, index int) rune {
	r, _ := utf8.DecodeRuneInString(text[index:])
	return r
}

func isWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

func wordOr(r rune, extra string) bool {
	return isWord(r) || strings.ContainsRune(extra, r)
}

func spaceOrEnd(text string, index int) bool {
	r := after(text, index)
	return index == len(text) || isSpace(r)
}

func isSpace(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

func precededByHost(text string, end int) bool {
	for end > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:end])
		if !isSpace(r) {
			break
		}
		end -= size
	}
	return end >= 4 && strings.EqualFold(text[end-4:end], "host") && !isWord(before(text, end-4))
}

func followedByOctet(text string, index int) bool {
	return index+1 < len(text) && text[index] == '.' && text[index+1] >= '0' && text[index+1] <= '9'
}

func wildcardOffsets(text string) map[int]bool {
	offsets := make(map[int]bool)
	for _, match := range wildcardNamed.FindAllStringSubmatchIndex(text, -1) {
		if !isWord(before(text, match[0])) && spaceOrEnd(text, match[1]) {
			offsets[match[2]] = true
		}
	}
	for _, line := range wildcardLine.FindAllStringIndex(text, -1) {
		part := text[line[0]:line[1]]
		ips := ipv4.FindAllStringIndex(part, -1)
		for i := 0; i+1 < len(ips); i++ {
			a, b := ips[i], ips[i+1]
			if (a[0] == 0 || isSpace(before(part, a[0]))) &&
				wildcardGap.MatchString(part[a[1]:b[0]]) && spaceOrEnd(part, b[1]) && !precededByHost(part, a[0]) {
				offsets[line[0]+b[0]] = true
				i++
			}
		}
	}
	return offsets
}

func accepted(pattern *regexp.Regexp, text string, boundary func(int, int) bool, scan func(string) bool) bool {
	for _, match := range pattern.FindAllStringIndex(text, -1) {
		if boundary(match[0], match[1]) && scan(text[match[0]:match[1]]) {
			return true
		}
	}
	return false
}

func lineRules(text string, denylist *regexp.Regexp, rules map[string]bool) {
	anyValue := func(string) bool { return true }
	bounded := func(extra string) func(int, int) bool {
		return func(start, end int) bool {
			return !wordOr(before(text, start), extra) && !wordOr(after(text, end), extra)
		}
	}
	for _, match := range mac.FindAllStringSubmatchIndex(text, -1) {
		if wordOr(after(text, match[3]), ":") {
			continue
		}
		canonical := strings.NewReplacer(":", "", "-", "", ".", "").Replace(strings.ToLower(text[match[2]:match[3]]))
		if !strings.HasPrefix(canonical, "00005e0053") {
			rules["MAC"] = true
		}
	}
	for _, value := range email.FindAllString(text, -1) {
		value = lowerASCII(value)
		_, domain, _ := strings.Cut(value, "@")
		switch domain {
		case "example.com", "example.org", "example.net", "users.noreply.github.com":
			continue
		}
		if value != "noreply@anthropic.com" && !userUnit.MatchString(value) {
			rules["メール"] = true
		}
	}
	// ゾーン名は候補に含めず、その先に現れるアドレスも検査する。
	for _, match := range ipv6.FindAllStringIndex(text, -1) {
		start, end := match[0], match[1]
		if !bounded(":")(start, end) || followedByOctet(text, end) {
			continue
		}
		ip, _ := netip.ParseAddr(text[start:end])
		if sensitiveV6(ip) {
			rules["IPv6"] = true
		}
	}
	folded := foldPython.Replace(text)
	var offsets map[int]bool
	for _, match := range ipv4.FindAllStringIndex(folded, -1) {
		start, end := match[0], match[1]
		if wordOr(before(folded, start), ".") || isWord(after(folded, end)) || followedByOctet(folded, end) {
			continue
		}
		ip, _ := netip.ParseAddr(folded[start:end])
		if !sensitiveV4(ip) {
			continue
		}
		if offsets == nil {
			offsets = wildcardOffsets(folded)
		}
		if !offsets[start] {
			rules["IPv4"] = true
		}
	}
	if key.MatchString(text) {
		rules["秘密鍵"] = true
	}
	if accepted(tokens, text, bounded("-"), anyValue) {
		rules["トークン"] = true
	}
	for _, match := range home.FindAllStringSubmatchIndex(folded, -1) {
		if !strings.ContainsRune("<$%", after(folded, match[2])) {
			rules["ホームディレクトリ"] = true
		}
	}
	if crypt.MatchString(text) {
		rules["パスワードハッシュ"] = true
	}
	for _, match := range cloud.FindAllStringIndex(text, -1) {
		name := text[match[0] : match[1]-len(".sn.mynetname.net")]
		if !isWord(after(text, match[1])) && strings.IndexFunc(name, isWord) >= 0 {
			rules["RouterOS DDNS 名"] = true
		}
	}
	if accepted(uuid, folded, func(_, end int) bool { return !isWord(after(folded, end)) }, anyValue) {
		rules["ディスク UUID"] = true
	}
	// 行の前に改行を 1 つ足し、行頭の候補でも、型の頭で直前の 1 文字を読めるようにする。
	padded := "\n" + folded
	for _, secret := range secrets {
		for offset := 0; ; {
			match := secret.pattern.FindStringSubmatchIndex(padded[offset:])
			if match == nil {
				break
			}
			value := strings.Trim(padded[offset+match[2]:offset+match[3]], "\"'")
			if value != "" && value != "<REDACTED>" {
				rules[secret.rule] = true
				break
			}
			// 次の候補は、この値の直後から始まる。値の最後の 1 文字が、その候補の境界になる。
			end := offset + match[1]
			_, size := utf8.DecodeLastRuneInString(padded[:end])
			offset = end - size
		}
	}
	if accepted(routerComment, folded, func(_, end int) bool { return !isWord(after(folded, end)) }, anyValue) {
		rules["RouterOS 識別子"] = true
	}
	if denylist != nil {
		for _, part := range strings.Split(folded, "<REDACTED>") {
			if denylist.MatchString(part) {
				rules["拒否語"] = true
			}
		}
	}
}
