package evaluator

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"codeeval/server/internal/domain"
)

type cTokenKind int

const (
	tokIdent cTokenKind = iota
	tokSymbol
	tokOther
)

type cToken struct {
	kind cTokenKind
	text string
	line int
}

// countCFamilyCommentAndCodeLines distinguishes comment-only lines from code lines
// while respecting multi-line /* ... */ comments and string literals.
func countCFamilyCommentAndCodeLines(rawLines []string) (commentLines, codeLines int) {
	inBlockComment := false
	for _, line := range rawLines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		hasCode := false
		hasComment := false
		inString := byte(0)
		escaped := false

		for i := 0; i < len(line); i++ {
			ch := line[i]
			if inBlockComment {
				hasComment = true
				if ch == '*' && i+1 < len(line) && line[i+1] == '/' {
					inBlockComment = false
					i++
				}
				continue
			}
			if inString != 0 {
				hasCode = true
				if escaped {
					escaped = false
				} else if ch == '\\' {
					escaped = true
				} else if ch == inString {
					inString = 0
				}
				continue
			}
			if ch == ' ' || ch == '\t' {
				continue
			}
			if ch == '/' && i+1 < len(line) && line[i+1] == '/' {
				hasComment = true
				break
			}
			if ch == '/' && i+1 < len(line) && line[i+1] == '*' {
				hasComment = true
				inBlockComment = true
				i++
				continue
			}
			if ch == '"' || ch == '\'' {
				hasCode = true
				inString = ch
				continue
			}
			hasCode = true
		}

		if hasCode {
			codeLines++
		} else if hasComment {
			commentLines++
		}
	}
	return commentLines, codeLines
}

