package analytics

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// ExtractedShellCmd represents one normalized command extracted from a shell AST.
type ExtractedShellCmd struct {
	Command     string
	BaseCommand string
	IsGlue      bool
}

// ShellParseResult holds all commands extracted from one shell tool invocation.
type ShellParseResult struct {
	Commands     []ExtractedShellCmd
	UsedFallback bool
}

var shellToolNames = map[string]bool{
	"bash":            true,
	"exec_command":    true,
	"shell":           true,
	"run_command":     true,
	"execute_command": true,
	"terminal":        true,
	"sh":              true,
}

// IsShellToolName reports whether a tool name represents a shell execution tool.
func IsShellToolName(name string) bool {
	return shellToolNames[strings.ToLower(strings.TrimSpace(name))]
}

// ExtractShellCommand extracts the shell script/command string from a tool_use block's input.
func ExtractShellCommand(toolInput any, toolInputRaw string) string {
	if s := extractCommandFromAny(toolInput); s != "" {
		return s
	}
	raw := strings.TrimSpace(toolInputRaw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "{") {
		var m map[string]any
		if err := json.Unmarshal([]byte(raw), &m); err == nil {
			return extractCommandFromMap(m)
		}
		return ""
	}
	return raw
}

func extractCommandFromAny(v any) string {
	switch x := v.(type) {
	case map[string]any:
		return extractCommandFromMap(x)
	case string:
		return strings.TrimSpace(x)
	default:
		return ""
	}
}

