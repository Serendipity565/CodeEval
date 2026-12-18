package protocol

type TestCase struct {
	Name      string `json:"name"`
	Input     string `json:"input"`
	Expected  string `json:"expected"`
	Hidden    bool   `json:"hidden"`
	Weight    int    `json:"weight"`
	TimeoutMS int    `json:"timeoutMs"`
}
type Request struct {
	Language string     `json:"language"`
	Code     string     `json:"code"`
	Tests    []TestCase `json:"tests"`
}
type TestResult struct {
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	Actual     string `json:"actual,omitempty"`
	ExitCode   int    `json:"exitCode"`
	DurationMS int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
}
type StaticFunctionMetric struct {
	Name       string `json:"name"`
	StartLine  int    `json:"startLine"`
	EndLine    int    `json:"endLine"`
	LineCount  int    `json:"lineCount"`
	Cyclomatic int    `json:"cyclomatic"`
	MaxNesting int    `json:"maxNesting"`
}
type StaticDiagnostics struct {
	Tool                 string                 `json:"tool,omitempty"`
	SyntaxChecked        bool                   `json:"syntaxChecked,omitempty"`
	SyntaxValid          bool                   `json:"syntaxValid,omitempty"`
	SyntaxErrors         []string               `json:"syntaxErrors,omitempty"`
	CompilerWarnings     []string               `json:"compilerWarnings,omitempty"`
	Warnings             []string               `json:"warnings,omitempty"`
	FunctionCount        int                    `json:"functionCount,omitempty"`
	BranchCount          int                    `json:"branchCount,omitempty"`
	LoopCount            int                    `json:"loopCount,omitempty"`
	CyclomaticComplexity int                    `json:"cyclomaticComplexity,omitempty"`
	MaxNestingDepth      int                    `json:"maxNestingDepth,omitempty"`
	MaxFunctionLines     int                    `json:"maxFunctionLines,omitempty"`
	Functions            []StaticFunctionMetric `json:"functions,omitempty"`
}
type Response struct {
	Language     string             `json:"language"`
	CompileOK    bool               `json:"compileOk"`
	CompileError string             `json:"compileError,omitempty"`
	Passed       int                `json:"passed"`
	Total        int                `json:"total"`
	PassedWeight int                `json:"passedWeight"`
	TotalWeight  int                `json:"totalWeight"`
	Results      []TestResult       `json:"results"`
	Static       *StaticDiagnostics `json:"static,omitempty"`
}
