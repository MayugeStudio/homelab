package labdata

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
	"homelab/tools/internal/repo"
)

const playbook = "ansible/playbooks/collect_state.yml"

func plays(t *testing.T) ([]Object, string) {
	t.Helper()
	source, err := os.ReadFile(filepath.Join(repo.Root(), playbook))
	if err != nil {
		t.Fatal(err)
	}
	var plays []Object
	if err := yaml.Unmarshal(source, &plays); err != nil {
		t.Fatal(err)
	}
	return plays, string(source)
}

func TestCollectionIsReadOnly(t *testing.T) {
	modules := []string{"ansible.builtin.assert", "ansible.builtin.command", "ansible.builtin.copy", "ansible.builtin.file",
		"ansible.builtin.service_facts", "ansible.builtin.set_fact", "ansible.builtin.setup", "ansible.builtin.stat",
		"cisco.ios.ios_command", "community.routeros.command"}
	directives := []string{"name", "vars", "block", "delegate_to", "loop", "become", "register", "changed_when", "failed_when", "check_mode", "no_log", "when"}
	allowed := map[string][]string{
		"ios_files":      {"show version", "show running-config", "show vlan brief", "show ip interface brief", "show ip route", "show interfaces status"},
		"routeros_files": {"/export terse", "/system resource print", "/ip address print terse", "/ip route print terse", "/interface print terse"},
	}
	all, _ := plays(t)
	for _, play := range all {
		if play["gather_facts"] != false {
			t.Errorf("gather_facts: %v", play["gather_facts"])
		}
		var check func([]any, any, bool)
		check = func(tasks []any, target any, hidden bool) {
			for _, entry := range tasks {
				task := entry.(Object)
				actualTarget := target
				if value, ok := task["delegate_to"]; ok {
					actualTarget = value
				}
				actualHidden := hidden
				if value, ok := task["no_log"]; ok {
					actualHidden = value == true
				}
				var actions []string
				for key := range task {
					if !slices.Contains(directives, key) {
						actions = append(actions, key)
					}
				}
				if block, ok := task["block"].([]any); ok {
					if len(actions) != 0 {
						t.Fatalf("block 内の項目: %v", actions)
					}
					check(block, actualTarget, actualHidden)
					continue
				}
				if len(actions) != 1 || !slices.Contains(modules, actions[0]) {
					t.Fatalf("操作: %v", actions)
				}
				module := actions[0]
				switch module {
				case "ansible.builtin.copy", "ansible.builtin.file":
					if actualTarget != "localhost" {
						t.Errorf("%s: 対象が localhost ではありません", module)
					}
					fallthrough
				case "ansible.builtin.setup", "ansible.builtin.service_facts":
					if !actualHidden {
						t.Errorf("%s: no_log が無効です", module)
					}
				case "ansible.builtin.command":
					if actualTarget != "localhost" && task[module] != "ss -tuln" {
						t.Error("機器上のコマンドが変わりました")
					}
					if !actualHidden {
						t.Errorf("%s: no_log が無効です", module)
					}
				case "cisco.ios.ios_command", "community.routeros.command":
					if !actualHidden || task[module].(Object)["commands"] != "{{ files.values() | list }}" {
						t.Errorf("%s: コマンドの指定が変わりました", module)
					}
					variables := play["vars"].(Object)
					if variables["files"] != "{{ ios_files if 'ios' in group_names else routeros_files }}" {
						t.Error("files の選択が変わりました")
					}
					for name, commands := range allowed {
						for _, command := range variables[name].(Object) {
							if !slices.Contains(commands, command.(string)) {
								t.Errorf("%s: 読み取り専用コマンドの一覧にありません", name)
							}
						}
					}
				}
			}
		}
		if pre, ok := play["pre_tasks"].([]any); ok {
			check(pre, play["hosts"], false)
		}
		check(play["tasks"].([]any), play["hosts"], false)
	}
}

func TestCollectionUsesOneUTCDate(t *testing.T) {
	all, source := plays(t)
	if count := len(regexp.MustCompile("\\bnow\\(").FindAllString(source, -1)); count != 1 {
		t.Fatalf("now の呼び出しが %d 件あります", count)
	}
	tasks := all[0]["tasks"].([]any)
	day, guard := tasks[0].(Object), tasks[1].(Object)
	if day["ansible.builtin.set_fact"].(Object)["homelab_day"] != "{{ now(utc=true, fmt='%Y-%m-%d') }}" {
		t.Error("UTC の収集日の指定が変わりました")
	}
	if !strings.Contains(guard["ansible.builtin.command"].(Object)["argv"].(string), "homelab_day") {
		t.Error("確認処理に収集日が渡っていません")
	}
}