func extractCommandFromMap(m map[string]any) string {
	for _, key := range []string{"command", "cmd", "CommandLine", "script", "command_line"} {
		if val, ok := m[key]; ok {
			if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}

const maxShellRecurseDepth = 5

// ParseShellCommands parses a shell script using mvdan.cc/sh/v3/syntax and extracts
// every real command invocation after unwrapping env assignments and transparent wrappers.
func ParseShellCommands(script string) ShellParseResult {
	var res ShellParseResult
	trimmed := strings.TrimSpace(script)
	if trimmed == "" {
		return res
	}
	parseShellInto(trimmed, 0, &res)
	return res
}

func parseShellInto(script string, depth int, res *ShellParseResult) {
	if depth > maxShellRecurseDepth {
		return
	}
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(script), "")
	if err != nil {
		// Graceful fallback 1: POSIX variant.
		file, err = syntax.NewParser(syntax.Variant(syntax.LangPOSIX)).Parse(strings.NewReader(script), "")
	}
	if err == nil && file != nil {
		walkShellAST(file, depth, res)
		return
	}

	// Graceful fallback 2: line-by-line AST parse for truncated / malformed scripts,
	// skipping heredoc bodies so embedded text is never mistaken for commands.
	res.UsedFallback = true
	lines := strings.Split(script, "\n")
	var heredocDelim string
	for _, line := range lines {
		if heredocDelim != "" {
			if strings.TrimSpace(line) == heredocDelim {
				heredocDelim = ""
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if delim := detectHeredocDelim(trimmed); delim != "" {
			heredocDelim = delim
		}
		lineFile, lerr := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(trimmed), "")
		if lerr != nil {
			lineFile, lerr = syntax.NewParser(syntax.Variant(syntax.LangPOSIX)).Parse(strings.NewReader(trimmed), "")
		}
		if lerr == nil && lineFile != nil {
			walkShellAST(lineFile, depth, res)
		}
	}
}

var heredocDelimRe = regexp.MustCompile(`<<-?\s*['"]?([A-Za-z_][A-Za-z0-9_-]*)['"]?`)

func detectHeredocDelim(line string) string {
	// Ignore <<< here-strings.
	if strings.Contains(line, "<<<") {
		return ""
	}
	m := heredocDelimRe.FindStringSubmatch(line)
	if len(m) == 2 {
		return m[1]
	}
	return ""
}

type wordToken struct {
	val      string
	isStatic bool
	// trailingStatic holds a static path suffix after the last '/' when the word
	// has a dynamic prefix, e.g. "$VENV/bin/python3" -> "python3".
	trailingStatic string
}

func walkShellAST(file *syntax.File, depth int, res *ShellParseResult) {
	syntax.Walk(file, func(node syntax.Node) bool {
		call, ok := node.(*syntax.CallExpr)
		if !ok {
			return true
		}
		if len(call.Args) == 0 {
			// Pure assignment like FOO=$(cmd); keep walking into Assigns.
			return true
		}
		tokens := make([]wordToken, 0, len(call.Args))
		for _, w := range call.Args {
			tokens = append(tokens, extractWordToken(w))
		}
		extractFromTokens(tokens, depth, res)
		// Always return true so syntax.Walk descends into $(...), <(...), etc. in Args/Assigns.
		return true
	})
}

func extractWordToken(w *syntax.Word) wordToken {
	if w == nil || len(w.Parts) == 0 {
		return wordToken{}
	}
	var sb strings.Builder
	isStatic := true
	var lastLit strings.Builder
	for _, part := range w.Parts {
		s, st := extractWordPart(part)
		sb.WriteString(s)
		if !st {
			isStatic = false
			lastLit.Reset()
		} else {
			lastLit.WriteString(s)
		}
	}
	val := sb.String()
	trailing := ""
	if !isStatic {
		lit := lastLit.String()
		if idx := strings.LastIndex(lit, "/"); idx >= 0 && idx+1 < len(lit) {
			trailing = lit[idx+1:]
		}
	}
	return wordToken{
		val:            val,
		isStatic:       isStatic,
		trailingStatic: trailing,
	}
}

func extractWordPart(part syntax.WordPart) (string, bool) {
	switch p := part.(type) {
	case *syntax.Lit:
		return p.Value, true
	case *syntax.SglQuoted:
		return p.Value, true
	case *syntax.DblQuoted:
		var sb strings.Builder
		isStatic := true
		for _, inner := range p.Parts {
			s, st := extractWordPart(inner)
			sb.WriteString(s)
			if !st {
				isStatic = false
			}
		}
		return sb.String(), isStatic
	default:
		return "", false
	}
}

var envAssignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

func isInlineEnvAssign(tok wordToken) bool {
	return envAssignRe.MatchString(tok.val)
}

func normalizeCommandBase(tok wordToken) string {
	raw := ""
	if tok.isStatic {
		raw = strings.TrimSpace(tok.val)
	} else if tok.trailingStatic != "" {
		raw = strings.TrimSpace(tok.trailingStatic)
	} else {
		return ""
	}
	if raw == "" || strings.HasPrefix(raw, "-") {
		return ""
	}
	// Keep "." (shell source builtin) intact before path.Base.
	if raw == "." {
		return "."
	}
	if strings.Contains(raw, "/") {
		base := path.Base(raw)
		if base == "" || base == "." || base == ".." || base == "/" {
			return ""
		}
		return base
	}
	return raw
}

func extractFromTokens(tokens []wordToken, depth int, res *ShellParseResult) {
	for len(tokens) > 0 {
		// Strip leading inline KEY=VAL tokens.
		for len(tokens) > 0 && isInlineEnvAssign(tokens[0]) {
			tokens = tokens[1:]
		}
		if len(tokens) == 0 {
			return
		}

		base := normalizeCommandBase(tokens[0])
		if base == "" {
			return
		}

		// Check transparent wrappers.
		switch base {
		case "timeout", "gtimeout":
			next := unwrapTimeout(tokens[1:])
			if len(next) == 0 {
				return
			}
			tokens = next
			continue

		case "env":
			next, splitScript := unwrapEnv(tokens[1:])
			if splitScript != "" && depth < maxShellRecurseDepth {
				parseShellInto(splitScript, depth+1, res)
				return
			}
			if len(next) == 0 {
				return
			}
			tokens = next
			continue

		case "sudo":
			next := unwrapSudo(tokens[1:])
			if len(next) == 0 {
				return
			}
			tokens = next
			continue

		case "stdbuf":
			next := unwrapStdbuf(tokens[1:])
			if len(next) == 0 {
				return
			}
			tokens = next
			continue

		case "nice":
			next := unwrapNice(tokens[1:])
			if len(next) == 0 {
				return
			}
			tokens = next
			continue

		case "ionice":
			next := unwrapIonice(tokens[1:])
			if len(next) == 0 {
				return
			}
			tokens = next
			continue

		case "time":
			next := unwrapTime(tokens[1:])
			if len(next) == 0 {
				return
			}
			tokens = next
			continue

		case "nohup", "setsid":
			next := unwrapSimpleFlags(tokens[1:], map[string]bool{})
			if len(next) == 0 {
				return
			}
			tokens = next
			continue

		case "exec":
			next := unwrapSimpleFlags(tokens[1:], map[string]bool{"-a": true})
			if len(next) == 0 {
				return
			}
			tokens = next
			continue

		case "command":
			next, isProbe := unwrapCommandBuiltin(tokens[1:])
			if isProbe {
				res.Commands = append(res.Commands, ExtractedShellCmd{
					Command:     "command",
					BaseCommand: "command",
					IsGlue:      true,
				})
				return
			}
			if len(next) == 0 {
				return
			}
			tokens = next
			continue

		case "xargs":
			next := unwrapXargs(tokens[1:])
			if len(next) == 0 {
				res.Commands = append(res.Commands, ExtractedShellCmd{
					Command:     "xargs",
					BaseCommand: "xargs",
					IsGlue:      true,
				})
				return
			}
			tokens = next
			continue

		case "bash", "sh", "zsh", "dash", "ash", "ksh":
			if inner, ok := extractShellDashC(tokens[1:]); ok && depth < maxShellRecurseDepth {
				before := len(res.Commands)
				parseShellInto(inner, depth+1, res)
				if len(res.Commands) > before {
					return
				}
			}
		}

		// Reached the real command! Normalize with optional two-level subcommand.
		cmdName := buildNormalizedCommand(base, tokens[1:])
		res.Commands = append(res.Commands, ExtractedShellCmd{
			Command:     cmdName,
			BaseCommand: base,
			IsGlue:      isGlueCommand(base),
		})
		return
	}
}

func unwrapTimeout(args []wordToken) []wordToken {
	valFlags := map[string]bool{
		"-s": true, "--signal": true,
		"-k": true, "--kill-after": true,
	}
	i := 0
	for i < len(args) {
		if !args[i].isStatic {
			break
		}
		a := args[i].val
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		if strings.Contains(a, "=") {
			i++
			continue
		}
		if valFlags[a] {
			i += 2
			continue
		}
		// Attached short value flags like -sKILL, -k5.
		if (strings.HasPrefix(a, "-s") || strings.HasPrefix(a, "-k")) && len(a) > 2 {
			i++
			continue
		}
		i++
	}
	// Skip the duration positional argument (e.g. 30, 30s, 1.5m).
	if i < len(args) {
		i++
	}
	if i >= len(args) {
		return nil
	}
	return args[i:]
}

func unwrapEnv(args []wordToken) ([]wordToken, string) {
	valFlags := map[string]bool{
		"-u": true, "--unset": true,
		"-C": true, "--chdir": true,
		"-P": true, "-a": true,
		"--block-signal": true, "--default-signal": true, "--ignore-signal": true,
	}
	i := 0
	for i < len(args) {
		if isInlineEnvAssign(args[i]) {
			i++
			continue
		}
		if !args[i].isStatic {
			break
		}
		a := args[i].val
		if a == "--" {
			i++
			break
		}
		if a == "-" {
			i++
			continue
		}
		if !strings.HasPrefix(a, "-") {
			break
		}
		if a == "-S" || a == "--split-string" {
			if i+1 < len(args) && args[i+1].isStatic {
				return nil, args[i+1].val
			}
			i += 2
			continue
		}
		if strings.HasPrefix(a, "--split-string=") {
			return nil, strings.TrimPrefix(a, "--split-string=")
		}
		if strings.Contains(a, "=") {
			i++
			continue
		}
		if valFlags[a] {
			i += 2
			continue
		}
		i++
	}
	for i < len(args) && isInlineEnvAssign(args[i]) {
		i++
	}
	if i >= len(args) {
		return nil, ""
	}
	return args[i:], ""
}

func unwrapSudo(args []wordToken) []wordToken {
	valFlags := map[string]bool{
		"-u": true, "--user": true,
		"-g": true, "--group": true,
		"-C": true, "--close-from": true,
		"-D": true, "--chdir": true,
		"-h": true, "--host": true,
		"-p": true, "--prompt": true,
		"-r": true, "--role": true,
		"-t": true, "--type": true,
		"-T": true, "--command-timeout": true,
		"-U": true, "--other-user": true,
	}
	i := 0
	for i < len(args) {
		if isInlineEnvAssign(args[i]) {
			i++
			continue
		}
		if !args[i].isStatic {
			break
		}
		a := args[i].val
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		if strings.Contains(a, "=") {
			i++
			continue
		}
		if valFlags[a] {
			i += 2
			continue
		}
		i++
	}
	for i < len(args) && isInlineEnvAssign(args[i]) {
		i++
	}
	if i >= len(args) {
		return nil
	}
	return args[i:]
}

func unwrapStdbuf(args []wordToken) []wordToken {
	valFlags := map[string]bool{
		"-i": true, "--input": true,
		"-o": true, "--output": true,
		"-e": true, "--error": true,
	}
	i := 0
	for i < len(args) {
		if !args[i].isStatic {
			break
		}
		a := args[i].val
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		if strings.Contains(a, "=") {
			i++
			continue
		}
		if valFlags[a] {
			i += 2
			continue
		}
		// Attached short form like -oL, -e0, -i0.
		if (strings.HasPrefix(a, "-i") || strings.HasPrefix(a, "-o") || strings.HasPrefix(a, "-e")) && len(a) > 2 {
			i++
			continue
		}
		i++
	}
	if i >= len(args) {
		return nil
	}
	return args[i:]
}

func unwrapNice(args []wordToken) []wordToken {
	i := 0
	for i < len(args) {
		if !args[i].isStatic {
			break
		}
		a := args[i].val
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		if a == "-n" || a == "--adjustment" {
			i += 2
			continue
		}
		i++
	}
	if i >= len(args) {
		return nil
	}
	return args[i:]
}

func unwrapIonice(args []wordToken) []wordToken {
	valFlags := map[string]bool{
		"-c": true, "--class": true,
		"-n": true, "--classdata": true,
		"-p": true, "--pid": true,
		"-P": true, "--pgid": true,
		"-u": true, "--uid": true,
	}
	return unwrapSimpleFlags(args, valFlags)
}

func unwrapTime(args []wordToken) []wordToken {
	valFlags := map[string]bool{
		"-o": true, "--output": true,
		"-f": true, "--format": true,
	}
	return unwrapSimpleFlags(args, valFlags)
}

func unwrapSimpleFlags(args []wordToken, valFlags map[string]bool) []wordToken {
	i := 0
	for i < len(args) {
		if !args[i].isStatic {
			break
		}
		a := args[i].val
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		if strings.Contains(a, "=") {
			i++
			continue
		}
		if valFlags[a] {
			i += 2
			continue
		}
		i++
	}
	if i >= len(args) {
		return nil
	}
	return args[i:]
}

func unwrapCommandBuiltin(args []wordToken) ([]wordToken, bool) {
	i := 0
	for i < len(args) {
		if !args[i].isStatic {
			break
		}
		a := args[i].val
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		// command -v / command -V probes command availability, does NOT execute it.
		if strings.ContainsAny(a[1:], "vV") {
			return nil, true
		}
		i++
	}
	if i >= len(args) {
		return nil, false
	}
	return args[i:], false
}

func unwrapXargs(args []wordToken) []wordToken {
	valFlags := map[string]bool{
		"-n": true, "--max-args": true,
		"-P": true, "--max-procs": true,
		"-I": true, "--replace": true,
		"-L": true, "--max-lines": true,
		"-d": true, "--delimiter": true,
		"-E": true, "--eof": true,
		"-s": true, "--max-chars": true,
		"-a": true, "--arg-file": true,
		"-R": true, "--max-replace-args": true,
		"-J": true,
	}
	shortValPrefixes := []string{"-n", "-P", "-I", "-L", "-d", "-E", "-s", "-a", "-R", "-J"}
	i := 0
	for i < len(args) {
		if !args[i].isStatic {
			break
		}
		a := args[i].val
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		if strings.Contains(a, "=") {
			i++
			continue
		}
		if valFlags[a] {
			i += 2
			continue
		}
		attached := false
		for _, pfx := range shortValPrefixes {
			if strings.HasPrefix(a, pfx) && len(a) > len(pfx) {
				attached = true
				break
			}
		}
		if attached {
			i++
			continue
		}
		i++
	}
	if i >= len(args) {
		return nil
	}
	return args[i:]
}

func extractShellDashC(args []wordToken) (string, bool) {
	i := 0
	for i < len(args) {
		if !args[i].isStatic {
			return "", false
		}
		a := args[i].val
		if a == "--" {
			return "", false
		}
		if a == "-o" || a == "+o" {
			i += 2
			continue
		}
		if strings.HasPrefix(a, "+") {
			i++
			continue
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			return "", false
		}
		// Match -c or combined short flags containing 'c' (e.g. -lc, -ec, -xc),
		// excluding long flags starting with "--".
		if !strings.HasPrefix(a, "--") && strings.ContainsRune(a[1:], 'c') {
			if i+1 < len(args) && args[i+1].isStatic && strings.TrimSpace(args[i+1].val) != "" {
				return args[i+1].val, true
			}
			return "", false
		}
		i++
	}
	return "", false
}

// multiSubcommandCLIs lists high-frequency CLIs where preserving "cli subcommand" gives high signal.
var multiSubcommandCLIs = map[string]map[string]bool{
	"git": {
		"-C": true, "-c": true, "--git-dir": true, "--work-tree": true,
		"--namespace": true, "--config-env": true, "--super-prefix": true,
	},
	"cargo": {
		"--manifest-path": true, "-C": true, "--config": true, "-Z": true, "--color": true,
	},
	"go": {
		"-C": true,
	},
	"docker": {
		"-H": true, "--host": true, "-c": true, "--context": true, "--config": true,
		"-l": true, "--log-level": true, "--tlscacert": true, "--tlscert": true, "--tlskey": true,
	},
	"kubectl": {
		"-n": true, "--namespace": true, "--context": true, "--kubeconfig": true,
		"--cluster": true, "--user": true, "-s": true, "--server": true, "-v": true,
	},
	"npm": {
		"--prefix": true, "-C": true, "--registry": true, "--workspace": true, "-w": true,
	},
	"pnpm": {
		"-C": true, "--dir": true, "--filter": true, "-F": true, "--registry": true,
	},
	"yarn": {
		"--cwd": true, "--registry": true,
	},
	"pip": {
		"--python": true, "--cache-dir": true, "--proxy": true, "--retries": true, "--timeout": true,
	},
	"pip3": {
		"--python": true, "--cache-dir": true, "--proxy": true, "--retries": true, "--timeout": true,
	},
	"uv": {
		"--directory": true, "--project": true, "--python": true, "--cache-dir": true, "--config-file": true,
	},
	"7z": {},
	"toolrun": {
		"--pod": true, "-p": true, "--timeout": true, "-t": true,
	},
	"systemctl": {
		"-H": true, "--host": true, "-M": true, "--machine": true,
	},
	"apt": {
		"-o": true, "-c": true, "-t": true,
	},
	"apt-get": {
		"-o": true, "-c": true, "-t": true,
	},
	"brew": {},
	"gh": {
		"-R": true, "--repo": true,
	},
	"helm": {
		"-n": true, "--namespace": true, "--kube-context": true, "--kubeconfig": true,
	},
	"terraform": {},
}

var subcmdValidRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)

func buildNormalizedCommand(base string, args []wordToken) string {
	// Special case: python / python3 -m <module>
	if isPythonBinary(base) {
		if mod := extractPythonModule(args); mod != "" {
			return base + " -m " + mod
		}
		return base
	}

	valFlags, isMulti := multiSubcommandCLIs[base]
	if !isMulti {
		return base
	}

	i := 0
	for i < len(args) {
		if !args[i].isStatic {
			return base
		}
		a := args[i].val
		if a == "--" {
			return base
		}
		// Skip cargo +toolchain selectors like +nightly, +stable.
		if base == "cargo" && strings.HasPrefix(a, "+") {
			i++
			continue
		}
		if strings.HasPrefix(a, "-") {
			if strings.Contains(a, "=") {
				i++
				continue
			}
			if valFlags[a] {
				i += 2
				continue
			}
			i++
			continue
		}
		if subcmdValidRe.MatchString(a) {
			return base + " " + a
		}
		return base
	}
	return base
}

func isPythonBinary(base string) bool {
	if base == "python" || base == "python3" || base == "pypy3" {
		return true
	}
	if strings.HasPrefix(base, "python3.") {
		rest := base[len("python3."):]
		return len(rest) > 0 && rest[0] >= '0' && rest[0] <= '9'
	}
	return false
}

func extractPythonModule(args []wordToken) string {
	valFlags := map[string]bool{"-W": true, "-X": true}
	for i := 0; i < len(args); i++ {
		if !args[i].isStatic {
			return ""
		}
		a := args[i].val
		if a == "--" || a == "-c" {
			return ""
		}
		if a == "-m" {
			if i+1 < len(args) && args[i+1].isStatic && subcmdValidRe.MatchString(args[i+1].val) {
				return args[i+1].val
			}
			return ""
		}
		if strings.HasPrefix(a, "-m") && len(a) > 2 {
			mod := a[2:]
			if subcmdValidRe.MatchString(mod) {
				return mod
			}
			return ""
		}
		if !strings.HasPrefix(a, "-") {
			// Positional script path reached before -m.
			return ""
		}
		if valFlags[a] {
			i++
			continue
		}
	}
	return ""
}

// glueCommands lists shell plumbing / glue commands that are foldable by default in the UI.
// Domain / inspection commands (ls, cat, rm, cp, mv, find, grep, rg, sed, awk, python3, git,
// pytest, curl, readelf, strings, etc.) are intentionally NOT glue.
var glueCommands = map[string]bool{
	"cd":       true,
	"echo":     true,
	"printf":   true,
	"export":   true,
	"set":      true,
	"unset":    true,
	"test":     true,
	"[":        true,
	"[[":       true,
	"true":     true,
	"false":    true,
	"sleep":    true,
	"pwd":      true,
	"mkdir":    true,
	"head":     true,
	"tail":     true,
	"wc":       true,
	"sort":     true,
	"uniq":     true,
	"tr":       true,
	"cut":      true,
	"tee":      true,
	"which":    true,
	"type":     true,
	"command":  true,
	"basename": true,
	"dirname":  true,
	"read":     true,
	"shift":    true,
	"exit":     true,
	"return":   true,
	"local":    true,
	"declare":  true,
	"typeset":  true,
	"source":   true,
	".":        true,
	"eval":     true,
	"wait":     true,
	"trap":     true,
	"ulimit":   true,
	"umask":    true,
	"pushd":    true,
	"popd":     true,
	"dirs":     true,
	"alias":    true,
	"unalias":  true,
	"hash":     true,
	"let":      true,
	"shopt":    true,
	"xargs":    true,
	":":        true,
}

func isGlueCommand(base string) bool {
	return glueCommands[base]
}
