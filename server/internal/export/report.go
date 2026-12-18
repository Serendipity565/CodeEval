package export

import (
	"fmt"
	"math"
	"strings"
	"time"

	"codeeval/server/internal/domain"
)

type AssignmentExportRow struct {
	StudentID       string
	StudentName     string
	Username        string
	SubmissionCount int64
	Latest          *domain.Submission
}

type AssignmentExportData struct {
	Assignment  domain.Assignment
	Rows        []AssignmentExportRow
	GeneratedAt time.Time
}

type CourseExportData struct {
	Course             domain.Course
	Students           []domain.CourseStudent
	Assignments        []domain.Assignment
	LatestByAssignment map[string]map[string]domain.Submission
	GeneratedAt        time.Time
}

type scoreStats struct {
	Count    int
	Mean     float64
	Variance float64
	StdDev   float64
	Min      float64
	Max      float64
}

func computeStats(values []float64) scoreStats {
	n := len(values)
	if n == 0 {
		return scoreStats{}
	}
	sum := 0.0
	minV, maxV := values[0], values[0]
	for _, v := range values {
		sum += v
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	mean := sum / float64(n)
	varSum := 0.0
	for _, v := range values {
		d := v - mean
		varSum += d * d
	}
	variance := varSum / float64(n)
	return scoreStats{
		Count:    n,
		Mean:     round2(mean),
		Variance: round2(variance),
		StdDev:   round2(math.Sqrt(variance)),
		Min:      round2(minV),
		Max:      round2(maxV),
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func formatTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func statusLabel(status string) string {
	switch status {
	case "graded":
		return "已评分"
	case "needs_review":
		return "待复核"
	case "evaluating":
		return "评估中"
	case "queued":
		return "排队中"
	case "failed":
		return "评估失败"
	default:
		return "未提交"
	}
}

func joinLines(items []string) string {
	clean := make([]string, 0, len(items))
	for _, item := range items {
		t := strings.TrimSpace(item)
		if t != "" {
			clean = append(clean, t)
		}
	}
	return strings.Join(clean, "；")
}

// BuildAssignmentSheets builds two worksheets for a single assignment:
// 1. 成绩与反馈明细 (per-student grades, rubric breakdown, static complexity, feedback)
// 2. 作业统计摘要 (submission rate, mean/stdDev/variance, per-dimension stats)
func BuildAssignmentSheets(data AssignmentExportData) []Sheet {
	rubric := data.Assignment.Rubric
	header := []Cell{
		HeaderCell("学生姓名"),
		HeaderCell("学生账号"),
		HeaderCell("提交状态"),
		HeaderCell("提交次数"),
		HeaderCell("最近提交时间"),
		HeaderCell("评估状态"),
		HeaderCell("成绩来源"),
		HeaderCell("最终总分"),
		HeaderCell("满分"),
	}
	for _, item := range rubric {
		header = append(header, HeaderCell(fmt.Sprintf("%s(%d)", item.Name, item.Weight)))
	}
	header = append(header,
		HeaderCell("沙箱测试通过"),
		HeaderCell("圈复杂度"),
		HeaderCell("最大嵌套深度"),
		HeaderCell("静态告警数"),
		HeaderCell("评估耗时(秒)"),
		HeaderCell("总体评价"),
		HeaderCell("主要优点"),
		HeaderCell("主要问题"),
		HeaderCell("改进建议"),
		HeaderCell("教师复核理由"),
	)

	detailRows := make([][]Cell, 0, len(data.Rows)+1)
	detailRows = append(detailRows, header)

	submittedCount := 0
	gradedTotals := make([]float64, 0, len(data.Rows))
	passCount := 0
	excellentCount := 0
	needsAttentionCount := 0
	dimValues := make(map[string][]float64, len(rubric))

	for _, entry := range data.Rows {
		sub := entry.Latest
		submitted := sub != nil
		if submitted {
			submittedCount++
		}

		subState := "未提交"
		if submitted {
			subState = "已提交"
		}
		attemptText := fmt.Sprintf("%d / %d", entry.SubmissionCount, data.Assignment.MaxSubmissions)

		var submittedAtText string
		evalState := "未提交"
		sourceLabel := "—"
		totalCell := TextCell("")
		maxCell := IntCell(100)
		dimCells := make([]Cell, len(rubric))
		for i := range dimCells {
			dimCells[i] = TextCell("")
		}
		testsCell := TextCell("—")
		cycCell := TextCell("—")
		nestCell := TextCell("—")
		warnCell := TextCell("—")
		durCell := TextCell("—")
		summaryText := ""
		strengthsText := ""
		issuesText := ""
		improvementsText := ""
		reviewComment := ""

		if sub != nil {
			t := sub.SubmittedAt
			submittedAtText = formatTime(&t)
			evalState = statusLabel(sub.Status)
			if sub.Status == "needs_review" || sub.Status == "failed" {
				needsAttentionCount++
			}
			if sub.Review != nil {
				reviewComment = sub.Review.Comment
			}
			if sub.Evaluation != nil {
				eval := sub.Evaluation
				summaryText = eval.Summary
				strengthsText = joinLines(eval.Strengths)
				issuesText = joinLines(eval.Issues)
				improvementsText = joinLines(eval.Improvements)
				if eval.MaxTotal > 0 {
					maxCell = IntCell(eval.MaxTotal)
				}
				if eval.DurationMS > 0 {
					durCell = DecimalCell(round2(float64(eval.DurationMS)/1000.0), 2)
				}
				if eval.Execution != nil {
					if !eval.Execution.CompileOK {
						testsCell = TextCell("编译失败")
					} else {
						testsCell = TextCell(fmt.Sprintf("%d/%d", eval.Execution.Passed, eval.Execution.Total))
					}
				}
				if eval.Static != nil {
					if eval.Static.CyclomaticComplexity > 0 {
						cycCell = IntCell(eval.Static.CyclomaticComplexity)
					}
					nestCell = IntCell(eval.Static.MaxNestingDepth)
					warnCell = IntCell(len(eval.Static.Warnings) + len(eval.Static.CompilerWarnings))
				}
			}

			if total, dims, complete := domain.FinalScores(*sub); complete {
				if sub.Review != nil {
					sourceLabel = "教师复核"
					if sub.Review.MaxTotal > 0 {
						maxCell = IntCell(sub.Review.MaxTotal)
					}
				} else {
					sourceLabel = "自动评估"
				}
				totalCell = IntCell(total)
				gradedTotals = append(gradedTotals, float64(total))
				maxTotal := 100
				if maxCell.Number != nil && *maxCell.Number > 0 {
					maxTotal = int(*maxCell.Number)
				}
				pct := float64(total) / float64(maxTotal) * 100
				if pct >= 60 {
					passCount++
				}
				if pct >= 85 {
					excellentCount++
				}
				dimMap := make(map[string]domain.HumanScore, len(dims))
				for _, d := range dims {
					dimMap[d.Key] = d
				}
				for i, item := range rubric {
					if d, ok := dimMap[item.Key]; ok {
						dimCells[i] = IntCell(d.Score)
						dimValues[item.Key] = append(dimValues[item.Key], float64(d.Score))
					}
				}
			} else {
				sourceLabel = "待完成"
				if sub.Evaluation != nil {
					dimMap := make(map[string]domain.DimensionScore, len(sub.Evaluation.Dimensions))
					for _, d := range sub.Evaluation.Dimensions {
						dimMap[d.Key] = d
					}
					for i, item := range rubric {
						if d, ok := dimMap[item.Key]; ok {
							if d.Unscored {
								dimCells[i] = TextCell("未评分")
							} else {
								dimCells[i] = IntCell(d.Score)
							}
						}
					}
				}
			}
		}

		row := []Cell{
			TextCell(entry.StudentName),
			TextCell(entry.Username),
			TextCell(subState),
			TextCell(attemptText),
			TextCell(submittedAtText),
			TextCell(evalState),
			TextCell(sourceLabel),
			totalCell,
			maxCell,
		}
		row = append(row, dimCells...)
		row = append(row,
			testsCell,
			cycCell,
			nestCell,
			warnCell,
			durCell,
			WrappedTextCell(summaryText),
			WrappedTextCell(strengthsText),
			WrappedTextCell(issuesText),
			WrappedTextCell(improvementsText),
			WrappedTextCell(reviewComment),
		)
		detailRows = append(detailRows, row)
	}

	// Build explicit column alignment & width caps for detail sheet.
	detailAligns := []CellAlign{
		AlignLeft,   // 学生姓名
		AlignLeft,   // 学生账号
		AlignCenter, // 提交状态
		AlignCenter, // 提交次数
		AlignCenter, // 最近提交时间
		AlignCenter, // 评估状态
		AlignCenter, // 成绩来源
		AlignCenter, // 最终总分
		AlignCenter, // 满分
	}
	detailMaxWidths := []float64{16, 18, 13, 13, 22, 13, 13, 12, 10}
	for range rubric {
		detailAligns = append(detailAligns, AlignCenter)
		detailMaxWidths = append(detailMaxWidths, 18)
	}
	detailAligns = append(detailAligns,
		AlignCenter, // 沙箱测试通过
		AlignCenter, // 圈复杂度
		AlignCenter, // 最大嵌套深度
		AlignCenter, // 静态告警数
		AlignCenter, // 评估耗时(秒)
		AlignLeft,   // 总体评价
		AlignLeft,   // 主要优点
		AlignLeft,   // 主要问题
		AlignLeft,   // 改进建议
		AlignLeft,   // 教师复核理由
	)
	detailMaxWidths = append(detailMaxWidths, 15, 12, 14, 13, 14, 38, 34, 34, 38, 34)

	// Sheet 2: Summary statistics
	totalStudents := len(data.Rows)
	stats := computeStats(gradedTotals)
	rateText := "—"
	if totalStudents > 0 {
		rateText = fmt.Sprintf("%.1f%%", float64(submittedCount)*100/float64(totalStudents))
	}
	passRateText := "—"
	excellentRateText := "—"
	if stats.Count > 0 {
		passRateText = fmt.Sprintf("%.1f%%", float64(passCount)*100/float64(stats.Count))
		excellentRateText = fmt.Sprintf("%.1f%%", float64(excellentCount)*100/float64(stats.Count))
	}
	dueAt := data.Assignment.DueAt
	genAt := data.GeneratedAt
	if genAt.IsZero() {
		genAt = time.Now()
	}

	summaryRows := [][]Cell{
		{HeaderCell("统计项目"), HeaderCell("数值"), HeaderCell("说明")},
		{TextCell("所属课程"), TextCell(data.Assignment.CourseTitle), TextCell("")},
		{TextCell("作业标题"), TextCell(data.Assignment.Title), TextCell("")},
		{TextCell("编程语言"), TextCell(data.Assignment.Language), TextCell("")},
		{TextCell("截止时间"), TextCell(formatTime(&dueAt)), TextCell("")},
		{TextCell("导出时间"), TextCell(formatTime(&genAt)), TextCell("")},
		{TextCell("应提交人数"), IntCell(totalStudents), TextCell("当前选课学生总数")},
		{TextCell("已提交人数"), IntCell(submittedCount), TextCell("按学生去重统计")},
		{TextCell("未提交人数"), IntCell(totalStudents - submittedCount), TextCell("")},
		{TextCell("提交率"), TextCell(rateText), TextCell("")},
		{TextCell("已出完整成绩人数"), IntCell(stats.Count), TextCell("不含未评分或评估失败提交")},
		{TextCell("待复核 / 失败人数"), IntCell(needsAttentionCount), TextCell("")},
	}
	if stats.Count > 0 {
		summaryRows = append(summaryRows,
			[]Cell{TextCell("总分均分"), DecimalCell(stats.Mean, 1), TextCell("完整成绩算术平均值")},
			[]Cell{TextCell("总分标准差"), DecimalCell(stats.StdDev, 2), TextCell("反映班级成绩离散程度")},
			[]Cell{TextCell("总分方差"), DecimalCell(stats.Variance, 2), TextCell("")},
			[]Cell{TextCell("最高分"), NumberCell(stats.Max), TextCell("")},
			[]Cell{TextCell("最低分"), NumberCell(stats.Min), TextCell("")},
			[]Cell{TextCell("及格率 (≥60%)"), TextCell(passRateText), TextCell("")},
			[]Cell{TextCell("优秀率 (≥85%)"), TextCell(excellentRateText), TextCell("")},
		)
	} else {
		summaryRows = append(summaryRows, []Cell{TextCell("总分统计"), TextCell("暂无完整成绩"), TextCell("待完成评估或教师复核")})
	}

	summaryRows = append(summaryRows,
		[]Cell{},
		[]Cell{HeaderCell("评分维度"), HeaderCell("满分"), HeaderCell("有效人数"), HeaderCell("均分"), HeaderCell("得分率(%)"), HeaderCell("标准差"), HeaderCell("方差")},
	)
	for _, item := range rubric {
		ds := computeStats(dimValues[item.Key])
		if ds.Count == 0 {
			summaryRows = append(summaryRows, []Cell{
				TextCell(item.Name), IntCell(item.Weight), IntCell(0), TextCell("—"), TextCell("—"), TextCell("—"), TextCell("—"),
			})
			continue
		}
		pct := 0.0
		if item.Weight > 0 {
			pct = round2(ds.Mean / float64(item.Weight) * 100)
		}
		summaryRows = append(summaryRows, []Cell{
			TextCell(item.Name),
			IntCell(item.Weight),
			IntCell(ds.Count),
			DecimalCell(ds.Mean, 1),
			DecimalCell(pct, 1),
			DecimalCell(ds.StdDev, 2),
			DecimalCell(ds.Variance, 2),
		})
	}

	return []Sheet{
		{
			Name:        "成绩与反馈明细",
			Rows:        detailRows,
			ColAligns:   detailAligns,
			ColMaxWidth: detailMaxWidths,
			AutoFilter:  true,
		},
		{
			Name:        "作业统计摘要",
			Rows:        summaryRows,
			ColAligns:   []CellAlign{AlignLeft, AlignCenter, AlignCenter, AlignCenter, AlignCenter, AlignCenter, AlignCenter},
			ColMaxWidth: []float64{22, 24, 28, 14, 14, 14, 14},
		},
	}
}

// BuildCourseSheets builds two worksheets for an entire course:
// 1. 课程成绩汇总 (student × assignment gradebook matrix + personal averages)
// 2. 各作业统计趋势 (per-assignment class mean, stdDev, variance, submission rate)
func BuildCourseSheets(data CourseExportData) []Sheet {
	header := []Cell{
		HeaderCell("学生姓名"),
		HeaderCell("学生账号"),
		HeaderCell("选课时间"),
	}
	for _, a := range data.Assignments {
		header = append(header, HeaderCell(fmt.Sprintf("%s (%s)", a.Title, a.Language)))
	}
	header = append(header,
		HeaderCell("已提交作业数"),
		HeaderCell("已评分作业数"),
		HeaderCell("个人平均分"),
	)

	matrixRows := make([][]Cell, 0, len(data.Students)+1)
	matrixRows = append(matrixRows, header)

	assignmentScores := make(map[string][]float64, len(data.Assignments))
	assignmentSubmitted := make(map[string]int, len(data.Assignments))

	for _, student := range data.Students {
		enrolledAt := student.EnrolledAt
		row := []Cell{
			TextCell(student.Name),
			TextCell(student.Username),
			TextCell(formatTime(&enrolledAt)),
		}
		submittedCount := 0
		studentTotals := make([]float64, 0, len(data.Assignments))

		for _, a := range data.Assignments {
			byStudent := data.LatestByAssignment[a.ID]
			sub, ok := byStudent[student.ID]
			if !ok {
				row = append(row, TextCell("未提交"))
				continue
			}
			submittedCount++
			assignmentSubmitted[a.ID]++
			if total, _, complete := domain.FinalScores(sub); complete {
				row = append(row, IntCell(total))
				studentTotals = append(studentTotals, float64(total))
				assignmentScores[a.ID] = append(assignmentScores[a.ID], float64(total))
			} else {
				row = append(row, TextCell("待评"))
			}
		}

		avgCell := TextCell("")
		if len(studentTotals) > 0 {
			st := computeStats(studentTotals)
			avgCell = DecimalCell(st.Mean, 1)
		}
		row = append(row,
			TextCell(fmt.Sprintf("%d / %d", submittedCount, len(data.Assignments))),
			IntCell(len(studentTotals)),
			avgCell,
		)
		matrixRows = append(matrixRows, row)
	}

	matrixAligns := []CellAlign{AlignLeft, AlignLeft, AlignCenter}
	matrixMaxWidths := []float64{16, 18, 22}
	for range data.Assignments {
		matrixAligns = append(matrixAligns, AlignCenter)
		matrixMaxWidths = append(matrixMaxWidths, 24)
	}
	matrixAligns = append(matrixAligns, AlignCenter, AlignCenter, AlignCenter)
	matrixMaxWidths = append(matrixMaxWidths, 15, 15, 14)

	trendRows := [][]Cell{
		{
			HeaderCell("序号"),
			HeaderCell("作业标题"),
			HeaderCell("语言"),
			HeaderCell("截止时间"),
			HeaderCell("应提交人数"),
			HeaderCell("已提交人数"),
			HeaderCell("提交率(%)"),
			HeaderCell("已评分人数"),
			HeaderCell("班级均分"),
			HeaderCell("标准差"),
			HeaderCell("方差"),
			HeaderCell("最高分"),
			HeaderCell("最低分"),
		},
	}

	expected := len(data.Students)
	for i, a := range data.Assignments {
		due := a.DueAt
		subCount := assignmentSubmitted[a.ID]
		rateCell := TextCell("—")
		if expected > 0 {
			rateCell = DecimalCell(round2(float64(subCount)*100/float64(expected)), 1)
		}
		st := computeStats(assignmentScores[a.ID])
		meanCell, stdCell, varCell, maxCell, minCell := TextCell("—"), TextCell("—"), TextCell("—"), TextCell("—"), TextCell("—")
		if st.Count > 0 {
			meanCell = DecimalCell(st.Mean, 1)
			stdCell = DecimalCell(st.StdDev, 2)
			varCell = DecimalCell(st.Variance, 2)
			maxCell = NumberCell(st.Max)
			minCell = NumberCell(st.Min)
		}
		trendRows = append(trendRows, []Cell{
			IntCell(i + 1),
			TextCell(a.Title),
			TextCell(a.Language),
			TextCell(formatTime(&due)),
			IntCell(expected),
			IntCell(subCount),
			rateCell,
			IntCell(st.Count),
			meanCell,
			stdCell,
			varCell,
			maxCell,
			minCell,
		})
	}

	return []Sheet{
		{
			Name:        "课程成绩汇总",
			Rows:        matrixRows,
			ColAligns:   matrixAligns,
			ColMaxWidth: matrixMaxWidths,
			AutoFilter:  true,
		},
		{
			Name: "各作业统计趋势",
			Rows: trendRows,
			ColAligns: []CellAlign{
				AlignCenter, AlignLeft, AlignCenter, AlignCenter,
				AlignCenter, AlignCenter, AlignCenter, AlignCenter,
				AlignCenter, AlignCenter, AlignCenter, AlignCenter, AlignCenter,
			},
			ColMaxWidth: []float64{10, 32, 12, 22, 13, 13, 13, 13, 13, 13, 13, 12, 12},
			AutoFilter:  true,
		},
	}
}
