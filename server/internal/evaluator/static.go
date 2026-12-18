package evaluator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"strings"
	"unicode"

	"codeeval/server/internal/domain"
)

// StaticEvidence is an alias of domain.StaticEvidence for evaluator consumers.
type StaticEvidence = domain.StaticEvidence

// AnalyzeStatic performs deterministic, language-aware static and complexity
// analysis for Go, Python, C++, and Java without executing untrusted code.
func AnalyzeStatic(language, code string) StaticEvidence {
	normalized := strings.ReplaceAll(code, "\r\n", "\n")
	rawLines := strings.Split(normalized, "\n")
	if len(rawLines) > 0 && rawLines[len(rawLines)-1] == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}

	report := StaticEvidence{
		Language:         language,
		TotalLines:       len(rawLines),
		SyntaxErrors:     []string{},
		CompilerWarnings: []string{},
		Warnings:         []string{},
		Limitations:      []string{},
	}

	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		report.NonEmptyLines++
		if n := len([]rune(line)); n > report.MaxLineLength {
			report.MaxLineLength = n
		}
	}

	langKey := normalizeStaticLanguage(language)
	switch langKey {
	case "go":
		report.Analyzer = "go/ast"
		analyzeGoStatic(normalized, rawLines, &report)
	case "python":
		report.Analyzer = "python-structural-v1"
		analyzePythonStatic(normalized, rawLines, &report)
	case "cpp":
		report.Analyzer = "cpp-structural-v1"
		analyzeCFamilyStatic("cpp", normalized, rawLines, &report)
	case "java":
		report.Analyzer = "java-structural-v1"
		analyzeCFamilyStatic("java", normalized, rawLines, &report)
	default:
		report.Analyzer = "generic-lexical-v1"
		analyzeGenericStatic(normalized, rawLines, &report)
	}

	if report.NonEmptyLines > 0 {
		if report.CodeLines == 0 && report.NonEmptyLines > report.CommentLines {
			report.CodeLines = report.NonEmptyLines - report.CommentLines
		}
		report.CommentRatio = math.Round(float64(report.CommentLines)/float64(report.NonEmptyLines)*1000) / 1000
	}

	report.FunctionHints = report.FunctionCount
	report.CyclomaticHint = report.CyclomaticComplexity

	addCommonStaticWarnings(normalized, &report)
	addComplexityWarnings(&report)
	if len(report.Limitations) == 0 {
		report.Limitations = defaultStaticLimitations(langKey)
	}
	return report
}

// MergeStaticEvidence enriches server-side static analysis with authoritative
// sandbox compiler / AST diagnostics when available.
func MergeStaticEvidence(base StaticEvidence, execution *domain.ExecutionEvidence) StaticEvidence {
	merged := base
	merged.SyntaxErrors = append([]string(nil), base.SyntaxErrors...)
	merged.CompilerWarnings = append([]string(nil), base.CompilerWarnings...)
	merged.Warnings = append([]string(nil), base.Warnings...)
	merged.Limitations = append([]string(nil), base.Limitations...)
	if len(base.Functions) > 0 {
		merged.Functions = append([]domain.StaticFunctionMetric(nil), base.Functions...)
	}

	if execution == nil {
		return merged
	}

	if !execution.CompileOK && strings.TrimSpace(execution.CompileError) != "" {
		merged.SyntaxChecked = true
		merged.SyntaxValid = false
		if len(merged.SyntaxErrors) == 0 {
			for _, line := range strings.Split(strings.ReplaceAll(execution.CompileError, "\r\n", "\n"), "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" {
					continue
				}
				merged.SyntaxErrors = append(merged.SyntaxErrors, trimmed)
				if len(merged.SyntaxErrors) >= 6 {
					break
				}
			}
		}
	}

	diag := execution.Static
	if diag == nil {
		return merged
	}

	if strings.TrimSpace(diag.Tool) != "" {
		if strings.EqualFold(diag.Tool, "python3-ast") {
			merged.Analyzer = "python3-ast"
		} else if merged.Analyzer == "" {
			merged.Analyzer = diag.Tool
		} else if !strings.Contains(merged.Analyzer, diag.Tool) {
			merged.Analyzer = merged.Analyzer + " + " + diag.Tool
		}
	}

	if diag.SyntaxChecked {
		merged.SyntaxChecked = true
		merged.SyntaxValid = diag.SyntaxValid
		if !diag.SyntaxValid && len(diag.SyntaxErrors) > 0 {
			merged.SyntaxErrors = append([]string(nil), diag.SyntaxErrors...)
		} else if diag.SyntaxValid {
			merged.SyntaxErrors = []string{}
		}
	}

	for _, w := range diag.CompilerWarnings {
		appendUnique(&merged.CompilerWarnings, w)
	}
	for _, w := range diag.Warnings {
		appendUnique(&merged.Warnings, w)
	}

	// Authoritative AST metrics from sandbox (e.g., python3 ast.parse) replace heuristics.
	if diag.CyclomaticComplexity > 0 {
		merged.FunctionCount = diag.FunctionCount
		merged.FunctionHints = diag.FunctionCount
		merged.BranchCount = diag.BranchCount
		merged.LoopCount = diag.LoopCount
		merged.CyclomaticComplexity = diag.CyclomaticComplexity
		merged.CyclomaticHint = diag.CyclomaticComplexity
		merged.MaxNestingDepth = diag.MaxNestingDepth
		merged.MaxFunctionLines = diag.MaxFunctionLines
		if len(diag.Functions) > 0 {
			merged.Functions = append([]domain.StaticFunctionMetric(nil), diag.Functions...)
		}
		addComplexityWarnings(&merged)
	}

	// Refresh limitations to reflect real sandbox toolchain verification.
	merged.Limitations = []string{
		"静态与复杂度分析用于辅助评估代码结构、规范与潜在风险，不能替代运行时功能正确性验证",
	}
	if strings.TrimSpace(diag.Tool) != "" {
		merged.Limitations = append(merged.Limitations, fmt.Sprintf("已结合沙箱工具链（%s）补充真实语法与告警诊断", diag.Tool))
	}
	return merged
}

