package domain

import (
	"math"
	"sort"
	"strings"
	"time"
)

type ScoreBucket struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Count int     `json:"count"`
	Ratio float64 `json:"ratio"`
}

type DimensionStat struct {
	Key      string  `json:"key"`
	Name     string  `json:"name"`
	MaxScore int     `json:"maxScore"`
	Count    int     `json:"count"`
	Mean     float64 `json:"mean"`
	Rate     float64 `json:"rate"`
	StdDev   float64 `json:"stdDev"`
	Variance float64 `json:"variance"`
}

type CommonIssueStat struct {
	Category string  `json:"category"`
	Label    string  `json:"label"`
	Count    int     `json:"count"`
	Ratio    float64 `json:"ratio"`
	Sample   string  `json:"sample,omitempty"`
}

type ComplexitySummary struct {
	AnalyzedCount      int     `json:"analyzedCount"`
	MeanCyclomatic     float64 `json:"meanCyclomatic"`
	MaxCyclomatic      int     `json:"maxCyclomatic"`
	MeanNesting        float64 `json:"meanNesting"`
	WarningSubmissions int     `json:"warningSubmissions"`
}

type AssignmentAnalytics struct {
	AssignmentID      string             `json:"assignmentId"`
	Title             string             `json:"title"`
	Language          string             `json:"language"`
	ExpectedStudents  int                `json:"expectedStudents"`
	SubmittedStudents int                `json:"submittedStudents"`
	SubmissionRate    *float64           `json:"submissionRate"`
	GradedCount       int                `json:"gradedCount"`
	NeedsReviewCount  int                `json:"needsReviewCount"`
	FailedCount       int                `json:"failedCount"`
	Mean              *float64           `json:"mean"`
	StdDev            *float64           `json:"stdDev"`
	Variance          *float64           `json:"variance"`
	MinScore          *float64           `json:"minScore"`
	MaxScore          *float64           `json:"maxScore"`
	PassRate          *float64           `json:"passRate"`
	ExcellentRate     *float64           `json:"excellentRate"`
	Buckets           []ScoreBucket      `json:"buckets"`
	Dimensions        []DimensionStat    `json:"dimensions"`
	CommonIssues      []CommonIssueStat  `json:"commonIssues"`
	Complexity        *ComplexitySummary `json:"complexity,omitempty"`
}

type CourseAssignmentTrend struct {
	AssignmentID      string          `json:"assignmentId"`
	Title             string          `json:"title"`
	Language          string          `json:"language"`
	DueAt             time.Time       `json:"dueAt"`
	ExpectedStudents  int             `json:"expectedStudents"`
	SubmittedStudents int             `json:"submittedStudents"`
	SubmissionRate    *float64        `json:"submissionRate"`
	GradedCount       int             `json:"gradedCount"`
	NeedsReviewCount  int             `json:"needsReviewCount"`
	Mean              *float64        `json:"mean"`
	StdDev            *float64        `json:"stdDev"`
	Variance          *float64        `json:"variance"`
	MinScore          *float64        `json:"minScore"`
	MaxScore          *float64        `json:"maxScore"`
	PassRate          *float64        `json:"passRate"`
	Dimensions        []DimensionStat `json:"dimensions"`
}

type CourseDimensionSummary struct {
	Key             string  `json:"key"`
	Name            string  `json:"name"`
	AssignmentCount int     `json:"assignmentCount"`
	SampleCount     int     `json:"sampleCount"`
	MeanRate        float64 `json:"meanRate"`
	StdDevRate      float64 `json:"stdDevRate"`
}

type CourseAnalytics struct {
	CourseID              string                   `json:"courseId"`
	CourseTitle           string                   `json:"courseTitle"`
	StudentCount          int                      `json:"studentCount"`
	AssignmentCount       int                      `json:"assignmentCount"`
	GradedAssignmentCount int                      `json:"gradedAssignmentCount"`
	AverageSubmissionRate *float64                 `json:"averageSubmissionRate"`
	OverallMean           *float64                 `json:"overallMean"`
	OverallStdDev         *float64                 `json:"overallStdDev"`
	OverallVariance       *float64                 `json:"overallVariance"`
	Assignments           []CourseAssignmentTrend  `json:"assignments"`
	Dimensions            []CourseDimensionSummary `json:"dimensions"`
}

