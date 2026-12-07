package labdata

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"go.yaml.in/yaml/v3"
)

type Object = map[string]any

type Data struct {
	Devices, Networks, Addresses []Object
	InternetGateway              string
}

func objects(value any) []Object {
	var items []Object
	for _, item := range value.([]any) {
		items = append(items, item.(Object))
	}
	return items
}

var (
	yamlLine      = regexp.MustCompile("(?:^| )line ([0-9]+):")
	yaml11Integer = regexp.MustCompile(`^[-+]?(?:0b[01_]+|0[0-7_]+|0x[0-9a-fA-F_]+|0|[1-9][0-9_]*)$`)
	yaml11Float   = regexp.MustCompile(`^(?:[-+]?[0-9][0-9_]*\.[0-9_]*(?:[eE][-+][0-9]+)?|\.[0-9_]+(?:[eE][-+][0-9]+)?|[-+]?\.(?:inf|Inf|INF)|\.(?:nan|NaN|NAN))$`)
	// YAML 1.1 では、1:30 や 1:30.5 のような値が 60 進数の数になる。
	yaml11Base60 = regexp.MustCompile(`^(?:[-+]?[1-9][0-9_]*(?::[0-5]?[0-9])+|[-+]?[0-9][0-9_]*(?::[0-5]?[0-9])+\.[0-9_]*)$`)
)

func ReadYAML(root, relative string) (any, *yaml.Node, error) {
	content, err := os.ReadFile(filepath.Join(root, relative))
	if err != nil || !utf8.Valid(content) {
		return nil, nil, fmt.Errorf("%s: UTF-8 の YAML を読み込めません", relative)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var node yaml.Node
	err = decoder.Decode(&node)
	if err == io.EOF {
		return nil, &node, nil
	}
	if err == nil {
		var extra yaml.Node
		err = decoder.Decode(&extra)
		if err == nil {
			return nil, nil, fmt.Errorf("%s: YAML の形式が正しくありません (%d 行目)", relative, extra.Line)
		}
		if err == io.EOF {
			err = nil
		}
	}
	if err != nil {
		line := "1"
		if matches := yamlLine.FindStringSubmatch(err.Error()); matches != nil {
			line = matches[1]
		}
		return nil, nil, fmt.Errorf("%s: YAML の形式が正しくありません (%s 行目)", relative, line)
	}
	if err := resolveYAML11(&node); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", relative, err)
	}
	if err := checkKeys(&node); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", relative, err)
	}
	var value any
	if err := node.Decode(&value); err != nil {
		return nil, nil, fmt.Errorf("%s: YAML の形式が正しくありません", relative)
	}
	return value, &node, nil
}

func resolveYAML11(node *yaml.Node) error {
	// 以前の読み込みと同じ型になるよう、引用符とタグのない値を補正する。
	if node.Kind == yaml.ScalarNode && node.Style == 0 {
		// 60 進数の数として読むと、書いた人の意図と違いやすい。数か文字列かを書き分けてもらう。
		if yaml11Base60.MatchString(node.Value) {
			return fmt.Errorf("%d 行目の %s は 60 進数の数とも読めます。文字列なら引用符で囲み、数なら 10 進数で書いてください", node.Line, node.Value)
		}
		switch node.Tag {
		case "!!str":
			switch node.Value {
			case "yes", "Yes", "YES", "on", "On", "ON":
				node.Tag, node.Value = "!!bool", "true"
			case "no", "No", "NO", "off", "Off", "OFF":
				node.Tag, node.Value = "!!bool", "false"
			}
		case "!!int", "!!float":
			if !yaml11Integer.MatchString(node.Value) && !yaml11Float.MatchString(node.Value) {
				node.Tag = "!!str"
			}
		}
	}
	for _, child := range node.Content {
		if err := resolveYAML11(child); err != nil {
			return err
		}
	}
	return nil
}

