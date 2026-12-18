package api

import (
	"errors"
	"net/http"
	"strconv"

	"codeeval/server/internal/domain"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *Handler) assignmentAnalytics(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "作业编号不正确"})
		return
	}
	data, err := h.store.AssignmentExportData(uint(id), current(c).ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "作业不存在或无权查看统计"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	latest := make([]domain.Submission, 0, len(data.Rows))
	for _, row := range data.Rows {
		if row.Latest != nil {
			latest = append(latest, *row.Latest)
		}
	}
	c.JSON(http.StatusOK, domain.BuildAssignmentAnalytics(data.Assignment, len(data.Rows), latest))
}

func (h *Handler) courseAnalytics(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "课程编号不正确"})
		return
	}
	data, err := h.store.CourseExportData(uint(id), current(c).ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "课程不存在或无权查看统计"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	c.JSON(http.StatusOK, domain.BuildCourseAnalytics(data.Course, len(data.Students), data.Assignments, data.LatestByAssignment))
}
