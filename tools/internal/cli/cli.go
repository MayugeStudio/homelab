package cli

import (
	"fmt"
	"io"
	"strings"
)

type Option struct {
	Name  string
	Value string
	Help  string
}

type Command struct {
	Name, Description, Positional, Argument string
	Options                                 []Option
	Exclusive                               []string
}

type Arguments struct {
	Flags  map[string]bool
	Values map[string]string
	Paths  []string
}

func (c Command) usage() string {
	usage := "usage: " + c.Name + ".py [-h]"
	if len(c.Exclusive) > 0 {
		usage += " [" + strings.Join(c.Exclusive, " | ") + "]"
	}
	for _, option := range c.Options {
		if strings.Contains(" "+strings.Join(c.Exclusive, " ")+" ", " "+option.Name+" ") {
			continue
		}
		value := ""
		if option.Value != "" {
			value = " " + option.Value
		}
		usage += " [" + option.Name + value + "]"
	}
	if c.Argument != "" {
		usage += " {" + c.Argument + "}"
	}
	if c.Positional != "" {
		usage += " [" + c.Positional + " ...]"
	}
	return usage
}

func (c Command) Error(stderr io.Writer, message string) int {
	fmt.Fprintln(stderr, c.usage())
	fmt.Fprintf(stderr, "%s.py: error: %s\n", c.Name, message)
	return 2
}

func (c Command) Parse(args []string, stdout, stderr io.Writer) (Arguments, int) {
	result := Arguments{Flags: make(map[string]bool), Values: make(map[string]string)}
	var unknown []string
	positionalOnly := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case !positionalOnly && arg == "--":
			positionalOnly = true
		case !positionalOnly && (arg == "-h" || arg == "--help"):
			fmt.Fprintf(stdout, "%s\n\n%s\n", c.usage(), c.Description)
			if c.Argument != "" || c.Positional != "" {
				fmt.Fprintf(stdout, "\npositional arguments:\n  %s\n", strings.TrimSpace(strings.Join([]string{c.Argument, c.Positional}, " ")))
			}
			fmt.Fprintln(stdout, "\noptions:\n  -h, --help           show this help message and exit")
			for _, option := range c.Options {
				label := option.Name
				if option.Value != "" {
					label += " " + option.Value
				}
				fmt.Fprintf(stdout, "  %-20s %s\n", label, option.Help)
			}
			return result, 0
		case !positionalOnly && len(arg) > 1 && arg[0] == '-':
			name, value, equals := strings.Cut(arg, "=")
			var matches []Option
			for _, option := range c.Options {
				if strings.HasPrefix(name, "--") && len(name) > 2 && strings.HasPrefix(option.Name, name) {
					matches = append(matches, option)
				}
			}
			if len(matches) != 1 {
				unknown = append(unknown, arg)
				continue
			}
			option := matches[0]
			for _, other := range c.Exclusive {
				if other != option.Name && result.Flags[other] {
					for _, exclusive := range c.Exclusive {
						if exclusive == option.Name {
							return result, c.Error(stderr, "argument "+option.Name+": not allowed with argument "+other)
						}
					}
				}
			}
			if option.Value == "" && equals {
				return result, c.Error(stderr, fmt.Sprintf("argument %s: ignored explicit argument '%s'", option.Name, value))
			}
			result.Flags[option.Name] = true
			if option.Value != "" {
				if !equals {
					if i+1 == len(args) || strings.HasPrefix(args[i+1], "-") {
						return result, c.Error(stderr, "argument "+option.Name+": expected one argument")
					}
					i++
					value = args[i]
				}
				result.Values[option.Name] = value
			}
		default:
			if c.Positional != "" || (c.Argument != "" && len(result.Paths) == 0) {
				result.Paths = append(result.Paths, arg)
			} else {
				unknown = append(unknown, arg)
			}
		}
	}
	if c.Argument != "" {
		if len(result.Paths) == 0 {
			return result, c.Error(stderr, "the following arguments are required: command")
		}
		if result.Paths[0] != c.Argument {
			return result, c.Error(stderr, fmt.Sprintf("argument command: invalid choice: '%s' (choose from '%s')", result.Paths[0], c.Argument))
		}
	}
	if len(unknown) > 0 {
		return result, c.Error(stderr, "unrecognized arguments: "+strings.Join(unknown, " "))
	}
	return result, -1
}