func checkKeys(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		seen := make(map[any]bool)
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			var value any
			if key.Decode(&value) != nil {
				return errors.New("UTF-8 の YAML を読み込めません")
			}
			switch value := value.(type) {
			case nil, string, bool, int, int64, uint64, float64:
				if seen[value] {
					return fmt.Errorf("%d 行目のキーが重複しています", key.Line)
				}
				seen[value] = true
			default:
				if key.Kind != yaml.ScalarNode {
					return fmt.Errorf("YAML の形式が正しくありません (%d 行目)", key.Line)
				}
			}
		}
	}
	for _, child := range node.Content {
		if err := checkKeys(child); err != nil {
			return err
		}
	}
	return nil
}

var schemaMessages = map[string]string{
	"additionalProperties": "定義されていない項目があります",
	"enum":                 "許可された値を指定してください",
	"maximum":              "上限を超えています",
	"minimum":              "下限を下回っています",
	"minItems":             "項目が足りません",
	"minLength":            "空の文字列は指定できません",
	"pattern":              "指定の形式と一致しません",
	"required":             "必須項目がありません",
	"type":                 "値の型が正しくありません",
}

func ValidateSchema(root, relative, name string, value any) []string {
	path := filepath.Join(root, "data/schema", name+".json")
	content, err := os.ReadFile(path)
	if err != nil {
		return []string{relative + ": スキーマを読み込めません"}
	}
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(content))
	if err != nil {
		return []string{relative + ": スキーマを読み込めません"}
	}
	const url = "https://example.com/schema.json"
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	if err := compiler.AddResource(url, document); err != nil {
		return []string{relative + ": スキーマを読み込めません"}
	}
	schema, err := compiler.Compile(url)
	if err != nil {
		return []string{relative + ": スキーマを読み込めません"}
	}
	var messages []string
	if err := schema.Validate(value); err != nil {
		var validation *jsonschema.ValidationError
		if errors.As(err, &validation) {
			var order yaml.Node
			if yaml.Unmarshal(content, &order) != nil {
				return []string{relative + ": スキーマを読み込めません"}
			}
			messages = schemaErrors(relative, validation, order.Content[0], value)
		} else {
			messages = []string{relative + ": スキーマと一致しません"}
		}
	}
	return messages
}

func schemaErrors(relative string, err *jsonschema.ValidationError, schema *yaml.Node, value any) []string {
	type location struct{ field, keyword string }
	pending := make(map[location][]string)
	var collect func(*jsonschema.ValidationError)
	collect = func(err *jsonschema.ValidationError) {
		switch err.ErrorKind.(type) {
		case *kind.Schema, *kind.Group, *kind.Reference:
			for _, child := range err.Causes {
				collect(child)
			}
			return
		}
		keyword := ""
		if path := err.ErrorKind.KeywordPath(); len(path) > 0 {
			keyword = path[len(path)-1]
		}
		detail := schemaMessages[keyword]
		if detail == "" {
			detail = "スキーマと一致しません"
		}
		repeat := 1
		if missing, ok := err.ErrorKind.(*kind.Required); ok {
			detail += " (" + strings.Join(missing.Missing, ", ") + ")"
			repeat = len(missing.Missing)
		}
		field := strings.Join(err.InstanceLocation, ".")
		key := location{field, keyword}
		if field == "" {
			field = "(ルート)"
		}
		for range repeat {
			pending[key] = append(pending[key], fmt.Sprintf("%s: %s: %s", relative, field, detail))
		}
	}
	collect(err)
	var messages []string
	walkSchema(schema, schema, value, nil, func(path []string, keyword string) {
		key := location{strings.Join(path, "."), keyword}
		messages = append(messages, pending[key]...)
		delete(pending, key)
	})
	var rest []string
	for _, remaining := range pending {
		rest = append(rest, remaining...)
	}
	slices.Sort(rest)
	return append(messages, rest...)
}

func yamlField(node *yaml.Node, key string) *yaml.Node {
	if node != nil {
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				return node.Content[i+1]
			}
		}
	}
	return nil
}

