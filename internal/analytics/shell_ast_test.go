package analytics

import (
	"reflect"
	"testing"
)

func cmdNames(res ShellParseResult) []string {
	out := make([]string, len(res.Commands))
	for i, c := range res.Commands {
		out[i] = c.Command
	}
	return out
}

func TestShellASTStringLiteralsAndHeredocs(t *testing.T) {
	// 1. String literal must NOT be parsed as shell commands.
	res := ParseShellCommands(`python3 -c "a | b; rm -rf /"`)
	want := []string{"python3"}
	if got := cmdNames(res); !reflect.DeepEqual(got, want) {
		t.Fatalf("string literal leak: got %v, want %v", got, want)
	}
	if res.UsedFallback {
		t.Fatalf("expected clean AST parse without fallback")
	}

	// 2. Quoted heredoc body must NOT extract embedded lines.
	heredoc := "cat <<'EOF'\nrm -rf /\npython3 foo\ngit push --force\nEOF"
	res = ParseShellCommands(heredoc)
	want = []string{"cat"}
	if got := cmdNames(res); !reflect.DeepEqual(got, want) {
		t.Fatalf("heredoc body leak: got %v, want %v", got, want)
	}
	if res.Commands[0].IsGlue {
		t.Fatalf("expected cat to be non-glue inspection command")
	}

	// 3. Unquoted heredoc body without $(...) must also NOT extract lines.
	heredoc2 := "cat <<EOF > /tmp/test.py\nimport os\nrm -rf /\nEOF"
	res = ParseShellCommands(heredoc2)
	want = []string{"cat"}
	if got := cmdNames(res); !reflect.DeepEqual(got, want) {
		t.Fatalf("unquoted heredoc leak: got %v, want %v", got, want)
	}
}

func TestShellASTCompoundStructures(t *testing.T) {
	script := `
cd /workspace && git -C /workspace status | grep modified || echo "clean"
for f in $(find src -name '*.go'); do
  if test -f "$f"; then
    (wc -l "$f"; rg -n "TODO" "$f")
  fi
done
diff <(sort a.txt) <(uniq b.txt)
`
	res := ParseShellCommands(script)
	want := []string{"cd", "git status", "grep", "echo", "find", "test", "wc", "rg", "diff", "sort", "uniq"}
	if got := cmdNames(res); !reflect.DeepEqual(got, want) {
		t.Fatalf("compound parse mismatch:\ngot:  %v\nwant: %v", got, want)
	}

	// Verify glue classification.
	glueExpected := map[string]bool{
		"cd":         true,
		"git status": false,
		"grep":       false,
		"echo":       true,
		"find":       false,
		"test":       true,
		"wc":         true,
		"rg":         false,
		"diff":       false,
		"sort":       true,
		"uniq":       true,
	}
	for _, c := range res.Commands {
		if c.IsGlue != glueExpected[c.Command] {
			t.Errorf("command %q: got IsGlue=%v, want %v", c.Command, c.IsGlue, glueExpected[c.Command])
		}
	}
}

