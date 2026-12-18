package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"codeeval/sandbox/protocol"
)

const compileTimeout = 60 * time.Second
const staticAnalyzeTimeout = 10 * time.Second
const commandOutputLimit = 64 << 10

type cappedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *cappedBuffer) Write(value []byte) (int, error) {
	written := len(value)
	remaining := b.limit - b.Len()
	if remaining > 0 {
		if remaining < len(value) {
			value = value[:remaining]
		}
		_, _ = b.Buffer.Write(value)
	}
	return written, nil
}

func main() {
	var request protocol.Request
	if err := json.NewDecoder(os.Stdin).Decode(&request); err != nil {
		fail(err)
	}
	language := strings.ToLower(os.Getenv("SANDBOX_LANGUAGE"))
	file, compile, run, err := commands(language)
	if err != nil {
		fail(err)
	}
	dir, err := os.MkdirTemp("/tmp", "codeeval-")
	if err != nil {
		fail(err)
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, file), []byte(request.Code), 0600); err != nil {
		fail(err)
	}
	response := protocol.Response{Language: request.Language, Total: len(request.Tests), Results: make([]protocol.TestResult, 0, len(request.Tests))}
	for _, test := range request.Tests {
		response.TotalWeight += test.Weight
	}
	var compileOutput []byte
	if len(compile) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), compileTimeout)
		cmd := exec.CommandContext(ctx, compile[0], compile[1:]...)
		cmd.Dir = dir
		output := &cappedBuffer{limit: commandOutputLimit}
		cmd.Stdout = output
		cmd.Stderr = output
		compileErr := cmd.Run()
		deadlineExceeded := ctx.Err() == context.DeadlineExceeded
		cancel()
		compileOutput = append([]byte(nil), output.Bytes()...)
		if compileErr != nil {
			if deadlineExceeded {
				response.CompileError = "compilation time limit exceeded"
			} else {
				response.CompileError = limited(compileOutput, compileErr)
			}
			response.Static = collectCompileFailureDiagnostics(language, response.CompileError)
			emit(response)
			return
		}
	}
	response.CompileOK = true
	response.Static = collectStaticDiagnostics(language, dir, file, compileOutput)
	for _, test := range request.Tests {
		started := time.Now()
		timeout := time.Duration(test.TimeoutMS) * time.Millisecond
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		cmd := exec.CommandContext(ctx, run[0], run[1:]...)
		cmd.Dir = dir
		cmd.Stdin = strings.NewReader(test.Input)
		stdout := &cappedBuffer{limit: commandOutputLimit}
		stderr := &cappedBuffer{limit: commandOutputLimit}
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		err := cmd.Run()
		cancel()
		exit := 0
		message := ""
		if err != nil {
			exit = -1
			if ee, ok := err.(*exec.ExitError); ok {
				exit = ee.ExitCode()
			}
			message = limited(stderr.Bytes(), err)
		}
		if ctx.Err() == context.DeadlineExceeded {
			message = "time limit exceeded"
		}
		actual := normalize(stdout.String())
		passed := err == nil && actual == normalize(test.Expected)
		if err == nil && !passed {
			message = "output mismatch"
		}
		if passed {
			response.Passed++
			response.PassedWeight += test.Weight
		}
		visibleActual := ""
		if !test.Hidden {
			visibleActual = truncate(actual, 4000)
		}
		response.Results = append(response.Results, protocol.TestResult{Name: test.Name, Passed: passed, Actual: visibleActual, ExitCode: exit, DurationMS: time.Since(started).Milliseconds(), Error: message})
	}
	emit(response)
}

func commands(language string) (string, []string, []string, error) {
	switch language {
	case "go":
		return "main.go", []string{"go", "build", "-o", "program", "main.go"}, []string{"./program"}, nil
	case "python":
		return "main.py", nil, []string{"python3", "main.py"}, nil
	case "java":
		return "Main.java", []string{"javac", "-Xlint:all", "Main.java"}, []string{"java", "-cp", ".", "Main"}, nil
	case "cpp":
		return "main.cpp", []string{"g++", "-O2", "-std=c++17", "-Wall", "-Wextra", "-o", "program", "main.cpp"}, []string{"./program"}, nil
	default:
		return "", nil, nil, fmt.Errorf("unsupported language")
	}
}

