import re

import yaml

from tools.labdata import ROOT


PLAYBOOK = ROOT / "ansible/playbooks/collect_state.yml"
MODULES = {
    "ansible.builtin.assert", "ansible.builtin.command", "ansible.builtin.copy", "ansible.builtin.file",
    "ansible.builtin.service_facts", "ansible.builtin.set_fact", "ansible.builtin.setup", "ansible.builtin.stat",
    "cisco.ios.ios_command", "community.routeros.command",
}
TASK_DIRECTIVES = {
    "name", "vars", "block", "delegate_to", "loop", "become", "register", "changed_when", "failed_when",
    "check_mode", "no_log", "when",
}
IOS_COMMANDS = {
    "show version", "show running-config", "show vlan brief", "show ip interface brief",
    "show ip route", "show interfaces status",
}
ROUTER_COMMANDS = {
    "/export terse", "/system resource print", "/ip address print terse", "/ip route print terse",
    "/interface print terse",
}


def tasks_with_target(tasks, target, no_log=False):
    for task in tasks:
        target_for_task = task.get("delegate_to", target)
        hidden = task.get("no_log", no_log)
        if "block" in task:
            assert task.keys() <= TASK_DIRECTIVES
            yield from tasks_with_target(task["block"], target_for_task, hidden)
        else:
            yield task, target_for_task, hidden


def test_collection_is_read_only_on_devices() -> None:
    for play in yaml.safe_load(PLAYBOOK.read_text(encoding="utf-8")):
        assert not play["gather_facts"]
        for task, target, hidden in tasks_with_target(play.get("pre_tasks", []) + play["tasks"], play["hosts"]):
            actions = task.keys() - TASK_DIRECTIVES
            assert len(actions) == 1 and actions <= MODULES
            module = actions.pop()
            if module in {"ansible.builtin.copy", "ansible.builtin.file"}:
                assert target == "localhost"
            if module in {"ansible.builtin.copy", "ansible.builtin.file", "ansible.builtin.setup",
                          "ansible.builtin.service_facts"}:
                assert hidden
            if module == "ansible.builtin.command":
                if target != "localhost":
                    assert task[module] == "ss -tuln"
                assert hidden
            if module in {"cisco.ios.ios_command", "community.routeros.command"}:
                assert task[module]["commands"] == "{{ files.values() | list }}"
                assert hidden
                assert play["vars"]["files"] == "{{ ios_files if 'ios' in group_names else routeros_files }}"
                assert set(play["vars"]["ios_files"].values()) <= IOS_COMMANDS
                assert set(play["vars"]["routeros_files"].values()) <= ROUTER_COMMANDS


def test_collection_uses_one_utc_date() -> None:
    source = PLAYBOOK.read_text(encoding="utf-8")
    assert len(re.findall(r"\bnow\(", source)) == 1
    initial, *_ = yaml.safe_load(source)
    day, guard, *_ = initial["tasks"]
    assert day["ansible.builtin.set_fact"]["homelab_day"] == "{{ now(utc=true, fmt='%Y-%m-%d') }}"
    assert "homelab_day" in guard["ansible.builtin.command"]["argv"]
