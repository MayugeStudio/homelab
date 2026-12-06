import base64
from pathlib import Path
import struct
import subprocess
from urllib.parse import quote
import zlib

import pytest

from tools.privacy_check import PNG_HEADER, inspect, load_denylist, main


def test_detection_and_examples(tmp_path: Path) -> None:
    denyfile = tmp_path / "deny.txt"
    denyfile.write_text("SYNTHETIC-MARKER", encoding="utf-8")
    mac = ":".join(["00", "00", "5e", "00", "52", "01"])
    ip = ".".join(map(str, (100, 64, 0, 1)))
    address = "test@" + "example.invalid"
    secret = "ghp_" + "s" * 36
    home = "\\".join(["X:", "Users", "sample"])
    lines = [
        mac, ip, "fe80" + "::1", address, secret, home,
        "-----BEGIN " + "PRIVATE KEY-----",
        f"password {7} " + "synthetic-value", "password" + "=synthetic-value",
        "# " + "serial number = synthetic-value", "synthetic-marker",
    ]
    rules = {finding.rule for finding in inspect("sample.txt", "\n".join(lines).encode(), load_denylist(denyfile))}
    assert rules == {
        "MAC", "IPv4", "IPv6", "メール", "トークン", "ホームディレクトリ",
        "秘密鍵", "IOS type 7", "RouterOS 秘密パラメーター", "RouterOS 識別子", "拒否語",
    }
    allowed = [
        "00:00:5e:00:53:01", "0000.5e00.5301", "192.0.2.0 198.51.100.7 203.0.113.0",
        "2001:db8::2", "test@example.com test@example.org test@example.net",
        "person@users.noreply.github.com noreply@anthropic.com",
        "/home/<user>", "private" + "-key=<REDACTED>",
        f"{address} privacy-check: allow",
    ]
    assert not list(inspect("sample.txt", "\n".join(allowed).encode()))
    for finding in inspect("sample.txt", secret.encode()):
        assert secret not in str(finding)
        assert str(finding) == "sample.txt:1: トークン"


@pytest.mark.parametrize(("prefix", "rule"), [
    ("enable " "secret 5", "IOS secret"), ("enable " "secret 8", "IOS secret"),
    ("enable " "secret 9", "IOS secret"), ("username sample privilege 15 " "secret 9", "IOS secret"),
    ("snmp-server " "community", "IOS SNMP"), ("snmp-server " "host 192.0.2.10", "IOS SNMP"),
    ("snmp-server " "host 192.0.2.10 vrf example informs version 2c", "IOS SNMP"),
    ("key 2 key-" "string 7", "IOS 鍵"), ("ip ospf message-digest-" "key 1 md5", "IOS 鍵"),
    ("Power supply " "serial number :", "IOS 識別子"), ("Top Assembly " "Serial Number :", "IOS 識別子"),
    ('PID: WS-C3560-24PS, VID: V01, SN:', "IOS 識別子"),
    ("password:", "YAML 秘密パラメーター"), ("psk:", "YAML 秘密パラメーター"),
])
def test_sensitive_commands(prefix: str, rule: str) -> None:
    value = "start-SYNTHETIC-VALUE-end"
    source = " ".join((prefix, value))
    assert [str(item) for item in inspect("fixture.txt", source.encode()) if item.rule == rule] == [
        f"fixture.txt:1: {rule}",
    ]


@pytest.mark.parametrize("field", [
    "password", "secret", "private-key", "preshared-key", "pre-shared-key", "wpa-pre-shared-key",
    "wpa2-pre-shared-key", "passphrase", "authentication-key", "mac-address", "admin-mac", "serial-number",
    "auth-key", "authentication-password", "encryption-password", "tcp-md5-key", "public-key",
    "custompassphrase", "wifi-psk", "vpn-secret", "psk", "ssid",
])
def test_routeros_secrets(field: str) -> None:
    source = f'/interface ethernet set {field}="synthetic value"'.encode()
    assert [item.rule for item in inspect("fixture.txt", source)] == ["RouterOS 秘密パラメーター"]


@pytest.mark.parametrize(("parts", "reported"), [
    ((10, 0, 0, 2), False), ((172, 16, 1, 2), False), ((192, 168, 1, 2), False),
    ((100, 64, 0, 1), True), ((127, 1, 0, 2), False), ((169, 254, 0, 2), False),
    ((224, 1, 0, 2), False), ((240, 1, 0, 2), True),
    ((255, 255, 255, 0), False), ((0, 0, 0, 63), False), ((0, 0, 0, 0), False), ((255, 255, 255, 255), False),
])
def test_ipv4_classes(parts: tuple[int, ...], reported: bool) -> None:
    address = ".".join(map(str, parts))
    assert bool(list(inspect("fixture.txt", address.encode()))) is reported


@pytest.mark.parametrize(("address", "reported"), [
    ("fe80" + "::1%eth0", True), ("fd00::1", False), ("::1", False),
    ("::ffff:" + ".".join(map(str, (100, 64, 0, 1))), True), ("::ffff:192.0.2.2", False),
])
def test_ipv6_classes(address: str, reported: bool) -> None:
    assert bool(list(inspect("fixture.txt", address.encode()))) is reported


def test_non_contiguous_ios_wildcard() -> None:
    wildcard = ".".join(map(str, (0, 255, 0, 255)))
    acl = f"access-list 10 permit 192.0.2.1 {wildcard}\n permit ip host  192.0.2.2 198.51.100.3 {wildcard}"
    assert not list(inspect("fixture.txt", acl.encode()))
    assert [item.rule for item in inspect("fixture.txt", wildcard.encode())] == ["IPv4"]


