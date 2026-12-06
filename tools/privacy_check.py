"""Check proposed public files without printing the matched secrets."""

import argparse
import base64
import binascii
from collections.abc import Iterable, Iterator
from dataclasses import dataclass
from html import unescape
from ipaddress import IPv4Address, IPv4Network, IPv6Address, IPv6Network
import os
from pathlib import Path
import re
import subprocess
import sys
from urllib.parse import unquote
import xml.etree.ElementTree as ET
import zlib

from tools.labdata import ROOT, configure_console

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
    r"(?<!\S)(?=" + IPV4_ATOM + r"[ \t]+(?P<mask>" + IPV4_ATOM + r")(?=\s|$))", re.I
)
NAMED_WILDCARD = re.compile(r"\bwildcard(?:[ -]mask)?[ \t:=]+(?P<mask>" + IPV4_ATOM + r")(?=\s|$)", re.I)
IPV6 = re.compile(
    r"(?<![\w:])(?:[0-9a-f]{0,4}:){2,7}(?:[0-9]{1,3}(?:\.[0-9]{1,3}){3}|[0-9a-f]{0,4})"
    r"(?:%[\w.-]+)?(?![\w:]|\.[0-9])", re.I
)
PLACEHOLDER = re.compile(r"(<REDACTED>)")
ROUTER_FIELDS = r"(?:[\w-]*?(?:password|secret|key|passphrase|psk)|mac-address|admin-mac|serial-number|ssid)"
ROUTER_VALUE = re.compile(
    r"(?<![\w-])(?P<name>" + ROUTER_FIELDS + r")="
    r'(?P<value>"(?:\\.|[^"\\])*"|\'(?:\\.|[^\'\\])*\'|[^\s;"\']+)', re.I
)
ROUTER_COMMENT = re.compile(r"^[ \t]*#[ \t]*(?:serial number|software id)\b[^\r\n]*(?:\r?\n|$)", re.I | re.M)
IPV4_NOT_REPORTED = tuple(IPv4Network(cidr) for cidr in (
    "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4",
    "192.0.2.0/24", "198.51.100.0/24", "203.0.113.0/24",
))
IPV6_GLOBAL = IPv6Network("2000::/3")  # privacy-check: allow (network classification)
IPV6_LINK_LOCAL = IPv6Network("fe80::/10")  # privacy-check: allow (network classification)
IPV6_EXAMPLE = IPv6Network("2001:db8::/32")
TOKENS = re.compile(
    r"(?<![\w-])(?:gh[pos]_[\w]{16,}|github_pat_[\w]{16,}|sk-ant-[\w-]{12,}|"
    r"sk-[\w-]{16,}|AIza[0-9A-Za-z_-]{35}|AKIA[A-Z0-9]{16}|xox[baprs]-[\w-]{12,})(?![\w-])"
)
PRIVATE_KEY = re.compile(r"-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----")
HOME_PATH = re.compile(
    r"(?:[a-z]:[\\/]+Users[\\/]+|/(?:Users|home)/|"
    r"\\\\wsl\$\\+[^\\\r\n]+\\+home\\+|\\\\wsl\.localhost\\+)(?!<|\$|%)[^\s\\/\"'<>\x60]+", re.I
)
IOS_TYPE7 = re.compile(r"""\b(?:secret|password)\s+7\s+(?P<value>"[^"]+"|'[^']+'|[^\s"'`]+)""", re.I)
CRYPT_HASH = re.compile(r"\$(?:1|5|6|8|9|y)\$[./0-9A-Za-z+=-]+\$[./0-9A-Za-z$+=-]+")
SECRET_VALUE = r"""(?P<value>"[^"]+"|'[^']+'|[^\s"'`,;}#]+)"""
SECRET_PATTERNS = (
    ("IOS secret", re.compile(
        r"\b(?:enable\s+secret(?:\s+level\s+\d+)?|username\s+\S+[^\r\n]*?\s+secret)"
        r"\s+(?:\d\s+)?" + SECRET_VALUE, re.I
    )),
    ("IOS SNMP", re.compile(
        r"\bsnmp-server\s+(?:community|host\s+\S+(?:\s+vrf\s+\S+)?"
        r"(?:\s+(?:traps|informs))?(?:\s+version\s+(?:1|2c|3\s+(?:auth|noauth|priv)))?)\s+"
        + SECRET_VALUE, re.I
    )),
    ("IOS 鍵", re.compile(
        r"\b(?:key-string(?:\s+\d)?|ip\s+ospf\s+message-digest-key\s+\d+\s+\S+(?:\s+\d)?)\s+"
        + SECRET_VALUE, re.I
    )),
    ("IOS 識別子", re.compile(
        r"\b(?:(?:power supply|top assembly)\s+serial number\s*:?\s+|"
        r"[A-Z][\w ]*serial number\s*:\s*|processor board ID\s+|S[N]:\s*)" + SECRET_VALUE, re.I
    )),
    ("YAML 秘密パラメーター", re.compile(
        r"""(?<![\w-])["']?(?:password|psk)["']?:[ \t]+""" + SECRET_VALUE, re.I
    )),
)
CLOUD_DDNS = re.compile(r"\b[\w.-]+\.sn\.mynetname\.net\b", re.I)
ALLOWED_DOMAINS = {"example.com", "example.org", "example.net", "users.noreply.github.com"}
ALLOW = "privacy-check: allow"
PNG_HEADER = b"\x89PNG\r\n\x1a\n"
MAX_EXPANDED = 16 * 1024 * 1024


