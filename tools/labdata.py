"""Load and validate the declared home lab data."""

import argparse
from collections import defaultdict
from collections.abc import Iterator
from ipaddress import IPv4Address, IPv4Network
import json
from pathlib import Path
import sys
from typing import Any

import yaml
from jsonschema import Draft202012Validator

ROOT = Path(__file__).resolve().parents[1]
SOURCES = {
    "hardware": "data/hardware.yml",
    "network": "data/network.yml",
    "inventory": "inventory/hosts.yml",
}


class DataError(ValueError):
    """The declared data could not be validated."""


def configure_console() -> None:
    """Keep Japanese CLI output readable when Windows redirects the streams."""
    for stream in (sys.stdout, sys.stderr):
        stream.reconfigure(encoding="utf-8")


class UniqueLoader(yaml.SafeLoader):
    """Reject duplicate YAML keys before they can be silently overwritten."""

    def construct_mapping(self, node: yaml.MappingNode, deep: bool = False) -> dict:
        keys = set()
        for key_node, _ in node.value:
            key = self.construct_object(key_node, deep=deep)
            if key in keys:
                raise ValueError(f"{key_node.start_mark.line + 1} 行目のキーが重複しています")
            keys.add(key)
        return super().construct_mapping(node, deep)


SCHEMA_MESSAGES = {
    "additionalProperties": "定義されていない項目があります",
    "enum": "許可された値を指定してください",
    "maximum": "上限を超えています",
    "minimum": "下限を下回っています",
    "minLength": "空の文字列は指定できません",
    "pattern": "指定の形式と一致しません",
    "required": "必須項目がありません",
    "type": "値の型が正しくありません",
}


def inventory_hosts(group: dict[str, Any]) -> Iterator[tuple[str, dict[str, Any]]]:
    """Yield explicitly declared hosts throughout the inventory tree."""
    yield from group.get("hosts", {}).items()
    for child in group.get("children", {}).values():
        yield from inventory_hosts(child)


def semantic_errors(data: dict[str, Any]) -> list[str]:
    errors: list[str] = []
    devices: set[str] = set()
    networks: dict[str, IPv4Network | None] = {}
    for device in data["hardware"]["devices"]:
        device_id = device["id"]
        if device_id in devices:
            errors.append(f"hardware.yml: 機器 ID が重複しています ({device_id})")
        devices.add(device_id)

    for network in data["network"]["networks"]:
        network_id = network["id"]
        label = f"network.yml: ネットワーク {network_id}"
        if network_id in networks:
            errors.append(f"{label} の ID が重複しています")
        try:
            cidr = IPv4Network(network["cidr"])
            if "/" not in network["cidr"]:
                raise ValueError
        except ValueError:
            cidr = None
            errors.append(f"{label} の CIDR は IPv4 のネットワークを指定してください")
        networks[network_id] = cidr
        gateway = network["gateway"]
        if gateway not in (None, "unknown"):
            try:
                gateway_ip = IPv4Address(gateway)
                if cidr is not None and gateway_ip not in cidr:
                    errors.append(f"{label} のゲートウェイが CIDR の範囲外です")
            except ValueError:
                errors.append(f"{label} のゲートウェイが IPv4 アドレスではありません")
        if network["dhcp_server"] not in (None, "unknown") and network["dhcp_server"] not in devices:
            errors.append(f"{label} の DHCP サーバーが機器一覧にありません")

    addresses: dict[str, set[str]] = defaultdict(set)
    fixed: set[IPv4Address] = set()
    for index, address in enumerate(data["network"]["addresses"], 1):
        device_id, network_id, value = (address[key] for key in ("device", "network", "ip"))
        label = f"network.yml: addresses の {index} 件目"
        if device_id not in devices:
            errors.append(f"{label} の機器が存在しません")
        if network_id not in networks:
            errors.append(f"{label} のネットワークが存在しません")
        if value == "dhcp":
            continue
        try:
            ip = IPv4Address(value)
        except ValueError:
            errors.append(f"{label} の ip は dhcp または IPv4 アドレスを指定してください")
            continue
        cidr = networks.get(network_id)
        if cidr is not None and ip not in cidr:
            errors.append(f"{label} の IP アドレスが CIDR の範囲外です")
        if ip in fixed:
            errors.append(f"{label} の固定 IP が重複しています")
        fixed.add(ip)
        addresses[device_id].add(value)

    for group in data["inventory"].values():
        for host, variables in inventory_hosts(group):
            if host not in devices:
                errors.append(f"hosts.yml: {host} が機器一覧にありません")
            if variables.get("ansible_host") not in addresses.get(host, set()):
                errors.append(f"hosts.yml: {host} の ansible_host が固定 IP と一致しません")
    return errors


def load_data(root: Path = ROOT) -> dict[str, Any]:
    """Read all three sources or raise a Japanese validation error."""
    data = {}
    errors = []
    for name, relative in SOURCES.items():
        try:
            value = yaml.load((root / relative).read_text(encoding="utf-8"), Loader=UniqueLoader)
        except yaml.YAMLError as exc:
            mark = getattr(exc, "problem_mark", None)
            location = f" ({mark.line + 1} 行目)" if mark else ""
            errors.append(f"{relative}: YAML の形式が正しくありません{location}")
            continue
        except (OSError, ValueError, TypeError) as exc:
            detail = str(exc) if type(exc) is ValueError else "UTF-8 の YAML を読み込めません"
            errors.append(f"{relative}: {detail}")
            continue
        schema = json.loads((root / "data/schema" / f"{name}.json").read_text(encoding="utf-8"))
        for error in Draft202012Validator(schema).iter_errors(value):
            path = ".".join(map(str, error.absolute_path)) or "(ルート)"
            detail = SCHEMA_MESSAGES.get(error.validator, "スキーマと一致しません")
            if error.validator == "required":
                detail += " (" + ", ".join(key for key in error.validator_value if key not in error.instance) + ")"
            errors.append(f"{relative}: {path}: {detail}")
        data[name] = value
    if not errors:
        errors = semantic_errors(data)
    if errors:
        raise DataError("\n".join(errors))
    return data


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="正本とインベントリを検査する")
    parser.add_argument("command", choices=["validate"])
    parser.parse_args(argv)
    try:
        load_data()
    except DataError as exc:
        print(exc, file=sys.stderr)
        return 1
    print("正本とインベントリの検査に合格しました")
    return 0


if __name__ == "__main__":
    configure_console()
    raise SystemExit(main())