type numericSummary struct {
	count    int
	mean     float64
	variance float64
	stdDev   float64
	min      float64
	max      float64
}

func summarizeNumbers(values []float64) numericSummary {
	n := len(values)
	if n == 0 {
		return numericSummary{}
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
	return numericSummary{
		count:    n,
		mean:     round2Analytics(mean),
		variance: round2Analytics(variance),
		stdDev:   round2Analytics(math.Sqrt(variance)),
		min:      round2Analytics(minV),
		max:      round2Analytics(maxV),
	}
}

func round2Analytics(v float64) float64 {
	return math.Round(v*100) / 100
}

func floatPtr(v float64) *float64 {
	c := round2Analytics(v)
	return &c
}

// BuildAssignmentAnalytics computes class score distribution, mean/variance,
// per-dimension averages, common class issues, and static complexity summary
// from each enrolled student's latest submission. Incomplete/unscored
// submissions are never padded with zeros or included in score averages.
func BuildAssignmentAnalytics(assignment Assignment, expectedStudents int, latestSubmissions []Submission) AssignmentAnalytics {
	out := AssignmentAnalytics{
		AssignmentID:      assignment.ID,
		Title:             assignment.Title,
		Language:          assignment.Language,
		ExpectedStudents:  expectedStudents,
		SubmittedStudents: len(latestSubmissions),
		Buckets: []ScoreBucket{
			{Key: "lt60", Label: "60 分以下"},
			{Key: "60_69", Label: "60–69 分"},
			{Key: "70_79", Label: "70–79 分"},
			{Key: "80_89", Label: "80–89 分"},
			{Key: "90_100", Label: "90–100 分"},
		},
		Dimensions:   make([]DimensionStat, 0, len(assignment.Rubric)),
		CommonIssues: []CommonIssueStat{},
	}

	if expectedStudents > 0 {
		out.SubmissionRate = floatPtr(float64(len(latestSubmissions)) * 100 / float64(expectedStudents))
	}

	totals := make([]float64, 0, len(latestSubmissions))
	passCount := 0
	excellentCount := 0

	dimScores := make(map[string][]float64, len(assignment.Rubric))
	dimMeta := make(map[string]DimensionStat, len(assignment.Rubric))
	dimOrder := make([]string, 0, len(assignment.Rubric))
	for _, r := range assignment.Rubric {
		dimMeta[r.Key] = DimensionStat{Key: r.Key, Name: r.Name, MaxScore: r.Weight}
		dimOrder = append(dimOrder, r.Key)
	}

	type issueAgg struct {
		category string
		label    string
		count    int
		sample   string
	}
	issues := map[string]*issueAgg{}

	var (
		staticCount  int
		cycSum       float64
		maxCyc       int
		nestSum      float64
		warnSubCount int
	)

	for _, sub := range latestSubmissions {
		switch sub.Status {
		case "needs_review":
			out.NeedsReviewCount++
		case "failed":
			out.FailedCount++
		}

		if total, dims, complete := FinalScores(sub); complete {
			maxTotal := 100
			if sub.Review != nil && sub.Review.MaxTotal > 0 {
				maxTotal = sub.Review.MaxTotal
			} else if sub.Evaluation != nil && sub.Evaluation.MaxTotal > 0 {
				maxTotal = sub.Evaluation.MaxTotal
			}
			normalized := float64(total) / float64(maxTotal) * 100
			totals = append(totals, normalized)
			if normalized >= 60 {
				passCount++
			}
			if normalized >= 85 {
				excellentCount++
			}
			switch {
			case normalized < 60:
				out.Buckets[0].Count++
			case normalized < 70:
				out.Buckets[1].Count++
			case normalized < 80:
				out.Buckets[2].Count++
			case normalized < 90:
				out.Buckets[3].Count++
			default:
				out.Buckets[4].Count++
			}

			for _, d := range dims {
				if _, exists := dimMeta[d.Key]; !exists {
					dimMeta[d.Key] = DimensionStat{Key: d.Key, Name: d.Name, MaxScore: d.MaxScore}
					dimOrder = append(dimOrder, d.Key)
				}
				dimScores[d.Key] = append(dimScores[d.Key], float64(d.Score))
			}
		} else if sub.Review == nil && sub.Evaluation != nil && sub.Evaluation.Incomplete && sub.Status != "needs_review" && sub.Status != "failed" {
			out.NeedsReviewCount++
		}

		if sub.Evaluation != nil {
			seenForSubmission := map[string]bool{}
			addIssue := func(category, label, sample string) {
				key := category + "|" + label
				if seenForSubmission[key] {
					return
				}
				seenForSubmission[key] = true
				agg := issues[key]
				if agg == nil {
					agg = &issueAgg{category: category, label: label, sample: trimSample(sample)}
					issues[key] = agg
				}
				agg.count++
			}

			for _, f := range sub.Evaluation.Analysis {
				if strings.EqualFold(f.Severity, "info") {
					continue
				}
				cat := normalizeIssueCategory(f.Category)
				label := issueLabelFromFinding(cat, f)
				addIssue(cat, label, f.Explanation)
			}

			if st := sub.Evaluation.Static; st != nil {
				staticCount++
				cyc := st.CyclomaticComplexity
				if cyc == 0 {
					cyc = st.CyclomaticHint
				}
				cycSum += float64(cyc)
				if cyc > maxCyc {
					maxCyc = cyc
				}
				nestSum += float64(st.MaxNestingDepth)
				if len(st.Warnings)+len(st.CompilerWarnings)+len(st.SyntaxErrors) > 0 {
					warnSubCount++
				}
				for _, w := range st.Warnings {
					addIssue("static", normalizeStaticWarningLabel(w), w)
				}
				for _, w := range st.CompilerWarnings {
					addIssue("compiler", "编译器 / 工具链告警", w)
				}
				if st.SyntaxChecked && !st.SyntaxValid {
					sample := ""
					if len(st.SyntaxErrors) > 0 {
						sample = st.SyntaxErrors[0]
					}
					addIssue("syntax", "语法或编译错误", sample)
				}
			}
		}
	}

	out.GradedCount = len(totals)
	if out.GradedCount > 0 {
		s := summarizeNumbers(totals)
		out.Mean = floatPtr(s.mean)
		out.StdDev = floatPtr(s.stdDev)
		out.Variance = floatPtr(s.variance)
		out.MinScore = floatPtr(s.min)
		out.MaxScore = floatPtr(s.max)
		out.PassRate = floatPtr(float64(passCount) * 100 / float64(out.GradedCount))
		out.ExcellentRate = floatPtr(float64(excellentCount) * 100 / float64(out.GradedCount))
		for i := range out.Buckets {
			out.Buckets[i].Ratio = round2Analytics(float64(out.Buckets[i].Count) * 100 / float64(out.GradedCount))
		}
	}

	for _, key := range dimOrder {
		meta := dimMeta[key]
		vals := dimScores[key]
		if len(vals) > 0 {
			ds := summarizeNumbers(vals)
			meta.Count = ds.count
			meta.Mean = ds.mean
			meta.StdDev = ds.stdDev
			meta.Variance = ds.variance
			if meta.MaxScore > 0 {
				meta.Rate = round2Analytics(ds.mean / float64(meta.MaxScore) * 100)
			}
		}
		out.Dimensions = append(out.Dimensions, meta)
	}

	if len(issues) > 0 && len(latestSubmissions) > 0 {
		list := make([]CommonIssueStat, 0, len(issues))
		for _, agg := range issues {
			list = append(list, CommonIssueStat{
				Category: agg.category,
				Label:    agg.label,
				Count:    agg.count,
				Ratio:    round2Analytics(float64(agg.count) * 100 / float64(len(latestSubmissions))),
				Sample:   agg.sample,
			})
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].Count != list[j].Count {
				return list[i].Count > list[j].Count
			}
			if list[i].Category != list[j].Category {
				return list[i].Category < list[j].Category
			}
			return list[i].Label < list[j].Label
		})
		if len(list) > 6 {
			list = list[:6]
		}
		out.CommonIssues = list
	}

	if staticCount > 0 {
		out.Complexity = &ComplexitySummary{
			AnalyzedCount:      staticCount,
			MeanCyclomatic:     round2Analytics(cycSum / float64(staticCount)),
			MaxCyclomatic:      maxCyc,
			MeanNesting:        round2Analytics(nestSum / float64(staticCount)),
			WarningSubmissions: warnSubCount,
		}
	}

	return out
}