func collectCompileFailureDiagnostics(language, compileErr string) *protocol.StaticDiagnostics {
	tool := compilerToolName(language)
	if tool == "" {
		return nil
	}
	errs := splitDiagnosticLines(compileErr, 12)
	return &protocol.StaticDiagnostics{
		Tool:          tool,
		SyntaxChecked: true,
		SyntaxValid:   false,
		SyntaxErrors:  errs,
	}
}

func collectStaticDiagnostics(language, dir, file string, compileOutput []byte) *protocol.StaticDiagnostics {
	switch language {
	case "python":
		return runPythonASTDiagnostics(dir, file)
	case "go":
		diag := &protocol.StaticDiagnostics{
			Tool:          "go vet",
			SyntaxChecked: true,
			SyntaxValid:   true,
		}
		ctx, cancel := context.WithTimeout(context.Background(), staticAnalyzeTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "vet", file)
		cmd.Dir = dir
		out := &cappedBuffer{limit: commandOutputLimit}
		cmd.Stdout = out
		cmd.Stderr = out
		_ = cmd.Run()
		diag.CompilerWarnings = parseDiagnosticWarnings(out.String(), 20)
		return diag
	case "cpp":
		return &protocol.StaticDiagnostics{
			Tool:             "g++ -Wall -Wextra",
			SyntaxChecked:    true,
			SyntaxValid:      true,
			CompilerWarnings: parseDiagnosticWarnings(string(compileOutput), 20),
		}
	case "java":
		return &protocol.StaticDiagnostics{
			Tool:             "javac -Xlint:all",
			SyntaxChecked:    true,
			SyntaxValid:      true,
			CompilerWarnings: parseDiagnosticWarnings(string(compileOutput), 20),
		}
	default:
		return nil
	}
}

func compilerToolName(language string) string {
	switch language {
	case "go":
		return "go build"
	case "cpp":
		return "g++ -Wall -Wextra"
	case "java":
		return "javac -Xlint:all"
	default:
		return ""
	}
}

func splitDiagnosticLines(text string, maxLines int) []string {
	var lines []string
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if len(line) > 300 {
			line = line[:300] + "…"
		}
		lines = append(lines, line)
		if len(lines) >= maxLines {
			break
		}
	}
	return lines
}

func parseDiagnosticWarnings(output string, maxItems int) []string {
	var warnings []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "^") || strings.HasPrefix(line, "|") {
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasSuffix(lower, "warning") || strings.HasSuffix(lower, "warnings") {
			// Skip trailing summary line like "2 warnings".
			if len(strings.Fields(lower)) == 2 {
				continue
			}
		}
		if len(line) > 300 {
			line = line[:300] + "…"
		}
		if seen[line] {
			continue
		}
		seen[line] = true
		warnings = append(warnings, line)
		if len(warnings) >= maxItems {
			break
		}
	}
	return warnings
}

