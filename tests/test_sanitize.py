import hashlib
import hmac
from pathlib import Path

import pytest

from tools.sanitize import key_material, load_denylist, mask_v4, mask_v6, sanitize


def test_common_and_idempotence(tmp_path: Path) -> None:
    denyfile = tmp_path / "deny.txt"
    denyfile.write_text("synthetic-marker\n", encoding="utf-8")
    deny = load_denylist(denyfile)
    source = (
        "00:00:5e:00:53:01 00-00-5E-00-53-01 0000.5e00.5301 test@example.com "
        "192.0.2.1 198.51.100.2 203.0.113.3 2001:db8::3 SYNTHETIC-MARKER "
        "255.255.255.0 0.0.0.63 0.0.0.0 255.255.255.255 ::1"
    )
    clean, counts = sanitize(source, denylist=deny)
    assert clean.split()[:4] == ["<MAC-1>", "<MAC-1>", "<MAC-1>", "<EMAIL-1>"]
    assert counts == {"MAC": 3, "EMAIL": 1, "IPV4": 3, "IPV6": 1, "DENYLIST": 1}
    assert clean.endswith("255.255.255.0 0.0.0.63 0.0.0.0 255.255.255.255 ::1")
    assert sanitize(clean, denylist=deny) == (clean, {})


@pytest.mark.parametrize("parts,masked", [
    ((10, 0, 0, 2), False), ((172, 16, 1, 2), False), ((192, 168, 1, 2), False),
    ((100, 64, 0, 1), True), ((127, 1, 0, 2), False), ((169, 254, 0, 2), False),
    ((224, 1, 0, 2), False), ((240, 1, 0, 2), True),
])
def test_ipv4_classes(parts: tuple[int, ...], masked: bool) -> None:
    assert mask_v4(".".join(map(str, parts))) is masked


def test_ipv6_classes() -> None:
    assert mask_v6("fe80" + "::1%eth0")
    assert not mask_v6("fd00::1")
    assert not mask_v6("::1")
    assert mask_v6("::ffff:192.0.2.2")


def test_non_contiguous_ios_wildcard() -> None:
    wildcard = ".".join(map(str, (0, 255, 0, 255)))
    text = f"access-list 10 permit 192.0.2.1 {wildcard}\n permit ip host  192.0.2.2 198.51.100.3 {wildcard}"
    clean, _ = sanitize(text, "ios")
    assert clean == f"access-list 10 permit <IPV4-1> {wildcard}\n permit ip host  <IPV4-2> <IPV4-3> {wildcard}"
    assert sanitize(clean, "ios") == (clean, {})


def test_hmac(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    path = tmp_path / "key"
    path.write_bytes(b"synthetic-key-material")
    monkeypatch.setenv("HOMELAB_SANITIZE_KEY_FILE", str(path))
    key = key_material()
    assert key is not None
    expected = hmac.new(key, b"192.0.2.1", hashlib.sha256).hexdigest()[:8]
    assert sanitize("192.0.2.1", **{"key": key})[0] == f"<IPV4:{expected}>"
    assert sanitize("192.0.2.2 192.0.2.1", **{"key": key})[0].endswith(f"<IPV4:{expected}>")


def test_ios() -> None:
    sensitive_lines = (
        ("enable " "secret 5", "SAMPLE"),
        ("username sample-user privilege 15 " "secret 9", "SAMPLE"),
        ("snmp-server community", "SAMPLE RO"),
        (" key-string", "SAMPLE"),
        ("Processor board ID", "SAMPLE"),
        ("System " "serial number:", "SAMPLE"),
        ("Motherboard " "serial number :", "SAMPLE"),
    )
    source = "\n".join(" ".join(parts) for parts in sensitive_lines) + """
enable password SAMPLE LONG-VALUE
snmp-server user SAMPLE SAMPLE-GROUP v3 auth sha SAMPLE priv aes 128 SAMPLE
tacacs-server host 192.0.2.1 key 7 SAMPLE
radius-server key SAMPLE
ntp authentication-key 1 md5 SAMPLE 7
line vty 0 4
 password {type7} SAMPLE
crypto isakmp key SAMPLE address 192.0.2.1
 pre-shared-key local SAMPLE
 ppp chap password 0 SAMPLE
crypto pki certificate chain TEST
 certificate self-signed 01
  SAMPLE
 quit
!
Base ethernet MAC Address: 0000.5e00.5301
""".format(type7=7)
    clean, counts = sanitize(source, "ios")
    assert "SAMPLE\n" not in clean and " SAMPLE " not in clean and "LONG-VALUE" not in clean
    assert "snmp-server user <REDACTED> SAMPLE-GROUP" in clean
    assert "certificate" not in clean and "0000.5e00.5301" not in clean
    assert counts["IOS_CERT"] == 1 and counts["IOS_HARDWARE_ID"] == 4
    assert counts["IOS_SECRET"] == 15
    assert sanitize(clean, "ios") == (clean, {})


def test_routeros() -> None:
    fields = (
        "password", "secret", "private-key", "preshared-key", "pre-shared-key", "wpa-pre-shared-key",
        "wpa2-pre-shared-key", "passphrase", "authentication-key", "mac-address", "admin-mac", "serial-number",
        "auth-key", "authentication-password", "encryption-password", "tcp-md5-key", "public-key",
        "custompassphrase", "wifi-psk", "vpn-secret", "ssid",
    )
    options = " ".join(f'{field}="test value"' for field in fields)
    source = f"# serial number = SAMPLE\n# software id = SAMPLE\n/interface ethernet set {options}\n"
    clean, counts = sanitize(source, "routeros")
    assert clean == "/interface ethernet set " + " ".join(f"{field}=<REDACTED>" for field in fields) + "\n"
    assert counts == {"ROUTEROS_ID": 2, "ROUTEROS_VALUE": len(fields)}
    assert sanitize(clean, "routeros") == (clean, {})


def test_linux_facts_mode_removed() -> None:
    with pytest.raises(ValueError, match="kind"):
        sanitize("{}", "linux-facts")