@pytest.mark.parametrize("identifier", ["1", "5", "6", "8", "9", "y"])
def test_crypt(identifier: str) -> None:
    source = f"${identifier}$syntheticSalt$syntheticHash"
    assert [item.rule for item in inspect("fixture.txt", source.encode())] == ["パスワードハッシュ"]


def test_device_identifiers_and_wsl_paths() -> None:
    addresses = ["\\" * 2 + rf"wsl{host}\TestDistro\home\sample" for host in ("$", ".localhost")]
    for address in addresses:
        assert [item.rule for item in inspect("fixture.txt", address.encode())] == ["ホームディレクトリ"]
    ddns = ".".join(("example-device", "sn", "mynetname", "net"))
    assert [item.rule for item in inspect("fixture.txt", ddns.encode())] == ["RouterOS DDNS 名"]
    iid = "200:5eff:fe00:5301"
    for address in (f"2001:db8::{iid}", "fd" + f"00::{iid}"):
        assert [item.rule for item in inspect("fixture.txt", address.encode())] == ["IPv6"]
    assert not list(inspect("fixture.txt", b"user@1000.service"))


def test_strict_mode_rejects_double_allow_marker() -> None:
    address = "sample@" + "example.invalid"
    marker = "privacy-check: allow"
    source = f"{address} {marker} {marker}".encode()
    assert not list(inspect("fixture.txt", source))
    assert {item.rule for item in inspect("fixture.txt", source, honor_allow=False)} == {
        "メール", "許可マーカー",
    }


def png_chunk(tag: bytes, data: bytes) -> bytes:
    return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", zlib.crc32(tag + data))


def test_jpeg_png_svg_and_drawio() -> None:
    jpeg = b"\xff\xd8\xff\xe1\x00\x08Exif\0\0\xff\xd9"
    png = PNG_HEADER + struct.pack(">I", 0) + b"eXIf" + b"\0" * 4
    assert [item.rule for item in inspect("f.jpeg", jpeg)] == ["JPEG EXIF"]
    assert [item.rule for item in inspect("f.png", png)] == ["PNG EXIF"]
    assert not list(inspect("clean.jpeg", jpeg.replace(b"Exif", b"XXXX")))
    assert not list(inspect("clean.png", PNG_HEADER + png_chunk(b"tEXt", b"Comment\0sample")))
    address = 'sample&#64;' + 'example.invalid'
    xml = f'<mxGraphModel><mxCell value="{address}"/></mxGraphModel>'
    compress = zlib.compressobj(wbits=-15)
    payload = quote(xml).encode()
    encoded = base64.b64encode(compress.compress(payload) + compress.flush()).decode()
    assert [item.rule for item in inspect("f.drawio", f"<mxfile><diagram>{encoded}</diagram></mxfile>".encode())] == ["メール"]
    assert [item.rule for item in inspect("f.svg", f"<svg>{address}</svg>".encode())] == ["メール"]


def test_png_embedded_text_and_drawio_pages() -> None:
    address = "sample@" + "example.invalid"
    xml = f'<mxGraphModel><mxCell value="{address}"/></mxGraphModel>'
    compressor = zlib.compressobj(wbits=-15)
    packed = base64.b64encode(compressor.compress(quote(xml).encode()) + compressor.flush()).decode()
    graph = quote(f"<mxfile><diagram>{packed}</diagram></mxfile>").encode()
    for tag, data in (
        (b"tEXt", b"mxfile\0" + graph),
        (b"zTXt", b"mxfile\0\0" + zlib.compress(graph)),
        (b"iTXt", b"mxfile\0\x01\0en\0Diagram\0" + zlib.compress(graph)),
        (b"iTXt", b"Description\0\0\0en\0\0" + address.encode()),
    ):
        assert [item.rule for item in inspect("test.png", PNG_HEADER + png_chunk(tag, data))] == ["メール"]
    assert [item.rule for item in inspect("test.png", PNG_HEADER + png_chunk(b"zTXt", b"Comment\0\0bad"))] == [
        "PNG の読み込み",
    ]


def test_missing_denylist_notice_and_partial_matching(tmp_path: Path, monkeypatch: pytest.MonkeyPatch,
                                                      capsys: pytest.CaptureFixture[str]) -> None:
    monkeypatch.delenv("HOMELAB_PRIVACY_DENYLIST", raising=False)
    assert load_denylist(root=tmp_path / "repo") is None
    assert capsys.readouterr().err.splitlines() == ["注意: 拒否語リストが見つかりません"]
    file = tmp_path / "deny.txt"
    file.write_text("denyword", encoding="utf-8")
    denylist = load_denylist(file)
    assert [item.rule for item in inspect("sample.txt", b"prefix-DENYWORD-suffix", denylist)] == ["拒否語"]


def test_staged_reads_index_not_working_tree(tmp_path: Path) -> None:
    def git(*args: str) -> None:
        subprocess.run(["git", *args], cwd=tmp_path, check=True, capture_output=True)

    git("init")
    path = tmp_path / "sample file.txt"
    path.write_text("test@" + "example.invalid", encoding="utf-8")
    git("add", "--", path.name)
    path.write_text("test@example.net", encoding="utf-8")
    assert main(["--staged"], root=tmp_path) == 1
    assert main(["--all"], root=tmp_path) == 0
    path.unlink()
    assert main(["--staged"], root=tmp_path) == 1
    git("rm", "--cached", "-f", "--", path.name)
    assert main(["--staged"], root=tmp_path) == 0
