package cli

import (
	"fmt"
	"strings"
)

func runCompletion(app *App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: greenkeeper completion <bash|zsh|fish>")
	}

	switch args[0] {
	case "bash":
		app.Printf("%s", bashCompletion())
	case "zsh":
		app.Printf("%s", zshCompletion())
	case "fish":
		app.Printf("%s", fishCompletion())
	default:
		return fmt.Errorf("unsupported shell: %s (expected bash, zsh, or fish)", args[0])
	}
	return nil
}

func commandNames() []string {
	names := make([]string, len(commands))
	for i, c := range commands {
		names[i] = c.name
	}
	return names
}

func bashCompletion() string {
	cmds := strings.Join(commandNames(), " ")
	return fmt.Sprintf(`_greenkeeper() {
    local cur prev commands
    COMPREPLY=()
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    commands="%s completion"

    case "$prev" in
        greenkeeper)
            COMPREPLY=($(compgen -W "$commands" -- "$cur"))
            return 0
            ;;
        daemon)
            COMPREPLY=($(compgen -W "start stop status" -- "$cur"))
            return 0
            ;;
        repo)
            COMPREPLY=($(compgen -W "add remove list" -- "$cur"))
            return 0
            ;;
        config)
            COMPREPLY=($(compgen -W "show edit set" -- "$cur"))
            return 0
            ;;
        completion)
            COMPREPLY=($(compgen -W "bash zsh fish" -- "$cur"))
            return 0
            ;;
    esac
}
complete -F _greenkeeper greenkeeper
`, cmds)
}

func zshCompletion() string {
	var b strings.Builder
	b.WriteString("#compdef greenkeeper\n\n")
	b.WriteString("_greenkeeper() {\n")
	b.WriteString("  local -a commands\n")
	b.WriteString("  commands=(\n")
	for _, c := range commands {
		fmt.Fprintf(&b, "    '%s:%s'\n", c.name, c.summary)
	}
	b.WriteString("    'completion:Generate shell completions'\n")
	b.WriteString("  )\n\n")
	b.WriteString("  _arguments -C \\\n")
	b.WriteString("    '--config[Config file path]:file:_files' \\\n")
	b.WriteString("    '--data-dir[Data directory]:dir:_directories' \\\n")
	b.WriteString("    '--no-color[Disable colors]' \\\n")
	b.WriteString("    '--json[JSON output]' \\\n")
	b.WriteString("    '1:command:->cmds' \\\n")
	b.WriteString("    '*::arg:->args'\n\n")
	b.WriteString("  case $state in\n")
	b.WriteString("    cmds)\n")
	b.WriteString("      _describe 'command' commands\n")
	b.WriteString("      ;;\n")
	b.WriteString("    args)\n")
	b.WriteString("      case $words[1] in\n")
	b.WriteString("        daemon)\n")
	b.WriteString("          _values 'subcommand' start stop status\n")
	b.WriteString("          ;;\n")
	b.WriteString("        repo)\n")
	b.WriteString("          _values 'subcommand' add remove list\n")
	b.WriteString("          ;;\n")
	b.WriteString("        config)\n")
	b.WriteString("          _values 'subcommand' show edit set\n")
	b.WriteString("          ;;\n")
	b.WriteString("        completion)\n")
	b.WriteString("          _values 'shell' bash zsh fish\n")
	b.WriteString("          ;;\n")
	b.WriteString("      esac\n")
	b.WriteString("      ;;\n")
	b.WriteString("  esac\n")
	b.WriteString("}\n\n")
	b.WriteString("_greenkeeper\n")
	return b.String()
}

func fishCompletion() string {
	var b strings.Builder
	b.WriteString("# Fish completions for greenkeeper\n\n")
	b.WriteString("set -l commands")
	for _, c := range commands {
		fmt.Fprintf(&b, " %s", c.name)
	}
	b.WriteString(" completion\n\n")
	b.WriteString("complete -c greenkeeper -f\n")
	b.WriteString("complete -c greenkeeper -n '__fish_use_subcommand' -l config -d 'Config file path' -rF\n")
	b.WriteString("complete -c greenkeeper -n '__fish_use_subcommand' -l data-dir -d 'Data directory' -rF\n")
	b.WriteString("complete -c greenkeeper -n '__fish_use_subcommand' -l no-color -d 'Disable colors'\n")
	b.WriteString("complete -c greenkeeper -n '__fish_use_subcommand' -l json -d 'JSON output'\n\n")

	for _, c := range commands {
		fmt.Fprintf(&b, "complete -c greenkeeper -n '__fish_use_subcommand' -a %s -d '%s'\n", c.name, c.summary)
	}
	b.WriteString("complete -c greenkeeper -n '__fish_use_subcommand' -a completion -d 'Generate shell completions'\n\n")

	b.WriteString("complete -c greenkeeper -n '__fish_seen_subcommand_from daemon' -a 'start stop status'\n")
	b.WriteString("complete -c greenkeeper -n '__fish_seen_subcommand_from repo' -a 'add remove list'\n")
	b.WriteString("complete -c greenkeeper -n '__fish_seen_subcommand_from config' -a 'show edit set'\n")
	b.WriteString("complete -c greenkeeper -n '__fish_seen_subcommand_from completion' -a 'bash zsh fish'\n")
	return b.String()
}
