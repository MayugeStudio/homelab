from pathlib import Path
import shutil

import pytest
import yaml

from tools.gen_docs import generate
from tools.labdata import ROOT, SOURCES, DataError, load_data


def write_sources(root: Path, sources: dict) -> None:
    for key, relative in SOURCES.items():
        path = root / relative
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(yaml.safe_dump(sources[key], allow_unicode=True), encoding="utf-8")


@pytest.fixture
def sources(tmp_path: Path) -> dict:
    shutil.copytree(ROOT / "data/schema", tmp_path / "data/schema")
    return {
        "hardware": {"devices": [{
            "id": "sample-router", "name": "試験機 | A", "category": "router", "role": "試験用",
            "vendor": "unknown", "model": "unknown", "cpu": None, "memory": None, "storage": None,
            "interfaces": "unknown", "os": "unknown", "status": "active", "in_lab": True,
        }]},
        "network": {
            "networks": [{
                "id": "sample-net", "name": "試験 LAN", "cidr": "192.0.2.0/24", "vlan": None,
                "gateway": "192.0.2.1", "dhcp_server": "sample-router", "in_lab": True,
            }],
            "addresses": [{"device": "sample-router", "network": "sample-net", "ip": "192.0.2.1"}],
        },
        "inventory": {"all": {"children": {"ios": {"hosts": {
            "sample-router": {"ansible_host": "192.0.2.1"}
        }}}}},
    }


def test_validate_and_generate(tmp_path: Path, sources: dict) -> None:
    write_sources(tmp_path, sources)
    assert load_data(tmp_path) == sources
    assert not generate(tmp_path)
    outputs = sorted((tmp_path / "docs/generated").iterdir())
    original = [path.read_bytes() for path in outputs]
    assert all(content.endswith(b"\n") and b"\r" not in content for content in original)
    assert "要確認 **4 件**" in original[0].decode()
    assert r"試験機 \| A" in original[0].decode()
    assert not generate(tmp_path, check=True)
    generate(tmp_path)
    assert [path.read_bytes() for path in outputs] == original
    outputs[1].write_bytes(b"stale\n")
    assert generate(tmp_path, check=True) == ["docs/generated/ip-plan.md"]
    assert outputs[1].read_bytes() == b"stale\n"


def test_semantic_errors(tmp_path: Path, sources: dict) -> None:
    device = sources["hardware"]["devices"][0]
    sources["hardware"]["devices"].append(device.copy())
    network = sources["network"]["networks"][0]
    network.update(gateway="198.51.100.1", dhcp_server="missing")
    sources["network"]["networks"].append(network.copy())
    sources["network"]["addresses"].extend([
        {"device": "ghost", "network": "absent", "ip": "192.0.2.1"},
        {"device": "sample-router", "network": "sample-net", "ip": "198.51.100.1"},
    ])
    hosts = sources["inventory"]["all"]["children"]["ios"]["hosts"]
    hosts["missing"] = {"ansible_host": "203.0.113.1"}
    write_sources(tmp_path, sources)
    with pytest.raises(DataError) as error:
        generate(tmp_path)
    assert not (tmp_path / "docs").exists()
    assert all(word in str(error.value) for word in (
        "機器 ID が重複", "ネットワーク sample-net の ID が重複", "ゲートウェイが CIDR の範囲外",
        "DHCP サーバーが機器一覧にありません", "機器が存在しません", "ネットワークが存在しません",
        "固定 IP が重複", "IP アドレスが CIDR の範囲外", "が機器一覧にありません", "ansible_host が固定 IP と一致しません",
    ))


def test_schema_and_duplicate_keys(tmp_path: Path, sources: dict) -> None:
    sources["hardware"]["devices"][0]["in_lab"] = "unknown"
    write_sources(tmp_path, sources)
    with pytest.raises(DataError, match="in_lab: 値の型"):
        load_data(tmp_path)
    (tmp_path / SOURCES["inventory"]).write_text("all: {}\nall: {}\n", encoding="utf-8")
    with pytest.raises(DataError, match="キーが重複"):
        load_data(tmp_path)


def test_bad_cidr_and_ip(tmp_path: Path, sources: dict) -> None:
    sources["network"]["networks"][0]["cidr"] = "192.0.2.1/24"
    sources["network"]["addresses"][0]["ip"] = "unknown"
    write_sources(tmp_path, sources)
    with pytest.raises(DataError, match="CIDR は IPv4") as error:
        load_data(tmp_path)
    assert "dhcp または IPv4" in str(error.value)
