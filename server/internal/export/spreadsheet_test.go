package export

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"

	"codeeval/server/internal/domain"
)

func TestWriteXLSXProducesValidWorkbookWithFormulaSafety(t *testing.T) {
	sheets := []Sheet{
		{
			Name: "成绩与反馈明细/2026:1",
			Rows: [][]Cell{
				{HeaderCell("学生姓名"), HeaderCell("总分"), HeaderCell("评语")},
				{TextCell("张三"), IntCell(92), TextCell("=SUM(A1:A2)")},
				{TextCell("李四"), NumberCell(85.5), TextCell("结构清晰 & 注释完整")},
			},
		},
		{
			Name: "作业统计摘要",
			Rows: [][]Cell{
				{HeaderCell("指标"), HeaderCell("值")},
				{TextCell("均分"), NumberCell(88.75)},
			},
		},
	}

	raw, err := WriteXLSX(sheets)
	if err != nil {
		t.Fatalf("WriteXLSX failed: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("output is not a valid zip archive: %v", err)
	}

	files := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		// Ensure every XML part parses cleanly.
		var doc any
		if err := xml.Unmarshal(data, &doc); err != nil {
			t.Fatalf("invalid XML in %s: %v", f.Name, err)
		}
		files[f.Name] = string(data)
	}

	for _, required := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml"} {
		if _, ok := files[required]; !ok {
			t.Fatalf("missing required OOXML part %s", required)
		}
	}

	sheet1 := files["xl/worksheets/sheet1.xml"]
	if !strings.Contains(sheet1, "<v>92</v>") || !strings.Contains(sheet1, "<v>85.5</v>") {
		t.Fatalf("numeric cells missing in sheet1: %s", sheet1)
	}
	if !strings.Contains(sheet1, "&#39;=SUM(A1:A2)") {
		t.Fatalf("formula injection was not neutralized in sheet1: %s", sheet1)
	}
	if !strings.Contains(sheet1, "结构清晰 &amp; 注释完整") {
		t.Fatalf("XML special characters were not escaped in sheet1: %s", sheet1)
	}

	// Verify course sheet uses centered alignment style (s="2" header, s="5"/s="11" body) for mixed numeric & "未提交" columns.
	courseSheets := BuildCourseSheets(CourseExportData{
		Course:      domain.Course{ID: "1", Title: "C++"},
		Students:    []domain.CourseStudent{{ID: "1", Name: "张三", Username: "student01"}, {ID: "2", Name: "李四", Username: "student02"}},
		Assignments: []domain.Assignment{{ID: "1", Title: "两数之和", Language: "C++"}},
		LatestByAssignment: map[string]map[string]domain.Submission{
			"1": {"1": {Status: "graded", Evaluation: &domain.Evaluation{Total: 90, MaxTotal: 100, Dimensions: []domain.DimensionScore{{Key: "c", Score: 90, MaxScore: 100}}}}},
		},
	})
	courseXLSX, err := WriteXLSX(courseSheets)
	if err != nil {
		t.Fatal(err)
	}
	czr, err := zip.NewReader(bytes.NewReader(courseXLSX), int64(len(courseXLSX)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range czr.File {
		if f.Name == "xl/worksheets/sheet1.xml" {
			rc, _ := f.Open()
			data, _ := io.ReadAll(rc)
			rc.Close()
			text := string(data)
			if !strings.Contains(text, `<c r="D1" s="2"`) || !strings.Contains(text, `<c r="D2" s="5"><v>90</v></c>`) || !strings.Contains(text, `<c r="D3" s="11" t="inlineStr">`) {
				t.Fatalf("expected consistent center alignment across header, numeric, and text cells in column D: %s", text)
			}
			if !strings.Contains(text, `<autoFilter `) {
				t.Fatalf("expected autoFilter in course sheet: %s", text)
			}
		}
	}
}

func TestWriteCSVIncludesBOMAndNeutralizesFormulas(t *testing.T) {
	sheet := Sheet{
		Name: "csv",
		Rows: [][]Cell{
			{HeaderCell("姓名"), HeaderCell("总分"), HeaderCell("评语")},
			{TextCell("王五"), IntCell(88), TextCell("+1+1")},
		},
	}
	raw, err := WriteCSV(sheet)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("expected UTF-8 BOM prefix")
	}
	rows, err := csv.NewReader(bytes.NewReader(raw[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[1][1] != "88" || rows[1][2] != "'+1+1" {
		t.Fatalf("unexpected CSV rows: %#v", rows)
	}
}

func TestBuildAssignmentSheetsRespectsReviewAndIncompleteGrades(t *testing.T) {
	now := time.Date(2026, 12, 18, 15, 0, 0, 0, time.Local)
	assignment := domain.Assignment{
		ID:             "1",
		CourseTitle:    "C++ 程序设计",
		Title:          "两数之和",
		Language:       "C++",
		DueAt:          now,
		MaxSubmissions: 3,
		Rubric: []domain.RubricItem{
			{Key: "correctness", Name: "功能正确性", Weight: 60},
			{Key: "quality", Name: "代码质量", Weight: 40},
		},
	}

	subReviewed := domain.Submission{
		ID:          "10",
		Status:      "graded",
		SubmittedAt: now,
		Evaluation: &domain.Evaluation{
			Total: 80, MaxTotal: 100, DurationMS: 2500, Summary: "自动评价",
			Strengths: []string{"思路正确"}, Issues: []string{"命名一般"}, Improvements: []string{"优化命名"},
			Dimensions: []domain.DimensionScore{
				{Key: "correctness", Name: "功能正确性", Score: 60, MaxScore: 60},
				{Key: "quality", Name: "代码质量", Score: 20, MaxScore: 40},
			},
			Execution: &domain.ExecutionEvidence{CompileOK: true, Passed: 4, Total: 4},
			Static:    &domain.StaticEvidence{CyclomaticComplexity: 4, MaxNestingDepth: 2, Warnings: []string{"w1"}},
		},
		Review: &domain.Review{
			ID: "1", Total: 90, MaxTotal: 100, Comment: "人工复核提分",
			Dimensions: []domain.HumanScore{
				{Key: "correctness", Name: "功能正确性", Score: 60, MaxScore: 60},
				{Key: "quality", Name: "代码质量", Score: 30, MaxScore: 40},
			},
		},
	}
	subIncomplete := domain.Submission{
		ID:          "11",
		Status:      "needs_review",
		SubmittedAt: now,
		Evaluation: &domain.Evaluation{
			Total: 60, MaxTotal: 100, Incomplete: true,
			Dimensions: []domain.DimensionScore{
				{Key: "correctness", Name: "功能正确性", Score: 60, MaxScore: 60},
				{Key: "quality", Name: "代码质量", Score: 0, MaxScore: 40, Unscored: true},
			},
		},
	}

	sheets := BuildAssignmentSheets(AssignmentExportData{
		Assignment:  assignment,
		GeneratedAt: now,
		Rows: []AssignmentExportRow{
			{StudentID: "1", StudentName: "张三", Username: "s01", SubmissionCount: 2, Latest: &subReviewed},
			{StudentID: "2", StudentName: "李四", Username: "s02", SubmissionCount: 1, Latest: &subIncomplete},
			{StudentID: "3", StudentName: "王五", Username: "s03", SubmissionCount: 0, Latest: nil},
		},
	})

	if len(sheets) != 2 {
		t.Fatalf("expected 2 sheets, got %d", len(sheets))
	}
	details := sheets[0].Rows
	if len(details) != 4 {
		t.Fatalf("expected 4 detail rows, got %d", len(details))
	}
	// Reviewed student uses 90 (teacher review) and has complexity=4.
	if details[1][6].Text != "教师复核" || details[1][7].Number == nil || *details[1][7].Number != 90 {
		t.Fatalf("reviewed student row mismatch: %#v", details[1])
	}
	// Incomplete student MUST NOT receive a fake 0 total; quality column must say 未评分.
	if details[2][7].Number != nil || details[2][7].Text != "" || details[2][10].Text != "未评分" {
		t.Fatalf("incomplete student should not get placeholder zero: %#v", details[2])
	}
	// Unsubmitted student has empty final score.
	if details[3][2].Text != "未提交" || details[3][7].Number != nil {
		t.Fatalf("unsubmitted student mismatch: %#v", details[3])
	}
}

func TestBuildCourseSheetsBuildsMatrixAndTrend(t *testing.T) {
	now := time.Date(2026, 12, 18, 15, 0, 0, 0, time.Local)
	data := CourseExportData{
		Course: domain.Course{ID: "1", Title: "Python 程序设计"},
		Students: []domain.CourseStudent{
			{ID: "1", Name: "张三", Username: "s01", EnrolledAt: now},
			{ID: "2", Name: "李四", Username: "s02", EnrolledAt: now},
		},
		Assignments: []domain.Assignment{
			{ID: "10", Title: "作业一", Language: "Python", DueAt: now},
			{ID: "11", Title: "作业二", Language: "Python", DueAt: now.Add(24 * time.Hour)},
		},
		LatestByAssignment: map[string]map[string]domain.Submission{
			"10": {
				"1": {Status: "graded", Evaluation: &domain.Evaluation{Total: 80, MaxTotal: 100, Dimensions: []domain.DimensionScore{{Key: "c", Score: 80, MaxScore: 100}}}},
				"2": {Status: "graded", Evaluation: &domain.Evaluation{Total: 100, MaxTotal: 100, Dimensions: []domain.DimensionScore{{Key: "c", Score: 100, MaxScore: 100}}}},
			},
			"11": {
				"1": {Status: "graded", Evaluation: &domain.Evaluation{Total: 90, MaxTotal: 100, Dimensions: []domain.DimensionScore{{Key: "c", Score: 90, MaxScore: 100}}}},
			},
		},
		GeneratedAt: now,
	}

	sheets := BuildCourseSheets(data)
	if len(sheets) != 2 {
		t.Fatalf("expected 2 sheets, got %d", len(sheets))
	}
	// Student 1 average = (80+90)/2 = 85; Student 2 submitted 1/2, average = 100.
	m := sheets[0].Rows
	if m[1][7].Number == nil || *m[1][7].Number != 85 {
		t.Fatalf("expected student 1 average 85, got %#v", m[1][7])
	}
	if m[2][4].Text != "未提交" || m[2][7].Number == nil || *m[2][7].Number != 100 {
		t.Fatalf("expected student 2 average 100, got %#v", m[2])
	}
	// Trend sheet row 1 (Assignment 10): mean = 90, stdDev = 10, variance = 100.
	tr := sheets[1].Rows
	if tr[1][8].Number == nil || *tr[1][8].Number != 90 || *tr[1][9].Number != 10 || *tr[1][10].Number != 100 {
		t.Fatalf("unexpected trend stats for assignment 10: %#v", tr[1])
	}
}