var (
	pyDefPattern        = regexp.MustCompile(`^(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)
	pyBareExceptPattern = regexp.MustCompile(`^except\s*:`)
	pyMutableDefPattern = regexp.MustCompile(`=\s*(\[\s*\]|\{\s*\}|set\s*\(\s*\))`)
)

type pyFuncState struct {
	name       string
	indent     int
	startLine  int
	lastLine   int
	decisions  int
	maxNesting int
	baseCtrl   int
}

func analyzePythonStatic(code string, rawLines []string, report *StaticEvidence) {
	report.SyntaxChecked = true
	report.SyntaxValid = true

	var (
		inTriple       string // """ or '''
		bracketStack   []byte
		bracketLines   []int
		usesSpaces     bool
		usesTabs       bool
		ctrlStack      []int // indent levels of active control structures
		activeFuncs    []*pyFuncState
		finishedFuncs  []domain.StaticFunctionMetric
		totalDecisions int
		maxNesting     int
	)

	finalizeFunc := func(f *pyFuncState) {
		end := f.lastLine
		if end < f.startLine {
			end = f.startLine
		}
		lineCount := end - f.startLine + 1
		if lineCount > report.MaxFunctionLines {
			report.MaxFunctionLines = lineCount
		}
		finishedFuncs = append(finishedFuncs, domain.StaticFunctionMetric{
			Name:       f.name,
			StartLine:  f.startLine,
			EndLine:    end,
			LineCount:  lineCount,
			Cyclomatic: 1 + f.decisions,
			MaxNesting: f.maxNesting,
		})
	}

	for idx, raw := range rawLines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}

		if inTriple == "" && len(bracketStack) == 0 {
			leading := leadingWhitespace(raw)
			if strings.ContainsRune(leading, ' ') {
				usesSpaces = true
			}
			if strings.ContainsRune(leading, '\t') {
				usesTabs = true
			}
		}

		stripped, lineHasComment, lineHasCode, tripleEndErr := stripPythonLine(raw, &inTriple, &bracketStack, &bracketLines, lineNum)
		if tripleEndErr != "" {
			report.SyntaxValid = false
			report.SyntaxErrors = append(report.SyntaxErrors, tripleEndErr)
		}

		if lineHasCode {
			report.CodeLines++
		} else if lineHasComment {
			report.CommentLines++
			continue
		} else {
			// Docstring-only line counts as comment/documentation.
			report.CommentLines++
			continue
		}

		cleanTrimmed := strings.TrimSpace(stripped)
		if cleanTrimmed == "" {
			continue
		}

		indent := measureIndent(raw)
		if len(bracketStack) == 0 {
			// Pop functions that have ended at or before this indent level.
			for len(activeFuncs) > 0 && indent <= activeFuncs[len(activeFuncs)-1].indent {
				popped := activeFuncs[len(activeFuncs)-1]
				activeFuncs = activeFuncs[:len(activeFuncs)-1]
				finalizeFunc(popped)
			}
			// Pop control structures at or above this indent level.
			for len(ctrlStack) > 0 && indent <= ctrlStack[len(ctrlStack)-1] {
				ctrlStack = ctrlStack[:len(ctrlStack)-1]
			}
		}

		// Record active function body line coverage.
		for _, f := range activeFuncs {
			f.lastLine = lineNum
		}

		// Check function definition.
		if m := pyDefPattern.FindStringSubmatch(cleanTrimmed); len(m) == 2 {
			report.FunctionCount++
			fn := &pyFuncState{
				name:      m[1],
				indent:    indent,
				startLine: lineNum,
				lastLine:  lineNum,
				baseCtrl:  len(ctrlStack),
			}
			activeFuncs = append(activeFuncs, fn)
			if pyMutableDefPattern.MatchString(cleanTrimmed) {
				appendUnique(&report.Warnings, fmt.Sprintf("函数 %s（第 %d 行）使用了可变对象作为默认参数", fn.name, lineNum))
			}
		}

		if pyBareExceptPattern.MatchString(cleanTrimmed) {
			appendUnique(&report.Warnings, fmt.Sprintf("第 %d 行使用了裸 except:，可能屏蔽非预期异常", lineNum))
		}

		words := extractIdentifiers(cleanTrimmed)
		branches, loops, extra := 0, 0, 0
		for _, w := range words {
			switch w {
			case "if", "elif", "except":
				branches++
			case "for", "while":
				loops++
			case "and", "or":
				extra++
			}
		}
		report.BranchCount += branches
		report.LoopCount += loops
		lineDecisions := branches + loops + extra
		totalDecisions += lineDecisions

		if len(activeFuncs) > 0 {
			activeFuncs[len(activeFuncs)-1].decisions += lineDecisions
		}

		// Track control nesting headers.
		if len(words) > 0 {
			firstWord := words[0]
			if firstWord == "async" && len(words) > 1 {
				firstWord = words[1]
			}
			switch firstWord {
			case "if", "for", "while", "try", "with", "match":
				ctrlStack = append(ctrlStack, indent)
				depth := len(ctrlStack)
				if depth > maxNesting {
					maxNesting = depth
				}
				if len(activeFuncs) > 0 {
					cur := activeFuncs[len(activeFuncs)-1]
					fnDepth := depth - cur.baseCtrl
					if fnDepth > cur.maxNesting {
						cur.maxNesting = fnDepth
					}
				}
			}
		}
	}

	for len(activeFuncs) > 0 {
		popped := activeFuncs[len(activeFuncs)-1]
		activeFuncs = activeFuncs[:len(activeFuncs)-1]
		finalizeFunc(popped)
	}

	if inTriple != "" {
		report.SyntaxValid = false
		report.SyntaxErrors = append(report.SyntaxErrors, "存在未闭合的三引号字符串")
	}
	if len(bracketStack) > 0 {
		report.SyntaxValid = false
		report.SyntaxErrors = append(report.SyntaxErrors, fmt.Sprintf("第 %d 行存在未闭合的括号 '%c'", bracketLines[len(bracketLines)-1], bracketStack[len(bracketStack)-1]))
	}
	if usesSpaces && usesTabs {
		appendUnique(&report.Warnings, "Python 代码混用了 Tab 与空格缩进，可能导致缩进错误")
	}
	if !report.SyntaxValid && len(report.SyntaxErrors) > 0 {
		appendUnique(&report.Warnings, "Python 静态语法检查发现问题："+report.SyntaxErrors[0])
	}

	report.CyclomaticComplexity = 1 + totalDecisions
	report.MaxNestingDepth = maxNesting
	if len(finishedFuncs) > 30 {
		finishedFuncs = finishedFuncs[:30]
	}
	report.Functions = finishedFuncs
}

func stripPythonLine(line string, inTriple *string, bracketStack *[]byte, bracketLines *[]int, lineNum int) (clean string, hasComment, hasCode bool, syntaxErr string) {
	var b strings.Builder
	i := 0
	n := len(line)
	for i < n {
		if *inTriple != "" {
			if strings.HasPrefix(line[i:], *inTriple) {
				*inTriple = ""
				i += 3
				b.WriteByte(' ')
				continue
			}
			if line[i] == '\\' && i+1 < n {
				i += 2
				continue
			}
			i++
			continue
		}
		ch := line[i]
		if ch == '#' {
			hasComment = true
			break
		}
		if (ch == '"' || ch == '\'') && i+2 < n && line[i+1] == ch && line[i+2] == ch {
			*inTriple = line[i : i+3]
			i += 3
			b.WriteByte(' ')
			continue
		}
		if ch == '"' || ch == '\'' {
			hasCode = true
			quote := ch
			i++
			closed := false
			for i < n {
				if line[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if line[i] == quote {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed && !strings.HasSuffix(strings.TrimRight(line, " \t"), "\\") {
				syntaxErr = fmt.Sprintf("第 %d 行存在未闭合的字符串字面量", lineNum)
			}
			b.WriteByte(' ')
			continue
		}
		if ch != ' ' && ch != '\t' {
			hasCode = true
		}
		switch ch {
		case '(', '[', '{':
			*bracketStack = append(*bracketStack, ch)
			*bracketLines = append(*bracketLines, lineNum)
		case ')', ']', '}':
			if len(*bracketStack) == 0 || !matchesBracket((*bracketStack)[len(*bracketStack)-1], ch) {
				if syntaxErr == "" {
					syntaxErr = fmt.Sprintf("第 %d 行存在不匹配的闭合括号 '%c'", lineNum, ch)
				}
			} else {
				*bracketStack = (*bracketStack)[:len(*bracketStack)-1]
				*bracketLines = (*bracketLines)[:len(*bracketLines)-1]
			}
		}
		b.WriteByte(ch)
		i++
	}
	return b.String(), hasComment, hasCode, syntaxErr
}

type braceKind int

const (
	braceOther braceKind = iota
	braceType
	braceFunction
	braceControl
)

type cFuncState struct {
	name       string
	startLine  int
	braceDepth int
	decisions  int
	maxNesting int
	baseCtrl   int
}

func analyzeCFamilyStatic(lang, code string, rawLines []string, report *StaticEvidence) {
	commentLines, codeLines := countCFamilyCommentAndCodeLines(rawLines)
	report.CommentLines = commentLines
	report.CodeLines = codeLines

	report.SyntaxChecked = true
	report.SyntaxValid = true

	tokens, lexErrors := lexCFamily(lang, code)
	if len(lexErrors) > 0 {
		report.SyntaxValid = false
		report.SyntaxErrors = append(report.SyntaxErrors, lexErrors...)
	}

	// Check balanced (), [], {} across stripped tokens.
	var (
		brStack      []byte
		brLines      []int
		scopeStack   []braceKind
		ctrlDepth    int
		maxNesting   int
		totalDec     int
		activeFuncs  []*cFuncState
		finishedFns  []domain.StaticFunctionMetric
		pendingBlock braceKind
		pendingFn    string
		pendingLine  int
		parenDepth   int
		afterParen   bool
		lastIdent    string
		lastParenID  string
		lastParenLn  int
	)

	controlKeywords := map[string]bool{
		"if": true, "else": true, "for": true, "while": true, "do": true,
		"switch": true, "try": true, "catch": true, "finally": true, "synchronized": true,
	}
	typeKeywords := map[string]bool{
		"class": true, "struct": true, "interface": true, "enum": true, "namespace": true, "record": true, "union": true,
	}
	nonFunctionNames := map[string]bool{
		"if": true, "else": true, "for": true, "while": true, "do": true, "switch": true,
		"catch": true, "try": true, "finally": true, "return": true, "sizeof": true,
		"new": true, "delete": true, "throw": true, "synchronized": true, "assert": true,
		"static_assert": true, "decltype": true, "alignof": true, "noexcept": true,
	}

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]

		// Track empty catch blocks: catch (...) { }
		if tok.kind == tokIdent && tok.text == "catch" {
			if nextBrace := findNextOpeningBrace(tokens, i+1); nextBrace >= 0 && nextBrace+1 < len(tokens) && tokens[nextBrace+1].text == "}" {
				appendUnique(&report.Warnings, fmt.Sprintf("第 %d 行存在空的 catch 异常处理块，可能掩盖运行时错误", tok.line))
			}
		}

		// Track decision points.
		decDelta := 0
		if tok.kind == tokIdent {
			switch tok.text {
			case "if", "case", "catch":
				report.BranchCount++
				decDelta = 1
			case "for", "while":
				report.LoopCount++
				decDelta = 1
			}
		} else if tok.kind == tokSymbol {
			switch tok.text {
			case "&&", "||", "?":
				decDelta = 1
			}
		}
		if decDelta > 0 {
			totalDec += decDelta
			if len(activeFuncs) > 0 {
				activeFuncs[len(activeFuncs)-1].decisions += decDelta
			}
		}

		// Track brackets for syntax balance.
		if tok.kind == tokSymbol && len(tok.text) == 1 {
			ch := tok.text[0]
			switch ch {
			case '(', '[', '{':
				brStack = append(brStack, ch)
				brLines = append(brLines, tok.line)
			case ')', ']', '}':
				if len(brStack) == 0 || !matchesBracket(brStack[len(brStack)-1], ch) {
					report.SyntaxValid = false
					if len(report.SyntaxErrors) < 6 {
						report.SyntaxErrors = append(report.SyntaxErrors, fmt.Sprintf("第 %d 行存在不匹配的闭合符号 '%c'", tok.line, ch))
					}
				} else {
					brStack = brStack[:len(brStack)-1]
					brLines = brLines[:len(brLines)-1]
				}
			}
		}

		// Track structural scopes (types, functions/methods, control blocks).
		if tok.kind == tokIdent {
			if parenDepth == 0 {
				if controlKeywords[tok.text] {
					pendingBlock = braceControl
					afterParen = false
				} else if typeKeywords[tok.text] {
					pendingBlock = braceType
					afterParen = false
				}
				lastIdent = tok.text
			}
			continue
		}

		switch tok.text {
		case "(":
			if parenDepth == 0 {
				if !nonFunctionNames[lastIdent] && lastIdent != "" {
					lastParenID = lastIdent
					lastParenLn = tok.line
				} else {
					lastParenID = ""
				}
			}
			parenDepth++
		case ")":
			if parenDepth > 0 {
				parenDepth--
				if parenDepth == 0 && lastParenID != "" && pendingBlock != braceControl && pendingBlock != braceType {
					afterParen = true
					pendingFn = lastParenID
					pendingLine = lastParenLn
				}
			}
		case ";":
			if parenDepth == 0 {
				pendingBlock = braceOther
				afterParen = false
				pendingFn = ""
				lastIdent = ""
			}
		case "{":
			kind := braceOther
			if pendingBlock == braceControl {
				kind = braceControl
			} else if pendingBlock == braceType {
				kind = braceType
			} else if afterParen && pendingFn != "" && canDefineFunction(lang, scopeStack) {
				kind = braceFunction
			}

			scopeStack = append(scopeStack, kind)
			if kind == braceControl {
				ctrlDepth++
				if ctrlDepth > maxNesting {
					maxNesting = ctrlDepth
				}
				if len(activeFuncs) > 0 {
					cur := activeFuncs[len(activeFuncs)-1]
					fnDepth := ctrlDepth - cur.baseCtrl
					if fnDepth > cur.maxNesting {
						cur.maxNesting = fnDepth
					}
				}
			} else if kind == braceFunction {
				report.FunctionCount++
				activeFuncs = append(activeFuncs, &cFuncState{
					name:       pendingFn,
					startLine:  pendingLine,
					braceDepth: len(scopeStack),
					baseCtrl:   ctrlDepth,
				})
			}

			pendingBlock = braceOther
			afterParen = false
			pendingFn = ""
			lastIdent = ""
		case "}":
			if len(scopeStack) > 0 {
				closingDepth := len(scopeStack)
				closed := scopeStack[closingDepth-1]
				scopeStack = scopeStack[:closingDepth-1]
				if closed == braceControl && ctrlDepth > 0 {
					ctrlDepth--
				}
				if closed == braceFunction && len(activeFuncs) > 0 && activeFuncs[len(activeFuncs)-1].braceDepth == closingDepth {
					fn := activeFuncs[len(activeFuncs)-1]
					activeFuncs = activeFuncs[:len(activeFuncs)-1]
					endLine := tok.line
					if endLine < fn.startLine {
						endLine = fn.startLine
					}
					lineCount := endLine - fn.startLine + 1
					if lineCount > report.MaxFunctionLines {
						report.MaxFunctionLines = lineCount
					}
					finishedFns = append(finishedFns, domain.StaticFunctionMetric{
						Name:       fn.name,
						StartLine:  fn.startLine,
						EndLine:    endLine,
						LineCount:  lineCount,
						Cyclomatic: 1 + fn.decisions,
						MaxNesting: fn.maxNesting,
					})
				}
			}
			pendingBlock = braceOther
			afterParen = false
			pendingFn = ""
			lastIdent = ""
		}
	}

	if len(brStack) > 0 {
		report.SyntaxValid = false
		report.SyntaxErrors = append(report.SyntaxErrors, fmt.Sprintf("第 %d 行存在未闭合的符号 '%c'", brLines[len(brLines)-1], brStack[len(brStack)-1]))
	}
	if !report.SyntaxValid && len(report.SyntaxErrors) > 0 {
		appendUnique(&report.Warnings, fmt.Sprintf("%s 静态语法检查发现问题：%s", strings.ToUpper(lang), report.SyntaxErrors[0]))
	}

	// Language-specific unsafe API checks on stripped tokens.
	if lang == "cpp" {
		for i := 0; i+1 < len(tokens); i++ {
			if tokens[i].kind == tokIdent && tokens[i+1].text == "(" {
				switch tokens[i].text {
				case "gets", "strcpy", "strcat", "sprintf":
					appendUnique(&report.Warnings, fmt.Sprintf("第 %d 行调用了不安全的 C 字符串函数 %s()，存在缓冲区溢出风险", tokens[i].line, tokens[i].text))
				}
			}
		}
	} else if lang == "java" {
		if strings.Contains(code, "Runtime.getRuntime().exec(") {
			appendUnique(&report.Warnings, "检测到 Runtime.getRuntime().exec() 系统命令调用，需要人工检查安全性")
		}
	}

	report.CyclomaticComplexity = 1 + totalDec
	report.MaxNestingDepth = maxNesting
	if len(finishedFns) > 30 {
		finishedFns = finishedFns[:30]
	}
	report.Functions = finishedFns
}

func canDefineFunction(lang string, scopes []braceKind) bool {
	// Never treat blocks inside an active function body as a new top-level function.
	for _, s := range scopes {
		if s == braceFunction {
			return false
		}
	}
	if lang == "java" {
		// In Java, methods live inside a class/interface/enum/record body.
		return len(scopes) > 0
	}
	return true
}

func findNextOpeningBrace(tokens []cToken, start int) int {
	paren := 0
	for i := start; i < len(tokens) && i < start+40; i++ {
		switch tokens[i].text {
		case "(":
			paren++
		case ")":
			if paren > 0 {
				paren--
			}
		case "{":
			if paren == 0 {
				return i
			}
		case ";":
			if paren == 0 {
				return -1
			}
		}
	}
	return -1
}

func lexCFamily(lang, code string) ([]cToken, []string) {
	tokens := make([]cToken, 0, len(code)/6)
	var lexErrors []string
	line := 1
	n := len(code)
	i := 0
	for i < n {
		ch := code[i]
		if ch == '\n' {
			line++
			i++
			continue
		}
		if ch == ' ' || ch == '\t' || ch == '\r' {
			i++
			continue
		}
		// Preprocessor directive in C++ (skip line except newlines).
		if lang == "cpp" && ch == '#' {
			for i < n && code[i] != '\n' {
				if code[i] == '\\' && i+1 < n && code[i+1] == '\n' {
					line++
					i += 2
					continue
				}
				i++
			}
			continue
		}
		// Line comment //
		if ch == '/' && i+1 < n && code[i+1] == '/' {
			for i < n && code[i] != '\n' {
				i++
			}
			continue
		}
		// Block comment /* ... */
		if ch == '/' && i+1 < n && code[i+1] == '*' {
			startLine := line
			i += 2
			closed := false
			for i+1 < n {
				if code[i] == '\n' {
					line++
				}
				if code[i] == '*' && code[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				lexErrors = append(lexErrors, fmt.Sprintf("第 %d 行存在未闭合的多行注释 /*", startLine))
				break
			}
			continue
		}
		// C++ raw string R"delim(...)delim"
		if lang == "cpp" && ch == 'R' && i+1 < n && code[i+1] == '"' {
			startLine := line
			j := i + 2
			for j < n && code[j] != '(' && code[j] != '\n' && j-(i+2) <= 16 {
				j++
			}
			if j < n && code[j] == '(' {
				delim := ")" + code[i+2:j] + "\""
				i = j + 1
				closed := false
				for i < n {
					if strings.HasPrefix(code[i:], delim) {
						i += len(delim)
						closed = true
						break
					}
					if code[i] == '\n' {
						line++
					}
					i++
				}
				if !closed {
					lexErrors = append(lexErrors, fmt.Sprintf("第 %d 行存在未闭合的 C++ 原始字符串字面量", startLine))
					break
				}
				continue
			}
		}
		// Java text block """ ... """
		if lang == "java" && ch == '"' && i+2 < n && code[i+1] == '"' && code[i+2] == '"' {
			startLine := line
			i += 3
			closed := false
			for i+2 < n {
				if code[i] == '\\' && i+1 < n {
					if code[i+1] == '\n' {
						line++
					}
					i += 2
					continue
				}
				if code[i] == '"' && code[i+1] == '"' && code[i+2] == '"' {
					i += 3
					closed = true
					break
				}
				if code[i] == '\n' {
					line++
				}
				i++
			}
			if !closed {
				lexErrors = append(lexErrors, fmt.Sprintf("第 %d 行存在未闭合的 Java 文本块 \"\"\"", startLine))
				break
			}
			continue
		}
		// Single or double quoted string/char literal
		if ch == '"' || ch == '\'' {
			startLine := line
			quote := ch
			i++
			closed := false
			for i < n {
				if code[i] == '\\' && i+1 < n {
					if code[i+1] == '\n' {
						line++
					}
					i += 2
					continue
				}
				if code[i] == '\n' {
					break
				}
				if code[i] == quote {
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				lexErrors = append(lexErrors, fmt.Sprintf("第 %d 行存在未闭合的字符串或字符字面量", startLine))
			}
			continue
		}
		// Identifier / keyword
		if isIdentStart(ch) {
			start := i
			for i < n && isIdentPart(code[i]) {
				i++
			}
			tokens = append(tokens, cToken{kind: tokIdent, text: code[start:i], line: line})
			continue
		}
		// Two-char operators
		if i+1 < n {
			two := code[i : i+2]
			if two == "&&" || two == "||" || two == "::" || two == "->" {
				tokens = append(tokens, cToken{kind: tokSymbol, text: two, line: line})
				i += 2
				continue
			}
		}
		// Single-char structural symbols
		switch ch {
		case '(', ')', '[', ']', '{', '}', ';', ',', '?', ':':
			tokens = append(tokens, cToken{kind: tokSymbol, text: string(ch), line: line})
		default:
			tokens = append(tokens, cToken{kind: tokOther, text: string(ch), line: line})
		}
		i++
	}
	return tokens, lexErrors
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || ch == '$'
}

func isIdentPart(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9')
}

func matchesBracket(open, close byte) bool {
	return (open == '(' && close == ')') || (open == '[' && close == ']') || (open == '{' && close == '}')
}

func leadingWhitespace(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[:i]
}

func measureIndent(s string) int {
	width := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ' ' {
			width++
		} else if s[i] == '\t' {
			width += 4
		} else {
			break
		}
	}
	return width
}

func extractIdentifiers(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_')
	})
}