func normalizeStaticLanguage(language string) string {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "go", "golang":
		return "go"
	case "python", "py", "python3":
		return "python"
	case "c++", "cpp", "cxx", "cc":
		return "cpp"
	case "java":
		return "java"
	default:
		return strings.ToLower(strings.TrimSpace(language))
	}
}

func defaultStaticLimitations(langKey string) []string {
	switch langKey {
	case "go":
		return []string{
			"基于 go/ast 完成语法与复杂度分析，未运行程序本身",
			"静态指标反映结构与规范线索，不能单独证明算法语义正确",
		}
	case "python":
		return []string{
			"离线静态扫描基于词法与缩进结构分析；启用沙箱时将补充 python3-ast 精确语法树与复杂度诊断",
			"静态指标反映结构与规范线索，不能单独证明算法语义正确",
		}
	case "cpp", "java":
		return []string{
			"离线静态扫描完成词法、括号匹配与函数结构复杂度分析；启用沙箱时将补充真实编译器告警诊断",
			"静态指标反映结构与规范线索，不能单独证明算法语义正确",
		}
	default:
		return []string{
			"未编译或执行代码，不能据此证明功能正确性",
			"计数来自通用词法扫描，可能包含注释或字符串中的关键字",
		}
	}
}

func addCommonStaticWarnings(code string, report *StaticEvidence) {
	lower := strings.ToLower(code)
	if strings.Contains(lower, "todo") || strings.Contains(lower, "fixme") {
		appendUnique(&report.Warnings, "包含 TODO/FIXME，提交可能尚未完成")
	}
	if report.MaxLineLength > 140 {
		appendUnique(&report.Warnings, fmt.Sprintf("存在超过 140 字符的长行（最长 %d 字符），可读性可能较差", report.MaxLineLength))
	}
	if report.NonEmptyLines >= 30 && report.CommentLines == 0 {
		appendUnique(&report.Warnings, "较长代码中未检测到独立注释行")
	}
	if strings.Contains(lower, "eval(") || strings.Contains(lower, "exec(") || strings.Contains(lower, "system(") {
		appendUnique(&report.Warnings, "检测到动态执行或系统命令调用，需要人工检查安全性")
	}
}

func addComplexityWarnings(report *StaticEvidence) {
	if report.MaxNestingDepth >= 4 {
		appendUnique(&report.Warnings, fmt.Sprintf("控制流最大嵌套深度达到 %d 层，建议拆分子函数或使用早返回降低复杂度", report.MaxNestingDepth))
	}
	highCycNames := []string{}
	longFuncNames := []string{}
	for _, fn := range report.Functions {
		if fn.Cyclomatic > 10 {
			highCycNames = append(highCycNames, fmt.Sprintf("%s(CC=%d)", fn.Name, fn.Cyclomatic))
		}
		if fn.LineCount > 60 {
			longFuncNames = append(longFuncNames, fmt.Sprintf("%s(%d行)", fn.Name, fn.LineCount))
		}
	}
	if len(highCycNames) > 0 {
		appendUnique(&report.Warnings, "以下函数圈复杂度偏高（>10）："+strings.Join(highCycNames, "、"))
	} else if report.CyclomaticComplexity > 15 {
		appendUnique(&report.Warnings, fmt.Sprintf("整体圈复杂度偏高（%d），建议拆分逻辑以提升可读性与可测试性", report.CyclomaticComplexity))
	}
	if len(longFuncNames) > 0 {
		appendUnique(&report.Warnings, "以下函数长度超过 60 行："+strings.Join(longFuncNames, "、"))
	}
}

func appendUnique(items *[]string, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	for _, existing := range *items {
		if existing == value {
			return
		}
	}
	*items = append(*items, value)
}