@dataclass(frozen=True)
class Finding:
    path: str
    line: int
    rule: str

    def __str__(self) -> str:
        return f"{self.path}:{self.line}: {self.rule}"


def sensitive_v4(value: str) -> bool:
    """Report addresses that are not private, documentation or a netmask."""
    try:
        ip = IPv4Address(value)
    except ValueError:
        return False
    if any(ip in network for network in IPV4_NOT_REPORTED):
        return False
    number = int(ip)
    inverse = number ^ 0xFFFFFFFF
    return (number & (number + 1)) != 0 and (inverse & (inverse + 1)) != 0


def sensitive_v6(value: str) -> bool:
    try:
        ip = IPv6Address(value.partition("%")[0])
    except ValueError:
        return False
    if ip.ipv4_mapped is not None:
        return sensitive_v4(str(ip.ipv4_mapped))
    if ip.packed[11:13] == b"\xff\xfe":
        return True
    return (ip in IPV6_GLOBAL or ip in IPV6_LINK_LOCAL) and ip not in IPV6_EXAMPLE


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


def canonical_mac(value: str) -> str:
    return re.sub(r"[.:-]", "", value).lower()


def load_denylist(path: Path | None = None, *, root: Path = ROOT) -> re.Pattern[str] | None:
    source = path or os.environ.get("HOMELAB_PRIVACY_DENYLIST")
    if source is None:
        source = root.parent / "homelab-private/privacy/denylist.txt"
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


def line_matches(text: str, denylist: re.Pattern[str] | None) -> Iterator[tuple[str, str]]:
    for match in MAC.finditer(text):
        if not canonical_mac(match[0]).startswith("00005e0053"):
            yield "MAC", match[0]
    for match in EMAIL.finditer(text):
        email = match[0].lower()
        if (email.rsplit("@", 1)[1] not in ALLOWED_DOMAINS and email != "noreply@anthropic.com"
                and not USER_UNIT.fullmatch(email)):
            yield "メール", match[0]
    for match in IPV6.finditer(text):
        if sensitive_v6(match[0]):
            yield "IPv6", match[0]
    offsets = wildcard_offsets(text)
    for match in IPV4.finditer(text):
        if match.start() not in offsets and sensitive_v4(match[0]):
            yield "IPv4", match[0]
    for rule, pattern in (
        ("秘密鍵", PRIVATE_KEY), ("トークン", TOKENS), ("ホームディレクトリ", HOME_PATH),
        ("パスワードハッシュ", CRYPT_HASH), ("RouterOS DDNS 名", CLOUD_DDNS), ("ディスク UUID", FSCK_UUID),
    ):
        for match in pattern.finditer(text):
            yield rule, match[0]
    for rule, pattern in (
        ("IOS type 7", IOS_TYPE7), ("RouterOS 秘密パラメーター", ROUTER_VALUE), *SECRET_PATTERNS,
    ):
        for match in pattern.finditer(text):
            value = match["value"].strip("\"'")
            if value and not PLACEHOLDER.fullmatch(value):
                yield rule, value
    if ROUTER_COMMENT.search(text):
        yield "RouterOS 識別子", text
    if denylist:
        for part in PLACEHOLDER.split(text)[::2]:
            for match in denylist.finditer(part):
                yield "拒否語", match[0]


