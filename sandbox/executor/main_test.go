package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCompileTimeoutAllowsColdToolchainStartup(t *testing.T) {
	if compileTimeout < 60*time.Second {
		t.Fatalf("compile timeout is too short for an uncached sandbox toolchain: %s", compileTimeout)
	}
}

func TestCommandsCoverEverySupportedLanguage(t *testing.T) {
	tests := map[string]struct {
		file, compiler, runtime string
	}{
		"go":     {"main.go", "go", "./program"},
		"python": {"main.py", "", "python3"},
		"java":   {"Main.java", "javac", "java"},
		"cpp":    {"main.cpp", "g++", "./program"},
	}
	for language, want := range tests {
		file, compile, run, err := commands(language)
		if err != nil {
			t.Fatalf("commands(%q): %v", language, err)
		}
		if file != want.file || first(compile) != want.compiler || first(run) != want.runtime {
			t.Errorf("commands(%q) = file %q, compile %q, run %q", language, file, compile, run)
		}
	}
}

func TestCappedBufferKeepsAcceptingWritesWithoutGrowing(t *testing.T) {
	buffer := &cappedBuffer{limit: 8}
	input := strings.Repeat("x", 32)
	written, err := buffer.Write([]byte(input))
	if err != nil || written != len(input) {
		t.Fatalf("Write() = %d, %v; want %d, nil", written, err, len(input))
	}
	if got := buffer.Len(); got != 8 {
		t.Fatalf("buffer length = %d, want 8", got)
	}
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func TestParseDiagnosticWarningsDeduplicatesAndSkipsSummary(t *testing.T) {
	raw := "main.cpp:4:9: warning: unused variable 'x' [-Wunused-variable]\n" +
		"    4 |     int x = 1;\n" +
		"      |         ^\n" +
		"main.cpp:4:9: warning: unused variable 'x' [-Wunused-variable]\n" +
		"1 warning\n"
	got := parseDiagnosticWarnings(raw, 10)
	if len(got) != 2 || !strings.Contains(got[0], "unused variable") {
		t.Fatalf("unexpected warnings: %#v", got)
	}
}

func TestRunPythonASTDiagnosticsValidAndInvalid(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	dir := t.TempDir()
	validCode := `
def solve(nums, cache=[]):
    total = 0
    for x in nums:
        if x > 0 and x < 100:
            total += x
    try:
        return total
    except:
        pass
`
	if err := os.WriteFile(filepath.Join(dir, "main.py"), []byte(validCode), 0600); err != nil {
		t.Fatal(err)
	}
	diag := runPythonASTDiagnostics(dir, "main.py")
	if diag == nil || !diag.SyntaxChecked || !diag.SyntaxValid {
		t.Fatalf("expected valid python AST diagnostics, got %+v", diag)
	}
	if diag.FunctionCount != 1 || diag.LoopCount != 1 || diag.BranchCount < 2 || diag.CyclomaticComplexity < 5 || diag.MaxNestingDepth < 2 {
		t.Fatalf("unexpected python metrics: %+v", diag)
	}
	if len(diag.Functions) != 1 || diag.Functions[0].Name != "solve" {
		t.Fatalf("unexpected function metrics: %+v", diag.Functions)
	}
	if len(diag.Warnings) < 2 {
		t.Fatalf("expected bare except / mutable default warnings, got %+v", diag.Warnings)
	}

	if err := os.WriteFile(filepath.Join(dir, "bad.py"), []byte("def broken(:\n  pass\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bad := runPythonASTDiagnostics(dir, "bad.py")
	if bad == nil || !bad.SyntaxChecked || bad.SyntaxValid || len(bad.SyntaxErrors) == 0 {
		t.Fatalf("expected syntax error diagnostic, got %+v", bad)
	}
}
