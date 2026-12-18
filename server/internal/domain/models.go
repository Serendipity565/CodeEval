package domain

import (
	"encoding/json"
	"time"
)

type RubricItem struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Weight      int    `json:"weight"`
}
type TestCase struct {
	Name      string `json:"name"`
	Input     string `json:"input"`
	Expected  string `json:"expected"`
	Hidden    bool   `json:"hidden"`
	Weight    int    `json:"weight"`
	TimeoutMS int    `json:"timeoutMs"`
}
type TestResult struct {
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	Hidden     bool   `json:"hidden"`
	Input      string `json:"input,omitempty"`
	Expected   string `json:"expected,omitempty"`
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
type StaticEvidence struct {
	Language             string                 `json:"language"`
	Analyzer             string                 `json:"analyzer,omitempty"`
	TotalLines           int                    `json:"totalLines"`
	NonEmptyLines        int                    `json:"nonEmptyLines"`
	CodeLines            int                    `json:"codeLines"`
	CommentLines         int                    `json:"commentLines"`
	CommentRatio         float64                `json:"commentRatio"`
	MaxLineLength        int                    `json:"maxLineLength"`
	BranchCount          int                    `json:"branchCount"`
	LoopCount            int                    `json:"loopCount"`
	FunctionHints        int                    `json:"functionHints"`
	FunctionCount        int                    `json:"functionCount"`
	CyclomaticHint       int                    `json:"cyclomaticHint"`
	CyclomaticComplexity int                    `json:"cyclomaticComplexity"`
	MaxNestingDepth      int                    `json:"maxNestingDepth"`
	MaxFunctionLines     int                    `json:"maxFunctionLines"`
	Functions            []StaticFunctionMetric `json:"functions,omitempty"`
	SyntaxChecked        bool                   `json:"syntaxChecked"`
	SyntaxValid          bool                   `json:"syntaxValid"`
	SyntaxErrors         []string               `json:"syntaxErrors"`
	CompilerWarnings     []string               `json:"compilerWarnings,omitempty"`
	Warnings             []string               `json:"warnings"`
	Limitations          []string               `json:"limitations"`
}

func (s StaticEvidence) JSON() string {
	b, _ := json.Marshal(s)
	return string(b)
}

type ExecutionEvidence struct {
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
type Course struct {
	ID              string `json:"id"`
	TeacherID       string `json:"teacherId"`
	TeacherName     string `json:"teacherName"`
	Title           string `json:"title"`
	Description     string `json:"description"`
	StudentCount    int64  `json:"studentCount"`
	AssignmentCount int64  `json:"assignmentCount"`
	Enrolled        bool   `json:"enrolled"`
}
type CourseStudent struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Username   string    `json:"username"`
	EnrolledAt time.Time `json:"enrolledAt"`
}
type AssignmentStudent struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Username         string     `json:"username"`
	SubmissionCount  int64      `json:"submissionCount"`
	SubmissionID     string     `json:"submissionId,omitempty"`
	SubmittedAt      *time.Time `json:"submittedAt,omitempty"`
	SubmissionStatus string     `json:"submissionStatus,omitempty"`
	Score            *int       `json:"score,omitempty"`
	MaxScore         *int       `json:"maxScore,omitempty"`
	HasEvaluation    bool       `json:"hasEvaluation,omitempty"`
}
type Assignment struct {
	CourseID          string   `json:"courseId"`
	CourseTitle       string   `json:"courseTitle"`
	ExpectedStudents  int64    `json:"expectedStudents"`
	SubmittedStudents int64    `json:"submittedStudents"`
	SubmissionRate    *float64 `json:"submissionRate"`

	ID                   string       `json:"id"`
	TeacherID            string       `json:"teacherId"`
	TeacherName          string       `json:"teacherName"`
	Title                string       `json:"title"`
	Status               string       `json:"status"`
	MaxSubmissions       int          `json:"maxSubmissions"`
	Language             string       `json:"language"`
	Description          string       `json:"description"`
	DueAt                time.Time    `json:"dueAt"`
	Rubric               []RubricItem `json:"rubric"`
	TestCases            []TestCase   `json:"-"`
	PublicTestCases      []TestCase   `json:"testCases"`
	HasHiddenTests       bool         `json:"hasHiddenTests"`
	LLMEvaluationEnabled bool         `json:"llmEvaluationEnabled"`
	StarterCode          string       `json:"starterCode,omitempty"`
	ReferenceSolution    string       `json:"-"`
	KnowledgeBase        string       `json:"-"`
	HasReferenceMaterial bool         `json:"hasReferenceMaterial"`
}

type AnalysisFinding struct {
	Category    string `json:"category"`
	Severity    string `json:"severity"`
	Location    string `json:"location"`
	Evidence    string `json:"evidence"`
	Explanation string `json:"explanation"`
}
type IssueResolution struct {
	Issue    string `json:"issue"`
	Status   string `json:"status"`
	Evidence string `json:"evidence"`
}
type DimensionScore struct {
	Key          string  `json:"key"`
	Name         string  `json:"name"`
	Criterion    string  `json:"criterion"`
	Score        int     `json:"score"`
	Unscored     bool    `json:"unscored"`
	MaxScore     int     `json:"maxScore"`
	Evidence     string  `json:"evidence"`
	Suggestion   string  `json:"suggestion"`
	Confidence   float64 `json:"confidence"`
	Verified     bool    `json:"verified"`
	EvidenceType string  `json:"evidenceType"`
}
type Evaluation struct {
	Total              int                `json:"total"`
	Incomplete         bool               `json:"incomplete"`
	DurationMS         int64              `json:"durationMs,omitempty"`
	MaxTotal           int                `json:"maxTotal"`
	Status             string             `json:"status"`
	Summary            string             `json:"summary"`
	Strengths          []string           `json:"strengths"`
	Issues             []string           `json:"issues"`
	Improvements       []string           `json:"improvements"`
	Dimensions         []DimensionScore   `json:"dimensions"`
	ReviewedAt         time.Time          `json:"reviewedAt"`
	Provider           string             `json:"provider"`
	Model              string             `json:"model,omitempty"`
	Confidence         float64            `json:"confidence"`
	Verified           bool               `json:"verified"`
	EvidenceType       string             `json:"evidenceType"`
	Analysis           []AnalysisFinding  `json:"analysis"`
	IssueResolutions   []IssueResolution  `json:"issueResolutions,omitempty"`
	PromptVersion      string             `json:"promptVersion"`
	EvaluatorVersion   string             `json:"evaluatorVersion"`
	CalibrationVersion int                `json:"calibrationVersion,omitempty"`
	ModelCalls         int                `json:"modelCalls"`
	ContextSources     []string           `json:"contextSources,omitempty"`
	Execution          *ExecutionEvidence `json:"execution,omitempty"`
	Static             *StaticEvidence    `json:"static,omitempty"`
}
type Submission struct {
	ID           string      `json:"id"`
	AssignmentID string      `json:"assignmentId"`
	StudentName  string      `json:"studentName"`
	StudentID    string      `json:"studentId"`
	Code         string      `json:"code"`
	Status       string      `json:"status"`
	Progress     int         `json:"progress"`
	SubmittedAt  time.Time   `json:"submittedAt"`
	Evaluation   *Evaluation `json:"evaluation,omitempty"`
	Review       *Review     `json:"review,omitempty"`
}