const pythonASTAnalyzerScript = `
import ast, json, sys

path = sys.argv[1]
with open(path, "r", encoding="utf-8", errors="replace") as f:
    src = f.read()

out = {
    "tool": "python3-ast",
    "syntaxChecked": True,
    "syntaxValid": True,
    "syntaxErrors": [],
    "warnings": [],
    "functionCount": 0,
    "branchCount": 0,
    "loopCount": 0,
    "cyclomaticComplexity": 1,
    "maxNestingDepth": 0,
    "maxFunctionLines": 0,
    "functions": [],
}

try:
    tree = ast.parse(src, filename=path)
except SyntaxError as e:
    out["syntaxValid"] = False
    loc = f"line {e.lineno}" if e.lineno else "unknown line"
    msg = e.msg or str(e)
    out["syntaxErrors"].append(f"SyntaxError ({loc}): {msg}")
    print(json.dumps(out, ensure_ascii=False))
    sys.exit(0)

MATCH_TYPE = getattr(ast, "Match", None)
LOOP_NODES = (ast.For, ast.AsyncFor, ast.While)
NEST_NODES = tuple(x for x in (ast.If, ast.For, ast.AsyncFor, ast.While, ast.Try, ast.With, ast.AsyncWith, MATCH_TYPE) if x is not None)

def decision_points(node):
    branches = 0
    loops = 0
    extra = 0
    for child in ast.walk(node):
        if isinstance(child, (ast.If, ast.IfExp, ast.ExceptHandler)):
            branches += 1
        elif MATCH_TYPE is not None and isinstance(child, MATCH_TYPE):
            cases = max(0, len(getattr(child, "cases", [])) - 1)
            branches += cases
        elif isinstance(child, LOOP_NODES):
            loops += 1
        elif isinstance(child, ast.BoolOp):
            extra += max(0, len(child.values) - 1)
        elif isinstance(child, ast.comprehension):
            loops += 1
            branches += len(child.ifs)
    return branches, loops, extra

def max_nesting(node, depth=0):
    best = depth
    for child in ast.iter_child_nodes(node):
        next_depth = depth + 1 if isinstance(child, NEST_NODES) else depth
        sub = max_nesting(child, next_depth)
        if sub > best:
            best = sub
    return best

warnings = []
seen_warn = set()
def add_warn(msg):
    if msg not in seen_warn and len(warnings) < 20:
        seen_warn.add(msg)
        warnings.append(msg)

for node in ast.walk(tree):
    if isinstance(node, ast.ExceptHandler):
        if node.type is None:
            add_warn(f"第 {getattr(node, 'lineno', '?')} 行使用了裸 except:，可能屏蔽非预期异常")
        if len(node.body) == 1 and isinstance(node.body[0], ast.Pass):
            add_warn(f"第 {getattr(node, 'lineno', '?')} 行异常处理块仅包含 pass，可能静默吞掉错误")
    elif isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
        for d in node.args.defaults + [x for x in node.args.kw_defaults if x is not None]:
            if isinstance(d, (ast.List, ast.Dict, ast.Set)):
                add_warn(f"函数 {node.name}（第 {node.lineno} 行）使用了可变对象作为默认参数")
                break
    elif isinstance(node, ast.Call):
        if isinstance(node.func, ast.Name) and node.func.id in ("eval", "exec"):
            add_warn(f"第 {getattr(node, 'lineno', '?')} 行调用了动态执行函数 {node.func.id}()")

funcs = []
for node in ast.walk(tree):
    if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef)):
        start = getattr(node, "lineno", 1) or 1
        end = getattr(node, "end_lineno", start) or start
        lines = max(1, end - start + 1)
        b, l, ex = decision_points(node)
        cyc = 1 + b + l + ex
        nest = max_nesting(node, 0)
        funcs.append({
            "name": node.name,
            "startLine": start,
            "endLine": end,
            "lineCount": lines,
            "cyclomatic": cyc,
            "maxNesting": nest,
        })

funcs.sort(key=lambda x: (x["startLine"], x["name"]))
b_all, l_all, ex_all = decision_points(tree)
out["functionCount"] = len(funcs)
out["branchCount"] = b_all
out["loopCount"] = l_all
out["cyclomaticComplexity"] = 1 + b_all + l_all + ex_all
out["maxNestingDepth"] = max_nesting(tree, 0)
out["maxFunctionLines"] = max((f["lineCount"] for f in funcs), default=0)
out["functions"] = funcs[:30]
out["warnings"] = warnings
print(json.dumps(out, ensure_ascii=False))
`

func runPythonASTDiagnostics(dir, file string) *protocol.StaticDiagnostics {
	ctx, cancel := context.WithTimeout(context.Background(), staticAnalyzeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-c", pythonASTAnalyzerScript, filepath.Join(dir, file))
	cmd.Dir = dir
	stdout := &cappedBuffer{limit: commandOutputLimit}
	cmd.Stdout = stdout
	if err := cmd.Run(); err != nil {
		return nil
	}
	var diag protocol.StaticDiagnostics
	if err := json.Unmarshal(stdout.Bytes(), &diag); err != nil {
		return nil
	}
	return &diag
}
func normalize(value string) string {
	return strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
}
func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "\n…（输出已截断）"
}
func limited(output []byte, err error) string {
	text := strings.TrimSpace(string(output))
	if len(text) > 4000 {
		text = text[:4000]
	}
	if text == "" {
		text = err.Error()
	}
	return text
}
func emit(value any) { _ = json.NewEncoder(os.Stdout).Encode(value) }
func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(2) }
