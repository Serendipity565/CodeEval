package api

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"codeeval/server/internal/auth"
	"codeeval/server/internal/config"
	"codeeval/server/internal/domain"
	"codeeval/server/internal/evaluator"
	"codeeval/server/internal/store"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type Handler struct {
	store                 *store.MySQLStore
	auth                  auth.Service
	evaluator             *evaluator.Service
	supportedLanguages    map[string]bool
	supportedLanguageList []string
	maxWorkers            int
	pollInterval          time.Duration
	jobTimeout            time.Duration
	maxAttempts           int
	evaluationWake        chan struct{}
}
type identity struct {
	ID         uint
	Role, Name string
}

func New(s *store.MySQLStore, authService auth.Service, evaluationService *evaluator.Service, cfg config.Config) *Handler {
	if evaluationService != nil && s != nil {
		evaluationService.SetAISampleStore(s)
		evaluationService.SetCalibrationStore(s)
	}
	languages := make(map[string]bool, len(cfg.Sandbox.SupportedLanguages))
	for _, language := range cfg.Sandbox.SupportedLanguages {
		languages[strings.ToLower(strings.TrimSpace(language))] = true
	}
	return &Handler{store: s, auth: authService, evaluator: evaluationService, supportedLanguages: languages, supportedLanguageList: append([]string(nil), cfg.Sandbox.SupportedLanguages...), maxWorkers: cfg.Sandbox.MaxConcurrentSandboxes, pollInterval: time.Duration(cfg.Sandbox.QueuePollIntervalMS) * time.Millisecond, jobTimeout: time.Duration(cfg.Sandbox.JobTimeoutSeconds) * time.Second, maxAttempts: cfg.Sandbox.MaxAttempts, evaluationWake: make(chan struct{}, cfg.Sandbox.MaxConcurrentSandboxes)}
}
func (h *Handler) Register(r *gin.RouterGroup) {
	r.POST("/auth/login", h.login)
	r.POST("/auth/register", h.register)
	secured := r.Group("", h.requireAuth)
	secured.GET("/me", h.me)
	secured.GET("/courses", h.courses)
	secured.GET("/courses/:id/students", h.requireRole("teacher"), h.courseStudents)
	secured.GET("/courses/:id/analytics", h.requireRole("teacher"), h.courseAnalytics)
	secured.GET("/courses/:id/export", h.requireRole("teacher"), h.exportCourseGrades)
	secured.POST("/courses", h.requireRole("teacher"), h.createCourse)
	secured.POST("/courses/:id/enroll", h.requireRole("student"), h.enrollCourse)
	secured.GET("/assignments/:id/students", h.requireRole("teacher"), h.assignmentStudents)
	secured.GET("/assignments/:id/analytics", h.requireRole("teacher"), h.assignmentAnalytics)
	secured.GET("/assignments/:id/export", h.requireRole("teacher"), h.exportAssignmentGrades)
	secured.GET("/assignments", h.assignments)
	secured.GET("/assignments/:id", h.assignment)
	secured.POST("/assignments/:id/similarity", h.requireRole("teacher"), h.assignmentSimilarity)
	secured.GET("/assignments/:id/ai-detection", h.requireRole("teacher"), h.savedAssignmentAIDetection)
	secured.GET("/assignments/:id/ai-detection/options", h.requireRole("teacher"), h.assignmentAIDetectionOptions)
	secured.POST("/assignments/:id/ai-detection", h.requireRole("teacher"), h.assignmentAIDetection)
	secured.GET("/assignments/:id/ai-samples", h.requireRole("teacher"), h.readAssignmentAISamples)
	secured.POST("/assignments/:id/ai-samples", h.requireRole("teacher"), h.generateAssignmentAISamples)
	secured.GET("/assignments/:id/calibration", h.requireRole("teacher"), h.listCalibrationMemories)
	secured.POST("/assignments/:id/calibration/reflect", h.requireRole("teacher"), h.reflectCalibrationMemory)
	secured.POST("/assignments/:id/calibration/:memoryId/activate", h.requireRole("teacher"), h.activateCalibrationMemory)
	secured.POST("/assignments/:id/calibration/:memoryId/archive", h.requireRole("teacher"), h.archiveCalibrationMemory)
	secured.GET("/submissions", h.submissions)
	secured.GET("/submissions/:id/assessment", h.requireRole("teacher"), h.submissionAssessment)
	secured.POST("/submissions/:id/reviews", h.requireRole("teacher"), h.createReview)
	secured.GET("/dashboard", h.dashboard)
	secured.GET("/capabilities", h.capabilities)
	secured.POST("/assignments", h.requireRole("teacher"), h.createAssignment)
	secured.PUT("/assignments/:id", h.requireRole("teacher"), h.updateAssignment)
	secured.POST("/assignments/generate-tests", h.requireRole("teacher"), h.generateTests)
	secured.PATCH("/assignments/:id/status", h.requireRole("teacher"), h.updateAssignmentStatus)
	secured.PATCH("/assignments/:id/max-submissions", h.requireRole("teacher"), h.updateAssignmentMaxSubmissions)
	secured.POST("/submissions", h.requireRole("student"), h.createSubmission)
}

var usernamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{2,31}$`)

type registrationInput struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Password    string `json:"password"`
	Role        string `json:"role"`
}

func validateRegistration(in *registrationInput) string {
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	in.DisplayName = strings.TrimSpace(in.DisplayName)
	in.Role = strings.ToLower(strings.TrimSpace(in.Role))
	if !usernamePattern.MatchString(in.Username) {
		return "账号需为 3-32 位字母、数字、点、下划线或连字符，并以字母或数字开头"
	}
	if length := utf8.RuneCountInString(in.DisplayName); length < 2 || length > 30 {
		return "姓名需为 2-30 个字符"
	}
	if len(in.Password) < 8 || len(in.Password) > 72 {
		return "密码需为 8-72 个字符"
	}
	if in.Role != "teacher" && in.Role != "student" {
		return "请选择教师或学生身份"
	}
	return ""
}

func (h *Handler) register(c *gin.Context) {
	var in registrationInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "注册信息格式不正确"})
		return
	}
	if message := validateRegistration(&in); message != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": message})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		serverError(c, err)
		return
	}
	u := store.User{Username: in.Username, DisplayName: in.DisplayName, PasswordHash: string(hash), Role: in.Role}
	if err := h.store.CreateUser(&u); errors.Is(err, store.ErrUsernameTaken) {
		c.JSON(http.StatusConflict, gin.H{"error": "该账号已被注册"})
		return
	} else if err != nil {
		serverError(c, err)
		return
	}
	token, err := h.auth.Issue(u.ID, u.Role, u.DisplayName)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"accessToken": token, "user": gin.H{"id": u.ID, "username": u.Username, "displayName": u.DisplayName, "role": u.Role}})
}

func (h *Handler) generateTests(c *gin.Context) {
	var in struct {
		Title       string `json:"title"`
		Language    string `json:"language"`
		Description string `json:"description"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || !h.supportedLanguages[strings.ToLower(strings.TrimSpace(in.Language))] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid title, description and supported language are required"})
		return
	}
	tests, err := h.evaluator.GenerateTestCases(c.Request.Context(), in.Title, in.Language, in.Description, "")
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"testCases": tests})
}
func (h *Handler) capabilities(c *gin.Context) {
	c.JSON(200, gin.H{"supportedLanguages": h.supportedLanguageList, "maxConcurrentEvaluations": h.maxWorkers})
}
func (h *Handler) login(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.Username == "" || in.Password == "" {
		c.JSON(400, gin.H{"error": "username and password are required"})
		return
	}
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	u, err := h.store.FindUser(in.Username)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.Password)) != nil {
		c.JSON(401, gin.H{"error": "账号或密码错误"})
		return
	}
	token, err := h.auth.Issue(u.ID, u.Role, u.DisplayName)
	if err != nil {
		c.JSON(500, gin.H{"error": "failed to issue token"})
		return
	}
	c.JSON(200, gin.H{"accessToken": token, "user": gin.H{"id": u.ID, "username": u.Username, "displayName": u.DisplayName, "role": u.Role}})
}
func (h *Handler) requireAuth(c *gin.Context) {
	raw := strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
	if raw == "" {
		c.JSON(401, gin.H{"error": "missing bearer token"})
		c.Abort()
		return
	}
	claims, err := h.auth.Parse(raw)
	if err != nil {
		c.JSON(401, gin.H{"error": "invalid or expired token"})
		c.Abort()
		return
	}
	c.Set("identity", identity{claims.UserID, claims.Role, claims.Name})
	c.Next()
}
func (h *Handler) requireRole(role string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if current(c).Role != role {
			c.JSON(403, gin.H{"error": "insufficient role"})
			c.Abort()
			return
		}
		c.Next()
	}
}
func current(c *gin.Context) identity { v, _ := c.Get("identity"); return v.(identity) }
func (h *Handler) me(c *gin.Context) {
	i := current(c)
	c.JSON(200, gin.H{"id": i.ID, "displayName": i.Name, "role": i.Role})
}
func (h *Handler) assignments(c *gin.Context) {
	items, err := h.store.AssignmentsFor(current(c).ID, current(c).Role)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(200, items)
}
func (h *Handler) assignment(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(400, gin.H{"error": "invalid assignment id"})
		return
	}
	a, err := h.store.Assignment(uint(id))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(404, gin.H{"error": "assignment not found"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	if !h.canAccessAssignment(c, a) {
		if !c.Writer.Written() {
			c.JSON(404, gin.H{"error": "作业不存在或尚未选课"})
		}
		return
	}
	if err := h.store.PopulateAssignmentCourse(&a); err != nil {
		serverError(c, err)
		return
	}
	if current(c).Role == "teacher" && a.TeacherID == strconv.FormatUint(uint64(current(c).ID), 10) {
		c.JSON(200, gin.H{
			"id": a.ID, "teacherId": a.TeacherID, "teacherName": a.TeacherName,
			"courseId": a.CourseID, "courseTitle": a.CourseTitle, "expectedStudents": a.ExpectedStudents, "submittedStudents": a.SubmittedStudents, "submissionRate": a.SubmissionRate,
			"title": a.Title, "status": a.Status, "maxSubmissions": a.MaxSubmissions,
			"language": a.Language, "description": a.Description, "dueAt": a.DueAt,
			"rubric": a.Rubric, "testCases": a.TestCases,
			"llmEvaluationEnabled": a.LLMEvaluationEnabled,
			"referenceSolution":    a.ReferenceSolution, "knowledgeBase": a.KnowledgeBase,
			"starterCode":    a.StarterCode,
			"hasHiddenTests": a.HasHiddenTests, "hasReferenceMaterial": a.HasReferenceMaterial,
		})
		return
	}
	c.JSON(200, a)
}

type assignmentInput struct {
	CourseID             string              `json:"courseId"`
	Title                string              `json:"title"`
	Language             string              `json:"language"`
	Description          string              `json:"description"`
	Status               string              `json:"status"`
	MaxSubmissions       int                 `json:"maxSubmissions"`
	DueAt                time.Time           `json:"dueAt"`
	Rubric               []domain.RubricItem `json:"rubric"`
	LLMEvaluationEnabled bool                `json:"llmEvaluationEnabled"`
	ReferenceSolution    string              `json:"referenceSolution"`
	StarterCode          *string             `json:"starterCode"`
	KnowledgeBase        string              `json:"knowledgeBase"`
	TestCases            []domain.TestCase   `json:"testCases"`
}

func (in assignmentInput) starterCodeOr(previous string) string {
	if in.StarterCode == nil {
		return previous
	}
	return *in.StarterCode
}

func (h *Handler) validateAssignmentInput(in assignmentInput) string {
	if len(in.starterCodeOr("")) > 64000 {
		return "参考代码框架最多 64000 字节"
	}
	if strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Language) == "" || in.DueAt.IsZero() || !validAssignmentStatus(in.Status) || in.MaxSubmissions < 1 || in.MaxSubmissions > 100 || !validRubric(in.Rubric) {
		return "title, language, due date, 1-100 submissions and a 100-point rubric are required"
	}
	if !h.supportedLanguages[strings.ToLower(strings.TrimSpace(in.Language))] {
		return "language is not enabled by sandbox.supported_languages"
	}
	if len([]byte(in.ReferenceSolution))+len([]byte(in.KnowledgeBase)) > 200000 {
		return "reference material exceeds 200000 bytes"
	}
	if !validTestCases(in.TestCases) {
		return "test cases require unique names, positive weights and 100-10000ms timeout"
	}
	return ""
}
func (h *Handler) createAssignment(c *gin.Context) {
	var in assignmentInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "invalid assignment data"})
		return
	}
	if message := h.validateAssignmentInput(in); message != "" {
		c.JSON(400, gin.H{"error": message})
		return
	}
	courseID, parseErr := strconv.ParseUint(in.CourseID, 10, 64)
	if parseErr != nil || courseID == 0 {
		c.JSON(400, gin.H{"error": "请选择有效的所属课程"})
		return
	}
	owns, err := h.store.OwnsCourse(uint(courseID), current(c).ID)
	if err != nil {
		serverError(c, err)
		return
	}
	if !owns {
		c.JSON(404, gin.H{"error": "课程不存在或无权发布作业"})
		return
	}
	a, err := h.store.CreateAssignment(current(c).ID, domain.Assignment{CourseID: in.CourseID, Title: in.Title, Language: in.Language, Description: in.Description, StarterCode: in.starterCodeOr(""), Status: in.Status, MaxSubmissions: in.MaxSubmissions, DueAt: in.DueAt, Rubric: in.Rubric, TestCases: in.TestCases, LLMEvaluationEnabled: in.LLMEvaluationEnabled, ReferenceSolution: in.ReferenceSolution, KnowledgeBase: in.KnowledgeBase})
	if err != nil {
		serverError(c, err)
		return
	}
	if err := h.store.PopulateAssignmentCourse(&a); err != nil {
		serverError(c, err)
		return
	}
	c.JSON(201, a)
}