// BuildCourseAnalytics aggregates longitudinal per-assignment score trends
// (mean, stdDev, variance, submission rate, pass rate) and course-wide
// dimension strength/weakness averages across all assignments in a course.
func BuildCourseAnalytics(course Course, studentCount int, assignments []Assignment, latestByAssignment map[string]map[string]Submission) CourseAnalytics {
	out := CourseAnalytics{
		CourseID:        course.ID,
		CourseTitle:     course.Title,
		StudentCount:    studentCount,
		AssignmentCount: len(assignments),
		Assignments:     make([]CourseAssignmentTrend, 0, len(assignments)),
		Dimensions:      []CourseDimensionSummary{},
	}

	allGradedScores := make([]float64, 0)
	subRates := make([]float64, 0, len(assignments))

	type courseDimAgg struct {
		key             string
		name            string
		assignmentCount int
		rates           []float64
	}
	dimMap := map[string]*courseDimAgg{}
	dimOrder := make([]string, 0)

	for _, a := range assignments {
		byStudent := latestByAssignment[a.ID]
		subs := make([]Submission, 0, len(byStudent))
		for _, sub := range byStudent {
			subs = append(subs, sub)
		}
		aa := BuildAssignmentAnalytics(a, studentCount, subs)
		if aa.SubmissionRate != nil {
			subRates = append(subRates, *aa.SubmissionRate)
		}
		if aa.GradedCount > 0 {
			out.GradedAssignmentCount++
		}
		for _, sub := range subs {
			if total, dims, complete := FinalScores(sub); complete {
				maxTotal := 100
				if sub.Review != nil && sub.Review.MaxTotal > 0 {
					maxTotal = sub.Review.MaxTotal
				} else if sub.Evaluation != nil && sub.Evaluation.MaxTotal > 0 {
					maxTotal = sub.Evaluation.MaxTotal
				}
				allGradedScores = append(allGradedScores, float64(total)/float64(maxTotal)*100)
				for _, d := range dims {
					if d.MaxScore <= 0 {
						continue
					}
					agg := dimMap[d.Key]
					if agg == nil {
						agg = &courseDimAgg{key: d.Key, name: d.Name}
						dimMap[d.Key] = agg
						dimOrder = append(dimOrder, d.Key)
					}
					agg.rates = append(agg.rates, float64(d.Score)/float64(d.MaxScore)*100)
				}
			}
		}
		for _, d := range aa.Dimensions {
			if d.Count > 0 {
				if agg := dimMap[d.Key]; agg != nil {
					agg.assignmentCount++
				}
			}
		}

		out.Assignments = append(out.Assignments, CourseAssignmentTrend{
			AssignmentID:      a.ID,
			Title:             a.Title,
			Language:          a.Language,
			DueAt:             a.DueAt,
			ExpectedStudents:  studentCount,
			SubmittedStudents: aa.SubmittedStudents,
			SubmissionRate:    aa.SubmissionRate,
			GradedCount:       aa.GradedCount,
			NeedsReviewCount:  aa.NeedsReviewCount,
			Mean:              aa.Mean,
			StdDev:            aa.StdDev,
			Variance:          aa.Variance,
			MinScore:          aa.MinScore,
			MaxScore:          aa.MaxScore,
			PassRate:          aa.PassRate,
			Dimensions:        aa.Dimensions,
		})
	}

	if len(subRates) > 0 {
		out.AverageSubmissionRate = floatPtr(summarizeNumbers(subRates).mean)
	}
	if len(allGradedScores) > 0 {
		s := summarizeNumbers(allGradedScores)
		out.OverallMean = floatPtr(s.mean)
		out.OverallStdDev = floatPtr(s.stdDev)
		out.OverallVariance = floatPtr(s.variance)
	}

	for _, key := range dimOrder {
		agg := dimMap[key]
		if len(agg.rates) == 0 {
			continue
		}
		s := summarizeNumbers(agg.rates)
		out.Dimensions = append(out.Dimensions, CourseDimensionSummary{
			Key:             agg.key,
			Name:            agg.name,
			AssignmentCount: agg.assignmentCount,
			SampleCount:     s.count,
			MeanRate:        s.mean,
			StdDevRate:      s.stdDev,
		})
	}
	sort.Slice(out.Dimensions, func(i, j int) bool {
		if out.Dimensions[i].MeanRate != out.Dimensions[j].MeanRate {
			return out.Dimensions[i].MeanRate < out.Dimensions[j].MeanRate
		}
		return out.Dimensions[i].Key < out.Dimensions[j].Key
	})

	return out
}

func normalizeIssueCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "functionality", "correctness":
		return "functionality"
	case "robustness":
		return "robustness"
	case "efficiency":
		return "efficiency"
	case "maintainability", "quality":
		return "maintainability"
	case "syntax":
		return "syntax"
	default:
		return "static"
	}
}

func issueLabelFromFinding(category string, f AnalysisFinding) string {
	switch category {
	case "functionality":
		return "功能逻辑或结果偏差"
	case "robustness":
		return "边界与异常处理不足"
	case "efficiency":
		return "时间或空间效率待优化"
	case "maintainability":
		return "代码结构与可读性问题"
	case "syntax":
		return "语法或编译规范问题"
	default:
		if strings.TrimSpace(f.Evidence) != "" {
			return normalizeStaticWarningLabel(f.Evidence)
		}
		return "静态扫描提示"
	}
}

func normalizeStaticWarningLabel(w string) string {
	switch {
	case strings.Contains(w, "TODO") || strings.Contains(w, "FIXME"):
		return "残留 TODO / FIXME 未完成标记"
	case strings.Contains(w, "圈复杂度"):
		return "函数或整体圈复杂度偏高"
	case strings.Contains(w, "嵌套深度"):
		return "控制流嵌套层次过深"
	case strings.Contains(w, "长度超过"):
		return "单个函数过长（>60 行）"
	case strings.Contains(w, "140 字符"):
		return "单行代码过长（>140 字符）"
	case strings.Contains(w, "注释"):
		return "较长代码缺少独立注释"
	case strings.Contains(w, "可变对象"):
		return "Python 使用可变默认参数"
	case strings.Contains(w, "裸 except"):
		return "Python 使用裸 except 捕获异常"
	case strings.Contains(w, "空的 catch"):
		return "存在空的 catch 异常处理块"
	case strings.Contains(w, "不安全的 C 字符串") || strings.Contains(w, "动态执行"):
		return "存在不安全函数或命令调用"
	case strings.Contains(w, "混用了 Tab"):
		return "混用 Tab 与空格缩进"
	case strings.Contains(w, "语法"):
		return "静态语法检查发现问题"
	default:
		return trimSample(w)
	}
}

func trimSample(s string) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= 90 {
		return s
	}
	return string(runes[:90]) + "…"
}