func TestShellASTWrappersEnvAndRecursiveShell(t *testing.T) {
	tests := []struct {
		name   string
		script string
		want   []string
		glue   []bool
	}{
		{
			name:   "env assignments before command",
			script: `FOO=1 BAR=2 pytest -q`,
			want:   []string{"pytest"},
			glue:   []bool{false},
		},
		{
			name:   "stacked wrappers + python -m",
			script: `timeout 30 sudo -u app stdbuf -oL env X=1 python3 -m pytest`,
			want:   []string{"python3 -m pytest"},
			glue:   []bool{false},
		},
		{
			name:   "timeout with flags",
			script: `timeout -s KILL -k 5 --signal=TERM 30s cargo +nightly test`,
			want:   []string{"cargo test"},
			glue:   []bool{false},
		},
		{
			name:   "xargs unwrapping",
			script: `find . -name '*.go' | xargs -0 -n 1 -P 4 -I {} --no-run-if-empty rg foo {}`,
			want:   []string{"find", "rg"},
			glue:   []bool{false, false},
		},
		{
			name:   "recursive bash -c",
			script: `bash -c "git -C /repo diff | head -20"`,
			want:   []string{"git diff", "head"},
			glue:   []bool{false, true},
		},
		{
			name:   "recursive sh -ec",
			script: `sh -ec 'cd /app && /usr/bin/python3 -m pip install -r requirements.txt'`,
			want:   []string{"cd", "python3 -m pip"},
			glue:   []bool{true, false},
		},
		{
			name:   "command -v is probe glue, not execution",
			script: `command -v pytest && command -p /bin/grep -rn foo .`,
			want:   []string{"command", "grep"},
			glue:   []bool{true, false},
		},
		{
			name:   "nice ionice nohup time setsid",
			script: `time -p nice -n 10 ionice -c 2 -n 7 nohup setsid /usr/local/bin/go test ./...`,
			want:   []string{"go test"},
			glue:   []bool{false},
		},
		{
			name:   "path basename and dynamic prefix",
			script: `/usr/bin/python3 app.py && /bin/grep -i err log.txt && $VENV/bin/pytest && $DYNAMIC_ONLY arg`,
			want:   []string{"python3", "grep", "pytest"},
			glue:   []bool{false, false, false},
		},
		{
			name:   "multi-subcommand CLIs with pre-subcommand flags",
			script: `kubectl -n prod get pods && docker --context dev compose up && uv --project /app run pytest && 7z x archive.7z`,
			want:   []string{"kubectl get", "docker compose", "uv run", "7z x"},
			glue:   []bool{false, false, false, false},
		},
		{
			name:   "cmd subst inside inline assignment",
			script: `SHA=$(git rev-parse HEAD) echo "$SHA"`,
			want:   []string{"echo", "git rev-parse"},
			glue:   []bool{true, false},
		},
		{
			name:   "cmd subst inside standalone assignment",
			script: `SHA=$(git rev-parse HEAD); pytest`,
			want:   []string{"git rev-parse", "pytest"},
			glue:   []bool{false, false},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res := ParseShellCommands(tc.script)
			if got := cmdNames(res); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("script %q:\ngot:  %v\nwant: %v", tc.script, got, tc.want)
			}
			for i, wantGlue := range tc.glue {
				if res.Commands[i].IsGlue != wantGlue {
					t.Errorf("script %q cmd[%d]=%q: got IsGlue=%v, want %v", tc.script, i, res.Commands[i].Command, res.Commands[i].IsGlue, wantGlue)
				}
			}
		})
	}
}

func TestShellASTFallbackAndExtraction(t *testing.T) {
	// Truncated script with unclosed quote on last line should still recover earlier lines via fallback.
	broken := "git diff\npytest tests/\necho \"unclosed quote"
	res := ParseShellCommands(broken)
	if !res.UsedFallback {
		t.Fatalf("expected UsedFallback=true on truncated script")
	}
	want := []string{"git diff", "pytest"}
	if got := cmdNames(res); !reflect.DeepEqual(got, want) {
		t.Fatalf("fallback parse: got %v, want %v", got, want)
	}

	// Shell tool name detection
	for _, name := range []string{"Bash", "bash", "exec_command", "SHELL", "run_command", "execute_command", "terminal", "sh"} {
		if !IsShellToolName(name) {
			t.Errorf("expected IsShellToolName(%q)=true", name)
		}
	}
	for _, name := range []string{"Read", "Edit", "Grep", "WebFetch", "pwn:python3"} {
		if IsShellToolName(name) {
			t.Errorf("expected IsShellToolName(%q)=false", name)
		}
	}

	// Command extraction from ToolInput / ToolInputRaw
	if got := ExtractShellCommand(map[string]any{"command": "ls -la"}, ""); got != "ls -la" {
		t.Fatalf("expected ls -la, got %q", got)
	}
	if got := ExtractShellCommand(map[string]any{"CommandLine": "go test ./..."}, ""); got != "go test ./..." {
		t.Fatalf("expected go test ./..., got %q", got)
	}
	if got := ExtractShellCommand(nil, `{"cmd":"cargo build"}`); got != "cargo build" {
		t.Fatalf("expected cargo build, got %q", got)
	}
}