// 検査順を元の JSON Schema の項目順に揃える。
func walkSchema(root, schema *yaml.Node, value any, path []string, visit func([]string, string)) {
	if schema == nil || schema.Kind != yaml.MappingNode {
		return
	}
	object, _ := value.(Object)
	for i := 0; i < len(schema.Content) && i+1 < len(schema.Content); i += 2 {
		keyword, rule := schema.Content[i].Value, schema.Content[i+1]
		visit(path, keyword)
		switch keyword {
		case "$ref":
			if ref, ok := strings.CutPrefix(rule.Value, "#/"); ok {
				target := root
				for _, key := range strings.Split(ref, "/") {
					target = yamlField(target, key)
				}
				walkSchema(root, target, value, path, visit)
			}
		case "properties":
			for j := 0; j+1 < len(rule.Content); j += 2 {
				key := rule.Content[j].Value
				if child, ok := object[key]; ok {
					walkSchema(root, rule.Content[j+1], child, append(path, key), visit)
				}
			}
		case "additionalProperties":
			if rule.Kind == yaml.MappingNode {
				var keys []string
				for key := range object {
					if yamlField(yamlField(schema, "properties"), key) == nil {
						keys = append(keys, key)
					}
				}
				slices.Sort(keys)
				for _, key := range keys {
					walkSchema(root, rule, object[key], append(path, key), visit)
				}
			}
		case "items":
			if items, ok := value.([]any); ok {
				for j, item := range items {
					walkSchema(root, rule, item, append(path, strconv.Itoa(j)), visit)
				}
			}
		}
	}
}

func Load(root string) (Data, error) {
	var result Data
	var inventory *yaml.Node
	var inventoryValue Object
	var messages []string
	for _, source := range []struct{ name, path string }{
		{"hardware", "data/hardware.yml"}, {"network", "data/network.yml"}, {"inventory", "inventory/hosts.yml"},
	} {
		value, node, err := ReadYAML(root, source.path)
		if err != nil {
			messages = append(messages, err.Error())
			continue
		}
		if problems := ValidateSchema(root, source.path, source.name, value); len(problems) != 0 {
			messages = append(messages, problems...)
			continue
		}
		data := value.(Object)
		switch source.name {
		case "hardware":
			result.Devices = objects(data["devices"])
		case "network":
			result.Networks = objects(data["networks"])
			result.Addresses = objects(data["addresses"])
			result.InternetGateway, _ = data["internet_gateway"].(string)
		case "inventory":
			inventory = node
			inventoryValue = data
		}
	}
	if len(messages) == 0 {
		messages = semanticErrors(result, inventory, inventoryValue)
	}
	if len(messages) != 0 {
		return Data{}, errors.New(strings.Join(messages, "\n"))
	}
	return result, nil
}

func semanticErrors(data Data, inventory *yaml.Node, inventoryValue Object) []string {
	var messages []string
	add := func(label, message string) { messages = append(messages, label+message) }
	devices := make(map[string]bool)
	networks := make(map[string]netip.Prefix)
	for _, device := range data.Devices {
		id := device["id"].(string)
		if devices[id] {
			add("hardware.yml: ", "機器 ID が重複しています ("+id+")")
		}
		devices[id] = true
	}
	if data.InternetGateway != "" && !devices[data.InternetGateway] {
		add("network.yml: ", "internet_gateway が機器一覧にありません")
	}
	for _, network := range data.Networks {
		id := network["id"].(string)
		label := "network.yml: ネットワーク " + id
		if _, exists := networks[id]; exists {
			add(label, " の ID が重複しています")
		}
		cidr := ipv4Network(network["cidr"].(string))
		if !cidr.IsValid() {
			add(label, " の CIDR は IPv4 のネットワークを指定してください")
		}
		networks[id] = cidr
		if value, ok := network["gateway"].(string); ok && value != "unknown" {
			ip := ipv4(value)
			switch {
			case !ip.IsValid():
				add(label, " のゲートウェイが IPv4 アドレスではありません")
			case cidr.IsValid() && !cidr.Contains(ip):
				add(label, " のゲートウェイが CIDR の範囲外です")
			}
		}
		if server, ok := network["dhcp_server"].(string); ok && server != "unknown" && !devices[server] {
			add(label, " の DHCP サーバーが機器一覧にありません")
		}
	}
	addresses := make(map[[2]string]bool)
	fixed := make(map[netip.Addr]bool)
	for i, address := range data.Addresses {
		device := address["device"].(string)
		network := address["network"].(string)
		value := address["ip"].(string)
		label := fmt.Sprintf("network.yml: addresses の %d 件目", i+1)
		if !devices[device] {
			add(label, " の機器が存在しません")
		}
		cidr, exists := networks[network]
		if !exists {
			add(label, " のネットワークが存在しません")
		}
		if value == "dhcp" || value == "unknown" {
			continue
		}
		ip := ipv4(value)
		if !ip.IsValid() {
			add(label, " の ip は dhcp、unknown、または IPv4 アドレスを指定してください")
			continue
		}
		if cidr.IsValid() && !cidr.Contains(ip) {
			add(label, " の IP アドレスが CIDR の範囲外です")
		}
		if fixed[ip] {
			add(label, " の固定 IP が重複しています")
		}
		fixed[ip] = true
		addresses[[2]string{device, value}] = true
	}
	for key, node := range mappingEntries(inventory.Content[0], inventoryValue) {
		walkHosts(node, inventoryValue[key].(Object), func(host string, variables Object) {
			label := "hosts.yml: " + host
			if !devices[host] {
				add(label, " が機器一覧にありません")
			}
			if !addresses[[2]string{host, variables["ansible_host"].(string)}] {
				add(label, " の ansible_host が固定 IP と一致しません")
			}
		})
	}
	return messages
}