func (h *Handler) updateAssignment(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	var in assignmentInput
	if err != nil || c.ShouldBindJSON(&in) != nil {
		c.JSON(400, gin.H{"error": "invalid assignment data"})
		return
	}
	if message := h.validateAssignmentInput(in); message != "" {
		c.JSON(400, gin.H{"error": message})
		return
	}
	existing, err := h.store.Assignment(uint(id))
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && existing.TeacherID != strconv.FormatUint(uint64(current(c).ID), 10)) {
		c.JSON(404, gin.H{"error": "assignment not found"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	if in.Title != existing.Title || in.Language != existing.Language {
		c.JSON(400, gin.H{"error": "assignment title and language cannot be changed"})
		return
	}
	a := domain.Assignment{CourseID: existing.CourseID, Title: in.Title, Language: in.Language, Description: in.Description, StarterCode: in.starterCodeOr(existing.StarterCode), Status: in.Status, MaxSubmissions: in.MaxSubmissions, DueAt: in.DueAt, Rubric: in.Rubric, TestCases: in.TestCases, LLMEvaluationEnabled: in.LLMEvaluationEnabled, ReferenceSolution: in.ReferenceSolution, KnowledgeBase: in.KnowledgeBase}
	updated, err := h.store.UpdateAssignment(uint(id), current(c).ID, a)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(404, gin.H{"error": "assignment not found"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	if err := h.store.PopulateAssignmentCourse(&updated); err != nil {
		serverError(c, err)
		return
	}
	c.JSON(200, updated)
}

func validTestCases(items []domain.TestCase) bool {
	if len(items) > 100 {
		return false
	}
	names := map[string]bool{}
	for _, item := range items {
		name := strings.TrimSpace(item.Name)
		if name == "" || names[name] || item.Weight < 1 || item.Weight > 100 || item.TimeoutMS < 100 || item.TimeoutMS > 10000 {
			return false
		}
		names[name] = true
	}
	return true
}
func (h *Handler) updateAssignmentStatus(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	var in struct {
		Status string `json:"status"`
	}
	if err != nil || c.ShouldBindJSON(&in) != nil || !validAssignmentStatus(in.Status) {
		c.JSON(400, gin.H{"error": "status must be open or closed"})
		return
	}
	if err = h.store.UpdateAssignmentStatus(uint(id), current(c).ID, in.Status); errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(404, gin.H{"error": "assignment not found"})
		return
	} else if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(200, gin.H{"id": c.Param("id"), "status": in.Status})
}
func (h *Handler) updateAssignmentMaxSubmissions(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	var in struct {
		MaxSubmissions int `json:"maxSubmissions"`
	}
	if err != nil || c.ShouldBindJSON(&in) != nil || in.MaxSubmissions < 1 || in.MaxSubmissions > 100 {
		c.JSON(400, gin.H{"error": "maxSubmissions must be between 1 and 100"})
		return
	}
	if err = h.store.UpdateAssignmentMaxSubmissions(uint(id), current(c).ID, in.MaxSubmissions); errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(404, gin.H{"error": "assignment not found"})
		return
	} else if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(200, gin.H{"id": c.Param("id"), "maxSubmissions": in.MaxSubmissions})
}
func (h *Handler) submissions(c *gin.Context) {
	i := current(c)
	items, err := h.store.ListSubmissions(i.ID, i.Role)
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(200, items)
}
func (h *Handler) createSubmission(c *gin.Context) {
	var in struct {
		AssignmentID string `json:"assignmentId"`
		Code         string `json:"code"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || in.AssignmentID == "" || in.Code == "" {
		c.JSON(400, gin.H{"error": "assignmentId and code are required"})
		return
	}
	id, err := strconv.ParseUint(in.AssignmentID, 10, 64)
	if err != nil {
		c.JSON(400, gin.H{"error": "invalid assignment id"})
		return
	}
	a, err := h.store.Assignment(uint(id))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(404, gin.H{"error": "assignment not found"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	if !h.canAccessAssignment(c, a) {
		if !c.Writer.Written() {
			c.JSON(403, gin.H{"error": "请先选择该作业所属课程"})
		}
		return
	}
	if a.Status != "open" {
		c.JSON(http.StatusConflict, gin.H{"error": "该作业当前未开放提交"})
		return
	}
	if domain.SubmissionDeadlinePassed(a.DueAt, time.Now()) {
		c.JSON(http.StatusConflict, gin.H{"error": store.ErrSubmissionDeadlinePassed.Error()})
		return
	}
	if !h.supportedLanguages[strings.ToLower(strings.TrimSpace(a.Language))] {
		c.JSON(http.StatusConflict, gin.H{"error": "该作业语言当前未在服务器配置中启用"})
		return
	}
	if err := validateProgramEntrypoint(a.Language, in.Code); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	count, err := h.store.SubmissionCount(current(c).ID, uint(id))
	if err != nil {
		serverError(c, err)
		return
	}
	if count >= int64(a.MaxSubmissions) {
		c.JSON(http.StatusConflict, gin.H{"error": "已达到该作业的提交次数上限", "submitted": count, "limit": a.MaxSubmissions})
		return
	}
	sub := domain.Submission{AssignmentID: in.AssignmentID, StudentName: current(c).Name, Code: in.Code, Status: "queued", Progress: 10, SubmittedAt: time.Now()}
	sub, err = h.store.CreateSubmissionWithJob(current(c).ID, sub)
	if errors.Is(err, store.ErrSubmissionDeadlinePassed) {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	h.signalEvaluationWorkers()
	c.JSON(http.StatusAccepted, sub)
}

var (
	javaClassPattern = regexp.MustCompile(`(?m)\bclass\s+Main\b`)
	javaMainPattern  = regexp.MustCompile(`(?m)\bpublic\s+static\s+void\s+main\s*\(`)
	cppMainPattern   = regexp.MustCompile(`(?m)\bint\s+main\s*\(`)
)

func validateProgramEntrypoint(language, code string) error {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "go":
		file, err := parser.ParseFile(token.NewFileSet(), "main.go", code, 0)
		if err != nil {
			return nil
		} // 沙箱编译器会返回更准确的语法错误。
		if file.Name.Name != "main" {
			return errors.New("Go 提交必须是完整程序：需要 package main 和 func main()，不能只提交函数")
		}
		for _, declaration := range file.Decls {
			if fn, ok := declaration.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "main" {
				return nil
			}
		}
		return errors.New("Go 提交必须包含 func main()，从标准输入读取并向标准输出写入答案")
	case "java":
		if !javaClassPattern.MatchString(code) || !javaMainPattern.MatchString(code) {
			return errors.New("Java 提交必须包含 class Main 和 public static void main(String[] args)")
		}
	case "c++":
		if !cppMainPattern.MatchString(code) {
			return errors.New("C++ 提交必须包含 int main()，不能只提交函数")
		}
	}
	return nil
}
func (h *Handler) dashboard(c *gin.Context) {
	i := current(c)
	subs, err := h.store.ListSubmissions(i.ID, i.Role)
	if err != nil {
		serverError(c, err)
		return
	}
	total := 0
	graded := 0
	scores := make([]float64, 0, len(subs))
	reviewQueue := 0
	type dimensionAccumulator struct {
		Count           int
		Sum, SumSquares float64
	}
	dimensionAccumulators := map[string]dimensionAccumulator{}
	for _, s := range subs {
		if s.Review == nil && (s.Status == "failed" || s.Status == "needs_review" || (s.Evaluation != nil && (s.Evaluation.Incomplete || s.Evaluation.Confidence < 0.5))) {
			reviewQueue++
		}
		if score, dimensions, complete := domain.FinalScores(s); complete {
			graded++
			total += score
			scores = append(scores, float64(score))
			for _, dimension := range dimensions {
				acc := dimensionAccumulators[dimension.Key]
				acc.Count++
				acc.Sum += float64(dimension.Score)
				acc.SumSquares += float64(dimension.Score * dimension.Score)
				dimensionAccumulators[dimension.Key] = acc
			}
		}
	}
	avg := 0
	mean := 0.0
	if graded > 0 {
		avg = total / graded
		mean = float64(total) / float64(graded)
	}
	variance := 0.0
	for _, score := range scores {
		delta := score - mean
		variance += delta * delta
	}
	if graded > 0 {
		variance /= float64(graded)
	}
	dimensionStats := map[string]gin.H{}
	for key, acc := range dimensionAccumulators {
		dimensionMean := acc.Sum / float64(acc.Count)
		dimensionVariance := acc.SumSquares/float64(acc.Count) - dimensionMean*dimensionMean
		if dimensionVariance < 0 {
			dimensionVariance = 0
		}
		dimensionStats[key] = gin.H{"count": acc.Count, "mean": math.Round(dimensionMean*100) / 100, "variance": math.Round(dimensionVariance*100) / 100, "stdDev": math.Round(math.Sqrt(dimensionVariance)*100) / 100}
	}
	c.JSON(200, gin.H{"metrics": gin.H{"submissionCount": len(subs), "gradedCount": graded, "averageScore": avg, "scoreVariance": math.Round(variance*100) / 100, "scoreStdDev": math.Round(math.Sqrt(variance)*100) / 100, "dimensionStats": dimensionStats, "reviewQueue": reviewQueue}, "recentSubmissions": subs})
}
func serverError(c *gin.Context, err error) {
	c.Error(err)
	c.JSON(http.StatusInternalServerError, gin.H{"error": "database operation failed"})
}

func validRubric(items []domain.RubricItem) bool {
	if len(items) == 0 {
		return false
	}
	total := 0
	keys := map[string]bool{}
	for _, item := range items {
		if item.Key == "" || item.Name == "" || item.Weight <= 0 || keys[item.Key] {
			return false
		}
		keys[item.Key] = true
		total += item.Weight
	}
	return total == 100
}

func validAssignmentStatus(status string) bool { return status == "open" || status == "closed" }