def jpeg_exif(data: bytes) -> bool:
    cursor = 2
    while cursor < len(data) and data[cursor] == 0xFF:
        while cursor < len(data) and data[cursor] == 0xFF:
            cursor += 1
        if cursor >= len(data):
            break
        marker = data[cursor]
        cursor += 1
        if marker in (0xDA, 0xD9):
            break
        if marker == 0x01 or 0xD0 <= marker <= 0xD7:
            continue
        length = int.from_bytes(data[cursor:cursor + 2], "big")
        if length < 2 or cursor + length > len(data):
            break
        if marker == 0xE1 and data[cursor + 2:cursor + length].startswith(b"Exif\0\0"):
            return True
        cursor += length
    return False


def png_chunks(data: bytes) -> Iterator[tuple[bytes, bytes]]:
    cursor = len(PNG_HEADER)
    while cursor + 12 <= len(data):
        length = int.from_bytes(data[cursor:cursor + 4], "big")
        chunk = data[cursor + 4:cursor + 8]
        end = cursor + 8 + length
        if end + 4 > len(data):
            raise ValueError("Incomplete PNG chunk")
        yield chunk, data[cursor + 8:end]
        if chunk == b"IEND":
            break
        cursor = end + 4


def inflate(compressed: bytes, wbits: int = zlib.MAX_WBITS) -> bytes:
    decoder = zlib.decompressobj(wbits)
    contents = decoder.decompress(compressed, MAX_EXPANDED)
    if not decoder.eof:
        raise ValueError("Incomplete compressed content")
    return contents


def png_text(chunk: bytes, data: bytes) -> tuple[str, str, str]:
    keyword, body = data.split(b"\0", 1)
    if chunk == b"iTXt":
        flag, method = body[:2]
        if flag not in (0, 1) or method != 0:
            raise ValueError("Invalid PNG text compression")
        _, translated, payload = body[2:].split(b"\0", 2)
        content = inflate(payload) if flag else payload
        return keyword.decode("latin-1"), translated.decode("utf-8"), content.decode("utf-8")
    if chunk == b"zTXt":
        if not body.startswith(b"\0"):
            raise ValueError("Invalid PNG text compression")
        body = inflate(body[1:])
    return keyword.decode("latin-1"), "", body.decode("latin-1")


def diagram_pages(text: str) -> Iterator[tuple[int, str]]:
    """Decode draw.io pages stored as base64 and raw DEFLATE."""
    xml = ET.fromstring(text)
    for page in xml.iter("diagram"):
        value = (page.text or "").strip()
        if len(page) or not value or value.startswith("<"):
            continue
        compressed = base64.b64decode("".join(value.split()), validate=True)
        contents = inflate(compressed, -zlib.MAX_WBITS)
        line = text[:text.find(value)].count("\n") + 1
        yield line, unquote(contents.decode("utf-8"), errors="strict")


def inspect_text(path: str, lines: Iterable[str], denylist: re.Pattern[str] | None,
                 *, container_line: int | None = None, honor_allow: bool = True) -> Iterator[Finding]:
    for number, line in enumerate(lines, 1):
        if honor_allow and ALLOW in line:
            continue
        decoded = unescape(unescape(line))
        matches = set(line_matches(line, denylist))
        if decoded != line:
            matches.update(line_matches(decoded, denylist))
        rules = {rule for rule, _ in matches}
        if not honor_allow and (ALLOW in line or ALLOW in decoded):
            rules.add("許可マーカー")
        for rule in sorted(rules):
            yield Finding(path, container_line or number, rule)


def inspect_png(path: str, data: bytes, denylist: re.Pattern[str] | None) -> Iterator[Finding]:
    try:
        for chunk, body in png_chunks(data):
            if chunk == b"eXIf":
                yield Finding(path, 1, "PNG EXIF")
            if chunk not in (b"tEXt", b"zTXt", b"iTXt"):
                continue
            keyword, translated, content = png_text(chunk, body)
            decoded = unquote(content, errors="strict")
            yield from inspect_text(path, [keyword, translated, *decoded.splitlines()], denylist,
                                    container_line=1, honor_allow=False)
            xml = decoded.strip()
            if xml.startswith(("<mxfile", "<?xml")):
                for _, page in diagram_pages(xml):
                    yield from inspect_text(path, page.splitlines(), denylist,
                                            container_line=1, honor_allow=False)
    except (ET.ParseError, ValueError, zlib.error):
        yield Finding(path, 1, "PNG の読み込み")