func mappingEntries(node *yaml.Node, values Object) func(func(string, *yaml.Node) bool) {
	return func(yield func(string, *yaml.Node) bool) {
		if node != nil && node.Kind == yaml.AliasNode {
			node = node.Alias
		}
		seen := make(map[string]bool)
		if node != nil {
			for i := 0; i+1 < len(node.Content); i += 2 {
				key := node.Content[i].Value
				if _, exists := values[key]; exists {
					if !yield(key, node.Content[i+1]) {
						return
					}
					seen[key] = true
				}
			}
		}
		var remaining []string
		for key := range values {
			if !seen[key] {
				remaining = append(remaining, key)
			}
		}
		slices.Sort(remaining)
		for _, key := range remaining {
			if !yield(key, nil) {
				return
			}
		}
	}
}

func walkHosts(node *yaml.Node, group Object, visit func(string, Object)) {
	fields := make(map[string]*yaml.Node)
	for key, child := range mappingEntries(node, group) {
		fields[key] = child
	}
	if hosts, ok := group["hosts"].(Object); ok {
		for name := range mappingEntries(fields["hosts"], hosts) {
			visit(name, hosts[name].(Object))
		}
	}
	if children, ok := group["children"].(Object); ok {
		for key, child := range mappingEntries(fields["children"], children) {
			walkHosts(child, children[key].(Object), visit)
		}
	}
}

func ipv4(value string) netip.Addr {
	ip, err := netip.ParseAddr(value)
	if err != nil || !ip.Is4() {
		return netip.Addr{}
	}
	return ip
}

func ipv4Network(value string) netip.Prefix {
	address, mask, ok := strings.Cut(value, "/")
	ip := ipv4(address)
	if !ok || !ip.IsValid() {
		return netip.Prefix{}
	}
	bits, err := strconv.Atoi(mask)
	if err != nil || mask == "" || strings.Trim(mask, "0123456789") != "" {
		// IPv4Network はドット区切りのネットマスクとワイルドカードも受け付ける。
		dotted := ipv4(mask)
		if !dotted.IsValid() {
			return netip.Prefix{}
		}
		raw := dotted.As4()
		var total int
		bits, total = net.IPMask(raw[:]).Size()
		if total == 0 && raw[0] == 0 {
			for i := range raw {
				raw[i] = ^raw[i]
			}
			bits, total = net.IPMask(raw[:]).Size()
		}
		if total == 0 {
			return netip.Prefix{}
		}
	}
	prefix := netip.PrefixFrom(ip, bits)
	if prefix != prefix.Masked() {
		return netip.Prefix{}
	}
	return prefix
}