func analyzeGoStatic(code string, rawLines []string, report *StaticEvidence) {
	commentLines, codeLines := countCFamilyCommentAndCodeLines(rawLines)
	report.CommentLines = commentLines
	report.CodeLines = codeLines

	report.SyntaxChecked = true
	report.SyntaxValid = true
	source := code
	lineOffset := 0
	if !strings.Contains(code, "package ") {
		source = "package main\n" + code
		lineOffset = 1
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "submission.go", source, parser.AllErrors|parser.ParseComments)
	if err != nil {
		report.SyntaxValid = false
		report.SyntaxErrors = append(report.SyntaxErrors, err.Error())
		appendUnique(&report.Warnings, "Go 语法解析失败："+err.Error())
	}
	if file == nil {
		return
	}

	report.FunctionCount = 0
	report.BranchCount = 0
	report.LoopCount = 0
	totalDecisions := 0
	maxNesting := 0
	maxFuncLines := 0
	functions := make([]domain.StaticFunctionMetric, 0)

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		report.FunctionCount++
		start := fset.Position(fn.Pos()).Line - lineOffset
		end := fset.Position(fn.End()).Line - lineOffset
		if start < 1 {
			start = 1
		}
		if end < start {
			end = start
		}
		lineCount := end - start + 1
		if lineCount > maxFuncLines {
			maxFuncLines = lineCount
		}
		branches, loops, extra := countGoDecisions(fn.Body)
		nest := goMaxNesting(fn.Body, 0)
		if nest > maxNesting {
			maxNesting = nest
		}
		report.BranchCount += branches
		report.LoopCount += loops
		fnDecisions := branches + loops + extra
		totalDecisions += fnDecisions
		name := fn.Name.Name
		if fn.Recv != nil && len(fn.Recv.List) > 0 {
			name = "(*)." + name
		}
		functions = append(functions, domain.StaticFunctionMetric{
			Name:       name,
			StartLine:  start,
			EndLine:    end,
			LineCount:  lineCount,
			Cyclomatic: 1 + fnDecisions,
			MaxNesting: nest,
		})
	}

	// If no func declarations were parsed (e.g. broken snippet), inspect whole file.
	if report.FunctionCount == 0 {
		branches, loops, extra := countGoDecisions(file)
		report.BranchCount = branches
		report.LoopCount = loops
		totalDecisions = branches + loops + extra
		maxNesting = goMaxNesting(file, 0)
	}

	report.CyclomaticComplexity = 1 + totalDecisions
	report.MaxNestingDepth = maxNesting
	report.MaxFunctionLines = maxFuncLines
	if len(functions) > 30 {
		functions = functions[:30]
	}
	report.Functions = functions
}

func countGoDecisions(node ast.Node) (branches, loops, extra int) {
	ast.Inspect(node, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.IfStmt:
			branches++
		case *ast.CaseClause:
			if len(x.List) > 0 {
				branches++
			}
		case *ast.CommClause:
			if x.Comm != nil {
				branches++
			}
		case *ast.ForStmt, *ast.RangeStmt:
			loops++
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				extra++
			}
		}
		return true
	})
	return branches, loops, extra
}

func goMaxNesting(node ast.Node, depth int) int {
	if node == nil {
		return depth
	}
	best := depth
	var walk func(n ast.Node, d int)
	walk = func(n ast.Node, d int) {
		if n == nil {
			return
		}
		if d > best {
			best = d
		}
		switch x := n.(type) {
		case *ast.BlockStmt:
			for _, stmt := range x.List {
				walk(stmt, d)
			}
		case *ast.IfStmt:
			walk(x.Body, d+1)
			if x.Else != nil {
				if elseIf, ok := x.Else.(*ast.IfStmt); ok {
					walk(elseIf, d)
				} else {
					walk(x.Else, d+1)
				}
			}
		case *ast.ForStmt:
			walk(x.Body, d+1)
		case *ast.RangeStmt:
			walk(x.Body, d+1)
		case *ast.SwitchStmt:
			walk(x.Body, d+1)
		case *ast.TypeSwitchStmt:
			walk(x.Body, d+1)
		case *ast.SelectStmt:
			walk(x.Body, d+1)
		case *ast.CaseClause:
			for _, stmt := range x.Body {
				walk(stmt, d)
			}
		case *ast.CommClause:
			for _, stmt := range x.Body {
				walk(stmt, d)
			}
		case *ast.FuncLit:
			walk(x.Body, d)
		case *ast.File:
			for _, decl := range x.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok {
					walk(fn.Body, d)
				}
			}
		}
	}
	walk(node, depth)
	return best
}

func analyzeGenericStatic(code string, rawLines []string, report *StaticEvidence) {
	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
			report.CommentLines++
		} else {
			report.CodeLines++
		}
	}
	words := tokenize(code)
	for _, word := range words {
		switch word {
		case "if", "else", "switch", "case", "match", "catch", "except":
			report.BranchCount++
		case "for", "while", "do":
			report.LoopCount++
		case "func", "function", "def":
			report.FunctionCount++
		}
	}
	report.CyclomaticComplexity = 1 + report.BranchCount + report.LoopCount
}

func tokenize(code string) []string {
	return strings.FieldsFunc(strings.ToLower(code), func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
	})
}