def inspect(path: str, data: bytes, denylist: re.Pattern[str] | None = None,
            *, honor_allow: bool = True) -> Iterator[Finding]:
    if data.startswith(PNG_HEADER):
        yield from inspect_png(path, data, denylist)
        return
    if data.startswith(b"\xff\xd8"):
        if jpeg_exif(data):
            yield Finding(path, 1, "JPEG EXIF")
        return
    is_diagram = path.lower().endswith(".drawio")
    is_svg = path.lower().endswith(".svg")
    if b"\0" in data and not (is_diagram or is_svg) and honor_allow:
        return
    try:
        text = data.decode("utf-8-sig")
    except UnicodeDecodeError:
        if is_diagram or is_svg or not honor_allow:
            yield Finding(path, 1, "テキストの読み込み")
        return
    yield from inspect_text(path, text.splitlines(), denylist, honor_allow=honor_allow)
    if is_diagram:
        try:
            for number, decoded in diagram_pages(text):
                yield from inspect_text(path, decoded.splitlines(), denylist,
                                        container_line=number, honor_allow=honor_allow)
        except (ET.ParseError, binascii.Error, zlib.error, ValueError):
            yield Finding(path, 1, "Draw.io の読み込み")


def git(root: Path, *args: str) -> bytes:
    return subprocess.run(
        ["git", *args], cwd=root, check=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    ).stdout


def git_paths(root: Path, *, staged: bool) -> list[str]:
    args = ("diff", "--cached", "--name-only", "--diff-filter=ACMRT", "-z") if staged else (
        "ls-files", "--cached", "--others", "--exclude-standard", "-z",
    )
    return sorted({part for part in git(root, *args).decode("utf-8").split("\0") if part})


def scan(root: Path, paths: list[Path], *, staged: bool, all_files: bool,
         denylist: re.Pattern[str] | None) -> Iterator[Finding]:
    if staged or all_files:
        for label in git_paths(root, staged=staged):
            path = root / label
            if staged:
                yield from inspect(label, git(root, "show", f":{label}"), denylist)
            elif path.is_symlink():
                yield from inspect(label, path.readlink().as_posix().encode(), denylist)
            elif path.is_file():
                yield from inspect(label, path.read_bytes(), denylist)
        return
    for candidate in paths:
        path = candidate.absolute()
        if not path.exists() and not path.is_symlink():
            raise FileNotFoundError
        items = sorted(path.rglob("*")) if path.is_dir() and not path.is_symlink() else [path]
        for item in items:
            label = Path(os_relative(item, root)).as_posix()
            if item.is_symlink():
                yield from inspect(label, item.readlink().as_posix().encode(), denylist)
            elif item.is_file():
                yield from inspect(label, item.read_bytes(), denylist)


def os_relative(path: Path, root: Path) -> str:
    from os.path import relpath

    try:
        return relpath(path, root)
    except ValueError:
        return path.name


def main(argv: list[str] | None = None, *, root: Path = ROOT) -> int:
    parser = argparse.ArgumentParser(description="公開ファイルに含まれる情報を検査する")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--staged", action="store_true")
    mode.add_argument("--all", action="store_true")
    parser.add_argument("--denylist", type=Path)
    parser.add_argument("paths", nargs="*", type=Path)
    args = parser.parse_args(argv)
    if bool(args.paths) == bool(args.staged or args.all):
        print("--staged、--all、またはファイルやフォルダを指定してください", file=sys.stderr)
        return 1
    found = False
    try:
        denylist = load_denylist(args.denylist, root=root)
        for finding in scan(root, args.paths, staged=args.staged, all_files=args.all, denylist=denylist):
            print(finding, file=sys.stderr)
            found = True
    except (OSError, ValueError, subprocess.CalledProcessError):
        print("漏えい検査を完了できません。対象ファイル、Git、拒否語リストを確認してください", file=sys.stderr)
        return 1
    return int(found)


if __name__ == "__main__":
    configure_console()
    raise SystemExit(main())
