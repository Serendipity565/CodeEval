package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"codeeval/server/internal/domain"
	"codeeval/server/internal/evaluator"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func parseUintParam(c *gin.Context, name, label string) (uint, bool) {
	id, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": label + "不合法"})
		return 0, false
	}
	return uint(id), true
}

func (h *Handler) triggerReviewReflectionAsync(submissionID, teacherID uint, submission domain.Submission) {
	if h.evaluator == nil || h.store == nil {
		return
	}
	shouldReflect, delta := evaluator.ShouldTriggerReflection(submission.Evaluation, submission.Review)
	if !shouldReflect {
		return
	}
	timeout := h.jobTimeout
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if _, _, err := h.runReviewReflection(ctx, submissionID, teacherID, delta); err != nil {
			log.Printf("calibration reflection skipped/failed for submission %d: %v", submissionID, err)
		}
	}()
}

func (h *Handler) runReviewReflection(ctx context.Context, submissionID, teacherID uint, scoreDelta int) (*domain.CalibrationMemory, bool, error) {
	refCtx, err := h.store.LoadReviewReflectionContext(submissionID, teacherID)
	if err != nil {
		return nil, false, err
	}
	if !refCtx.Assignment.LLMEvaluationEnabled {
		return nil, false, nil
	}
	if scoreDelta <= 0 {
		_, scoreDelta = evaluator.ShouldTriggerReflection(refCtx.Submission.Evaluation, refCtx.Submission.Review)
	}
	current, err := h.store.LatestCalibrationMemory(ctx, refCtx.AssignmentID)
	if err != nil {
		return nil, false, err
	}
	evolved, shouldEvolve, err := h.evaluator.ReflectFromReview(ctx, refCtx.Assignment, refCtx.Submission, current, scoreDelta)
	if err != nil || !shouldEvolve {
		return nil, shouldEvolve, err
	}
	saved, err := h.store.SaveCandidateCalibrationMemory(ctx, refCtx.AssignmentID, refCtx.SubmissionID, refCtx.ReviewID, evolved)
	if err != nil {
		return nil, false, err
	}
	return &saved, true, nil
}

func (h *Handler) listCalibrationMemories(c *gin.Context) {
	assignmentID, ok := parseUintParam(c, "id", "作业编号")
	if !ok {
		return
	}
	items, err := h.store.ListCalibrationMemories(assignmentID, current(c).ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "作业不存在或不属于您"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"memories": items})
}

func (h *Handler) reflectCalibrationMemory(c *gin.Context) {
	assignmentID, ok := parseUintParam(c, "id", "作业编号")
	if !ok {
		return
	}
	var in struct {
		SubmissionID string `json:"submissionId"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.SubmissionID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请指定已复核的提交编号 submissionId"})
		return
	}
	subID, err := strconv.ParseUint(strings.TrimSpace(in.SubmissionID), 10, 64)
	if err != nil || subID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "提交编号不合法"})
		return
	}
	refCtx, err := h.store.LoadReviewReflectionContext(uint(subID), current(c).ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "未找到该提交或其教师复核记录"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	if refCtx.AssignmentID != assignmentID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "该提交不属于当前作业"})
		return
	}
	if !refCtx.Assignment.LLMEvaluationEnabled {
		c.JSON(http.StatusBadRequest, gin.H{"error": "当前作业未启用大模型评估，无法执行自进化反思"})
		return
	}
	saved, evolved, err := h.runReviewReflection(c.Request.Context(), uint(subID), current(c).ID, 0)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "反思演化失败：" + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"evolved": evolved, "memory": saved})
}

func (h *Handler) activateCalibrationMemory(c *gin.Context) {
	assignmentID, ok := parseUintParam(c, "id", "作业编号")
	if !ok {
		return
	}
	memoryID, ok := parseUintParam(c, "memoryId", "校准版本编号")
	if !ok {
		return
	}
	updated, err := h.store.ActivateCalibrationMemory(assignmentID, memoryID, current(c).ID, current(c).Name)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "校准记忆版本不存在或无权操作"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"memory": updated})
}

func (h *Handler) archiveCalibrationMemory(c *gin.Context) {
	assignmentID, ok := parseUintParam(c, "id", "作业编号")
	if !ok {
		return
	}
	memoryID, ok := parseUintParam(c, "memoryId", "校准版本编号")
	if !ok {
		return
	}
	updated, err := h.store.ArchiveCalibrationMemory(assignmentID, memoryID, current(c).ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "校准记忆版本不存在或无权操作"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"memory": updated})
}
