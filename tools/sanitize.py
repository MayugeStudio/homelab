"""Redact sensitive values from text and structured data."""

import argparse
from collections import Counter
import hashlib
import hmac
from ipaddress import IPv4Address, IPv4Network, IPv6Address, IPv6Network
import os
from pathlib import Path
import re
import sys
from typing import Any

from tools.labdata import ROOT, configure_console

KINDS = ("generic", "ios", "routeros")
MAC = re.compile(r"(?<![\w:])(?:[0-9a-f]{2}(?::[0-9a-f]{2}){5}|[0-9a-f]{2}(?:-[0-9a-f]{2}){5}|[0-9a-f]{4}(?:\.[0-9a-f]{4}){2})(?![\w:])", re.I)
EMAIL = re.compile(r"[\w.!#$%&'*+?^`{|}~-]+@[\w-]+(?:\.[\w-]+)+")
USER_UNIT = re.compile(r"user@[0-9]+\.service")
FSCK_UUID = re.compile(
    r"(?<=systemd-fsck@dev-disk-by\\x2duuid-)"
    r"[0-9a-f]{4,}(?:(?:-|\\x2d)[0-9a-f]+)*(?=\.service\b)", re.I
)
IPV4_ATOM = r"(?:[0-9]{1,3}\.){3}[0-9]{1,3}"
IPV4 = re.compile(r"(?<![\w.])" + IPV4_ATOM + r"(?![\w]|\.[0-9])")
IOS_WILDCARD_LINE = re.compile(
    r"^[ \t]*(?:(?:access-list \S+ |\d+ +)?(?:permit|deny) |(?:no )?network )[^\r\n]*", re.I | re.M
)
IOS_WILDCARD_PAIR = re.compile(
    r"(?<!\S)(?=(?:" + IPV4_ATOM +
    r"|<IPV4(?::[0-9a-f]{8}|-[0-9]+)>)[ \t]+(?P<mask>" + IPV4_ATOM + r")(?=\s|$))", re.I
)
NAMED_WILDCARD = re.compile(r"\bwildcard(?:[ -]mask)?[ \t:=]+(?P<mask>" + IPV4_ATOM + r")(?=\s|$)", re.I)
IPV6 = re.compile(
    r"(?<![\w:])(?:[0-9a-f]{0,4}:){2,7}(?:[0-9]{1,3}(?:\.[0-9]{1,3}){3}|[0-9a-f]{0,4})"
    r"(?:%[\w.-]+)?(?![\w:]|\.[0-9])", re.I
)
PLACEHOLDER = re.compile(r"(<(?:REDACTED|(?:MAC|EMAIL|IPV4|IPV6|UUID)(?::[0-9a-f]{8}|-[0-9]+))>)")
ROUTER_FIELDS = r"(?:[\w-]*?(?:password|secret|key|passphrase|psk)|mac-address|admin-mac|serial-number|ssid)"
ROUTER_VALUE = re.compile(
    r"(?<![\w-])(?P<name>" + ROUTER_FIELDS + r")="
    r'(?P<value>"(?:\\.|[^"\\])*"|\'(?:\\.|[^\'\\])*\'|[^\s;"\']+)', re.I
)
ROUTER_COMMENT = re.compile(r"^[ \t]*#[ \t]*(?:serial number|software id)\b[^\r\n]*(?:\r?\n|$)", re.I | re.M)
IOS_CERT = re.compile(r"^[ \t]*crypto pki certificate chain\b[^\n]*(?:\n(?:[ \t]+[^\n]*|quit[ \t]*))*\n?", re.I | re.M)
IOS_SECRET = re.compile(
    r"^(?P<prefix>[ \t]*(?:"
    r"enable (?:secret|password)(?: level \d+)?|"
    r"username \S+.*? (?:secret|password)|"
    r"snmp-server community|key-string|"
    r"(?:tacacs-server|radius-server) (?:host \S+.*?)?\bkey|"
    r"(?:tacacs|radius) server \S+.*? key|key|"
    r"ntp authentication-key \S+ \S+|password|"
    r"crypto isakmp key|pre-shared-key(?: (?:local|remote))?|ppp chap password"
    r")(?:[ \t]+(?:[0-9]|md5|sha1|sha256))?[ \t]+)"
    r'(?P<value>"(?:\\.|[^"\\])*"|\'(?:\\.|[^\'\\])*\'|[^\s]+)(?P<rest>[^\r\n]*)', re.I | re.M
)
IOS_SECRET_TO_EOL = re.compile(r"^\s*(?:enable|username|key-string|password|pre-shared-key|ppp chap password)\s", re.I)
IOS_SNMP_USER = re.compile(r"^(?P<prefix>[ \t]*snmp-server user[ \t]+)(?P<user>\S+)(?P<rest>[^\r\n]*)", re.I | re.M)
IOS_SNMP_KEYS = re.compile(r"(?P<prefix>\b(?:auth \S+|priv \S+(?: \d+)?)[ \t]+)(?P<value>\S+)", re.I)
IOS_SERIAL = re.compile(
    r"^(?P<prefix>[ \t]*(?:Processor board ID|System serial number|Motherboard serial number|Base ethernet MAC Address)"
    r"(?:[ \t]*:)?[ \t]+|[ \t]*(?:System serial number|Motherboard serial number|Base ethernet MAC Address)[ \t]*:[ \t]*)"
    r"(?P<value>[^\r\n]+)", re.I | re.M
)
IPV4_PRIVATE = tuple(IPv4Network(cidr) for cidr in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"))
IPV4_LOCAL = IPV4_PRIVATE + tuple(IPv4Network(cidr) for cidr in ("127.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4"))
IPV4_EXAMPLE = tuple(IPv4Network(cidr) for cidr in ("192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24"))
IPV6_GLOBAL = IPv6Network("2000::/3")  # privacy-check: allow (network classification)
IPV6_LINK_LOCAL = IPv6Network("fe80::/10")  # privacy-check: allow (network classification)
IPV6_EXAMPLE = IPv6Network("2001:db8::/32")


def mask_v4(value: str, *, allow_documentation: bool = False) -> bool:
    try:
        ip = IPv4Address(value)
    except ValueError:
        return False
    if any(ip in network for network in IPV4_LOCAL):
        return False
    number = int(ip)
    inverse = number ^ 0xFFFFFFFF
    if (number & (number + 1)) == 0 or (inverse & (inverse + 1)) == 0:
        return False
    return not (allow_documentation and any(ip in network for network in IPV4_EXAMPLE))


def wildcard_offsets(text: str) -> set[int]:
    """Recognize non-contiguous wildcard masks from their syntax."""
    offsets = {match.start("mask") for match in NAMED_WILDCARD.finditer(text)}
    for line in IOS_WILDCARD_LINE.finditer(text):
        next_address = 0
        for pair in IOS_WILDCARD_PAIR.finditer(line[0]):
            if pair.start() < next_address or re.search(r"\bhost\s+$", line[0][:pair.start()], re.I):
                continue
            offsets.add(line.start() + pair.start("mask"))
            next_address = pair.end("mask")
    return offsets


def mask_v6(value: str, *, allow_documentation: bool = False) -> bool:
    try:
        ip = IPv6Address(value.partition("%")[0])
    except ValueError:
        return False
    if ip.ipv4_mapped is not None:
        return mask_v4(str(ip.ipv4_mapped), allow_documentation=allow_documentation)
    if ip.packed[11:13] == b"\xff\xfe":
        return True
    return (ip in IPV6_GLOBAL or ip in IPV6_LINK_LOCAL) and not (allow_documentation and ip in IPV6_EXAMPLE)


def canonical_mac(value: str) -> str:
    return re.sub(r"[.:-]", "", value).lower()


def key_material(path: Path | None = None) -> bytes | None:
    source = path or os.environ.get("HOMELAB_SANITIZE_KEY_FILE")
    if source is None:
        return None
    secret = Path(source).read_bytes()
    if not secret:
        raise ValueError("HMAC の鍵ファイルが空です")
    return secret


def load_denylist(path: Path | None = None, *, root: Path = ROOT) -> re.Pattern[str] | None:
    source = path or os.environ.get("HOMELAB_PRIVACY_DENYLIST")
    if source is None:
        default = root.parent / "homelab-private/privacy/denylist.txt"
        source = default
    try:
        lines = Path(source).read_text(encoding="utf-8-sig").splitlines()
    except FileNotFoundError:
        print("注意: 拒否語リストが見つかりません", file=sys.stderr)
        return None
    words = {line.strip() for line in lines if line.strip()}
    if not words:
        return None
    longest_first = sorted((-len(word), word) for word in words)
    return re.compile("|".join(re.escape(word) for _, word in longest_first), re.I)


class Sanitizer:
    """Maintain consistent replacements and rule counts across related files."""

    def __init__(self, key: bytes | None = None, denylist: re.Pattern[str] | None = None) -> None:
        self.key = key
        self.denylist = denylist
        self.counts: Counter[str] = Counter()
        self.tokens: dict[str, dict[str, str]] = {}
        self.reserved: Counter[str] = Counter()

    def token(self, rule: str, value: str) -> str:
        self.counts[rule] += 1
        if self.key is not None:
            digest = hmac.new(self.key, value.encode("utf-8"), hashlib.sha256).hexdigest()[:8]
            return f"<{rule}:{digest}>"
        tokens = self.tokens.setdefault(rule, {})
        if value not in tokens:
            self.reserved[rule] += 1
            tokens[value] = f"<{rule}-{self.reserved[rule]}>"
        return tokens[value]

    def redact(self, value: str, rule: str) -> str:
        if value == "<REDACTED>":
            return value
        self.counts[rule] += 1
        return "<REDACTED>"

    def common(self, text: str) -> str:
        for match in PLACEHOLDER.finditer(text):
            numbered = re.fullmatch(r"<([A-Z0-9]+)-(\d+)>", match[0])
            if numbered:
                label, number = numbered.groups()
                self.reserved[label] = max(self.reserved[label], int(number))
        text = MAC.sub(lambda m: self.token("MAC", canonical_mac(m[0])), text)
        text = EMAIL.sub(
            lambda m: m[0] if USER_UNIT.fullmatch(m[0]) else self.token("EMAIL", m[0].casefold()), text,
        )
        text = FSCK_UUID.sub(lambda m: self.token("UUID", m[0].lower().replace(r"\x2d", "-")), text)
        text = IPV6.sub(
            lambda m: self.token("IPV6", str(IPv6Address(m[0].partition("%")[0])))
            if mask_v6(m[0]) else m[0], text,
        )
        offsets = wildcard_offsets(text)
        text = IPV4.sub(
            lambda m: self.token("IPV4", m[0]) if m.start() not in offsets and mask_v4(m[0]) else m[0],
            text,
        )
        if self.denylist:
            parts = PLACEHOLDER.split(text)
            for index in range(0, len(parts), 2):
                parts[index] = self.denylist.sub(lambda m: self.redact(m[0], "DENYLIST"), parts[index])
            return "".join(parts)
        return text

    def ios(self, text: str) -> str:
        text, count = IOS_CERT.subn("", text)
        self.counts["IOS_CERT"] += count
        text = IOS_SECRET.sub(self.ios_secret, text)
        text = IOS_SNMP_USER.sub(
            lambda m: m["prefix"] + self.redact(m["user"], "IOS_SECRET")
            + IOS_SNMP_KEYS.sub(lambda k: k["prefix"] + self.redact(k["value"], "IOS_SECRET"), m["rest"]),
            text,
        )
        return IOS_SERIAL.sub(lambda m: m["prefix"] + self.redact(m["value"], "IOS_HARDWARE_ID"), text)

    def ios_secret(self, match: re.Match[str]) -> str:
        prefix, value, rest = match["prefix"], match["value"], match["rest"]
        if IOS_SECRET_TO_EOL.match(prefix):
            complete = (value + rest).rstrip()
            rest = (value + rest)[len(complete):]
            value = complete
        return prefix + self.redact(value, "IOS_SECRET") + rest

    def routeros(self, text: str) -> str:
        text, count = ROUTER_COMMENT.subn("", text)
        self.counts["ROUTEROS_ID"] += count
        # Terse exports can wrap long lines with a backslash.
        text = re.sub(r"\\\r?\n[ \t]*", "", text)
        return ROUTER_VALUE.sub(lambda m: m["name"] + "=" + self.redact(m["value"], "ROUTEROS_VALUE"), text)

    def structured(self, value: Any) -> Any:
        """Sanitize strings while preserving the structure."""
        if isinstance(value, dict):
            result = {}
            for key, item in value.items():
                clean_key = self.common(key)
                if clean_key in result:
                    raise ValueError("伏せ字の適用後にキーが重複しました")
                result[clean_key] = self.structured(item)
            return result
        if isinstance(value, list):
            return [self.structured(item) for item in value]
        return self.common(value) if isinstance(value, str) else value

    def sanitize(self, text: str, kind: str = "generic") -> str:
        if kind == "ios":
            text = self.ios(text)
        elif kind == "routeros":
            text = self.routeros(text)
        elif kind != "generic":
            raise ValueError("kind が正しくありません")
        return self.common(text)

    def report(self) -> None:
        for rule, count in sorted(self.counts.items()):
            if count:
                print(f"{rule}: {count} 件", file=sys.stderr)


def sanitize(text: str, kind: str = "generic", *, key: bytes | None = None,
             denylist: re.Pattern[str] | None = None) -> tuple[str, Counter[str]]:
    """Return sanitized text and the number of substitutions by rule."""
    cleaner = Sanitizer(key, denylist)
    return cleaner.sanitize(text, kind), +cleaner.counts


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="指定したテキストに伏せ字を適用する")
    parser.add_argument("kind", choices=KINDS)
    parser.add_argument("source", nargs="?", type=Path, help="省略すると標準入力")
    parser.add_argument("-o", "--output", type=Path)
    parser.add_argument("--key-file", type=Path)
    parser.add_argument("--denylist", type=Path)
    args = parser.parse_args(argv)
    try:
        cleaner = Sanitizer(key_material(args.key_file), load_denylist(args.denylist))
        if cleaner.key is None:
            print("警告: HMAC の鍵がないため連番で伏せます", file=sys.stderr)
        source = args.source.read_text(encoding="utf-8") if args.source else sys.stdin.buffer.read().decode("utf-8")
        output = cleaner.sanitize(source, args.kind).replace("\r\n", "\n").replace("\r", "\n")
        if args.output:
            args.output.write_bytes(output.encode("utf-8"))
        else:
            sys.stdout.buffer.write(output.encode("utf-8"))
        cleaner.report()
    except (OSError, ValueError):
        print("伏せ字の処理に失敗しました。入力、鍵、拒否語リストを確認してください", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    configure_console()
    raise SystemExit(main())
