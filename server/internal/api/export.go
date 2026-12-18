package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"codeeval/server/internal/export"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func (h *Handler) exportAssignmentGrades(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "作业编号不正确"})
		return
	}
	format, ok := parseExportFormat(c.Query("format"))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "导出格式仅支持 xlsx 或 csv"})
		return
	}
	data, err := h.store.AssignmentExportData(uint(id), current(c).ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "作业不存在或无权导出"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	sheets := export.BuildAssignmentSheets(data)
	baseName := fmt.Sprintf("%s_成绩与反馈报表_%s", sanitizeExportFilename(data.Assignment.Title, "assignment"), time.Now().Format("20060102"))
	writeExportResponse(c, format, baseName, sheets)
}

func (h *Handler) exportCourseGrades(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "课程编号不正确"})
		return
	}
	format, ok := parseExportFormat(c.Query("format"))
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "导出格式仅支持 xlsx 或 csv"})
		return
	}
	data, err := h.store.CourseExportData(uint(id), current(c).ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "课程不存在或无权导出"})
		return
	}
	if err != nil {
		serverError(c, err)
		return
	}
	sheets := export.BuildCourseSheets(data)
	baseName := fmt.Sprintf("%s_课程成绩汇总_%s", sanitizeExportFilename(data.Course.Title, "course"), time.Now().Format("20060102"))
	writeExportResponse(c, format, baseName, sheets)
}

func parseExportFormat(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "xlsx", "excel":
		return "xlsx", true
	case "csv":
		return "csv", true
	default:
		return "", false
	}
}

func writeExportResponse(c *gin.Context, format, baseName string, sheets []export.Sheet) {
	var (
		payload     []byte
		contentType string
		ext         string
		err         error
	)
	if format == "csv" {
		payload, err = export.WriteCSV(sheets[0])
		contentType = "text/csv; charset=utf-8"
		ext = "csv"
	} else {
		payload, err = export.WriteXLSX(sheets)
		contentType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		ext = "xlsx"
	}
	if err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "生成导出报表失败"})
		return
	}
	fullName := baseName + "." + ext
	asciiFallback := fmt.Sprintf("codeeval-export.%s", ext)
	encoded := url.PathEscape(fullName)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, asciiFallback, encoded))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, contentType, payload)
}

func sanitizeExportFilename(name, fallback string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", ":", "_", "*", "_", "?", "", "\"", "", "<", "", ">", "", "|", "_", "\r", "", "\n", "")
	cleaned := strings.TrimSpace(replacer.Replace(name))
	if cleaned == "" {
		return fallback
	}
	runes := []rune(cleaned)
	if len(runes) > 40 {
		cleaned = string(runes[:40])
	}
	return cleaned
}
