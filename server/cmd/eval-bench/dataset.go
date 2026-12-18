package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"codeeval/server/internal/config"
	"codeeval/server/internal/domain"
	"codeeval/server/internal/store"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// BenchmarkAssignment mirrors domain.Assignment while explicitly serializing
// TestCases and KnowledgeBase (which carry json:"-" on domain.Assignment to
// protect hidden tests from Web API responses). ReferenceSolution is omitted.
type BenchmarkAssignment struct {
	ID            string              `json:"id"`
	SourceDBID    uint                `json:"sourceDbId,omitempty"`
	Title         string              `json:"title"`
	Language      string              `json:"language"`
	Description   string              `json:"description"`
	StarterCode   string              `json:"starterCode,omitempty"`
	KnowledgeBase string              `json:"knowledgeBase"`
	Rubric        []domain.RubricItem `json:"rubric"`
	TestCases     []domain.TestCase   `json:"testCases"`
}

func (a BenchmarkAssignment) toDomain() domain.Assignment {
	return domain.Assignment{
		ID:                   a.ID,
		Title:                a.Title,
		Language:             a.Language,
		Description:          a.Description,
		StarterCode:          a.StarterCode,
		KnowledgeBase:        a.KnowledgeBase,
		Rubric:               a.Rubric,
		TestCases:            a.TestCases,
		LLMEvaluationEnabled: true,
	}
}

type SampleSpec struct {
	SampleID     string `json:"sampleId"`
	AssignmentID string `json:"assignmentId"`
	Language     string `json:"language"`
	SourceGroup  string `json:"sourceGroup"`
	Split        string `json:"split"`
	RepeatTarget bool   `json:"repeatTarget"`
	CodeFile     string `json:"codeFile"`
	Code         string `json:"-"`
}

type Dataset struct {
	RootDir         string
	DataFile        string
	AssignmentsFile string
	SamplesFile     string
	RatingsFile     string
	ExperimentName  string
	Assignments     map[string]BenchmarkAssignment
	Order           []string
	Samples         []SampleSpec
	InlineRatings   map[string][]domain.ExpertRating
}

// DatasetSource specifies where benchmark inputs come from. Users may pass
// a directory (--dataset), individual files (--assignments / --samples /
// --ratings / --code-dir), or a single self-contained JSON bundle (--data-file).
type DatasetSource struct {
	DatasetDir      string
	DataFile        string
	AssignmentsFile string
	SamplesFile     string
	CodeDir         string
	RatingsFile     string
}

// BenchmarkBundle is an optional single-file JSON dataset format so an entire
// trial (assignments + samples + optional human ratings) can live in one file.
type BenchmarkBundle struct {
	Assignments []BenchmarkAssignment   `json:"assignments"`
	Samples     []BenchmarkBundleSample `json:"samples"`
	Ratings     []BenchmarkBundleRating `json:"ratings,omitempty"`
}

type BenchmarkBundleSample struct {
	SampleID     string `json:"sampleId"`
	AssignmentID string `json:"assignmentId"`
	Language     string `json:"language,omitempty"`
	SourceGroup  string `json:"sourceGroup,omitempty"`
	Split        string `json:"split,omitempty"`
	RepeatTarget bool   `json:"repeatTarget,omitempty"`
	CodeFile     string `json:"codeFile,omitempty"`
	Code         string `json:"code,omitempty"`
}

type BenchmarkBundleRating struct {
	SampleID        string         `json:"sampleId"`
	ExpertName      string         `json:"expertName"`
	Stage           string         `json:"stage,omitempty"`
	DurationSeconds int            `json:"durationSeconds,omitempty"`
	Scores          map[string]int `json:"scores"`
	Comment         string         `json:"comment,omitempty"`
}

type HumanRatingRow struct {
	SampleID        string
	ExpertName      string
	Stage           string
	DurationSeconds int
	DimensionScores map[string]int
	Total           int
	Comment         string
}

func loadDataset(dir string) (*Dataset, error) {
	return loadDatasetFromSource(DatasetSource{DatasetDir: dir})
}

func loadDatasetFromSource(src DatasetSource) (*Dataset, error) {
	if strings.TrimSpace(src.DataFile) != "" {
		return loadDatasetFromBundleFile(src)
	}

	assignPath := strings.TrimSpace(src.AssignmentsFile)
	if assignPath == "" && strings.TrimSpace(src.DatasetDir) != "" {
		assignPath = filepath.Join(src.DatasetDir, "assignments.json")
	}
	if assignPath == "" {
		return nil, fmt.Errorf("missing dataset source: specify --dataset, --data-file, or --assignments + --samples")
	}

	samplesPath := strings.TrimSpace(src.SamplesFile)
	if samplesPath == "" && strings.TrimSpace(src.DatasetDir) != "" {
		samplesPath = filepath.Join(src.DatasetDir, "samples.csv")
	}
	if samplesPath == "" {
		return nil, fmt.Errorf("missing samples file: specify --samples or --dataset")
	}

	codeBaseDir := strings.TrimSpace(src.CodeDir)
	if codeBaseDir == "" {
		if strings.TrimSpace(src.DatasetDir) != "" {
			codeBaseDir = src.DatasetDir
		} else {
			codeBaseDir = filepath.Dir(samplesPath)
		}
	}

	assignBytes, err := os.ReadFile(assignPath)
	if err != nil {
		return nil, fmt.Errorf("read assignments file %q: %w", assignPath, err)
	}
	var assignList []BenchmarkAssignment
	if err := json.Unmarshal(assignBytes, &assignList); err != nil {
		return nil, fmt.Errorf("parse assignments file %q: %w", assignPath, err)
	}

	rootDir := strings.TrimSpace(src.DatasetDir)
	if rootDir == "" {
		rootDir = filepath.Dir(samplesPath)
	}
	ds := &Dataset{
		RootDir:         rootDir,
		AssignmentsFile: assignPath,
		SamplesFile:     samplesPath,
		Assignments:     make(map[string]BenchmarkAssignment, len(assignList)),
		Order:           make([]string, 0, len(assignList)),
	}
	for _, a := range assignList {
		if strings.TrimSpace(a.ID) == "" {
			return nil, fmt.Errorf("assignment missing id")
		}
		if _, dup := ds.Assignments[a.ID]; dup {
			return nil, fmt.Errorf("duplicate assignment id %q", a.ID)
		}
		ds.Assignments[a.ID] = a
		ds.Order = append(ds.Order, a.ID)
	}

	samples, err := loadSamplesCSVFile(samplesPath, codeBaseDir, ds.Assignments)
	if err != nil {
		return nil, err
	}
	ds.Samples = samples
	return ds, nil
}

func loadDatasetFromBundleFile(src DatasetSource) (*Dataset, error) {
	bundlePath := strings.TrimSpace(src.DataFile)
	raw, err := os.ReadFile(bundlePath)
	if err != nil {
		return nil, fmt.Errorf("read data file %q: %w", bundlePath, err)
	}
	var bundle BenchmarkBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return nil, fmt.Errorf("parse data file %q: %w", bundlePath, err)
	}
	if len(bundle.Assignments) == 0 {
		return nil, fmt.Errorf("data file %q contains no assignments", bundlePath)
	}
	baseDir := strings.TrimSpace(src.CodeDir)
	if baseDir == "" {
		baseDir = filepath.Dir(bundlePath)
	}
	ds := &Dataset{
		RootDir:       filepath.Dir(bundlePath),
		DataFile:      bundlePath,
		Assignments:   make(map[string]BenchmarkAssignment, len(bundle.Assignments)),
		Order:         make([]string, 0, len(bundle.Assignments)),
		InlineRatings: map[string][]domain.ExpertRating{},
	}
	for _, a := range bundle.Assignments {
		if strings.TrimSpace(a.ID) == "" {
			return nil, fmt.Errorf("assignment missing id in %q", bundlePath)
		}
		if _, dup := ds.Assignments[a.ID]; dup {
			return nil, fmt.Errorf("duplicate assignment id %q in %q", a.ID, bundlePath)
		}
		ds.Assignments[a.ID] = a
		ds.Order = append(ds.Order, a.ID)
	}

	seen := map[string]bool{}
	for i, s := range bundle.Samples {
		id := strings.TrimSpace(s.SampleID)
		if id == "" {
			return nil, fmt.Errorf("sample[%d] missing sampleId in %q", i, bundlePath)
		}
		if seen[id] {
			return nil, fmt.Errorf("duplicate sampleId %q in %q", id, bundlePath)
		}
		seen[id] = true
		assign, ok := ds.Assignments[s.AssignmentID]
		if !ok {
			return nil, fmt.Errorf("sample %q references unknown assignmentId %q", id, s.AssignmentID)
		}
		code := s.Code
		if code == "" && strings.TrimSpace(s.CodeFile) != "" {
			codePath := s.CodeFile
			if !filepath.IsAbs(codePath) {
				codePath = filepath.Join(baseDir, codePath)
			}
			b, err := os.ReadFile(codePath)
			if err != nil {
				return nil, fmt.Errorf("sample %q read codeFile %q: %w", id, codePath, err)
			}
			code = string(b)
		}
		if strings.TrimSpace(code) == "" {
			return nil, fmt.Errorf("sample %q has neither inline code nor readable codeFile", id)
		}
		lang := strings.TrimSpace(s.Language)
		if lang == "" {
			lang = assign.Language
		}
		split := strings.TrimSpace(s.Split)
		if split == "" {
			split = "formal"
		}
		ds.Samples = append(ds.Samples, SampleSpec{
			SampleID:     id,
			AssignmentID: s.AssignmentID,
			Language:     lang,
			SourceGroup:  s.SourceGroup,
			Split:        split,
			RepeatTarget: s.RepeatTarget,
			CodeFile:     s.CodeFile,
			Code:         code,
		})
	}

	if len(bundle.Ratings) > 0 {
		sampleMap := make(map[string]SampleSpec, len(ds.Samples))
		for _, s := range ds.Samples {
			sampleMap[s.SampleID] = s
		}
		baseTime := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
		for idx, br := range bundle.Ratings {
			s, ok := sampleMap[br.SampleID]
			if !ok {
				continue
			}
			assign := ds.Assignments[s.AssignmentID]
			dims, total, maxTotal, ok := resolveBundleScores(assign.Rubric, br.Scores)
			if !ok {
				continue
			}
			ds.InlineRatings[br.SampleID] = append(ds.InlineRatings[br.SampleID], domain.ExpertRating{
				ID:              strconv.Itoa(idx + 1),
				ExpertName:      br.ExpertName,
				Comment:         br.Comment,
				Dimensions:      dims,
				Total:           total,
				MaxTotal:        maxTotal,
				DurationSeconds: br.DurationSeconds,
				CreatedAt:       baseTime.Add(time.Duration(idx+1) * time.Second),
			})
		}
	}
	return ds, nil
}

func resolveBundleScores(rubric []domain.RubricItem, scores map[string]int) ([]domain.HumanScore, int, int, bool) {
	dims := make([]domain.HumanScore, 0, len(rubric))
	total, maxTotal := 0, 0
	for i, item := range rubric {
		val, ok := scores[item.Key]
		if !ok {
			if alias := canonicalDimAlias(item); alias != "" {
				val, ok = scores[alias]
			}
		}
		if !ok {
			val, ok = scores[fmt.Sprintf("dim_%d", i+1)]
		}
		if !ok {
			return nil, 0, 0, false
		}
		dims = append(dims, domain.HumanScore{Key: item.Key, Name: item.Name, Score: val, MaxScore: item.Weight})
		total += val
		maxTotal += item.Weight
	}
	return dims, total, maxTotal, true
}

func loadSamplesCSVFile(samplesPath, codeBaseDir string, assignments map[string]BenchmarkAssignment) ([]SampleSpec, error) {
	f, err := os.Open(samplesPath)
	if err != nil {
		return nil, fmt.Errorf("open samples file %q: %w", samplesPath, err)
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.TrimLeadingSpace = true
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("read %q header: %w", samplesPath, err)
	}
	col := indexColumns(header)
	for _, req := range []string{"sample_id", "assignment_id"} {
		if _, ok := col[req]; !ok {
			return nil, fmt.Errorf("%q missing required column %q", samplesPath, req)
		}
	}
	_, hasCodeFile := col["code_file"]
	_, hasInlineCode := col["code"]
	if !hasCodeFile && !hasInlineCode {
		return nil, fmt.Errorf("%q must include a code_file or code column", samplesPath)
	}

	seen := map[string]bool{}
	var samples []SampleSpec
	for rowNum := 2; ; rowNum++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%q row %d: %w", samplesPath, rowNum, err)
		}
		sampleID := strings.TrimSpace(cell(rec, col, "sample_id"))
		if sampleID == "" {
			continue
		}
		if seen[sampleID] {
			return nil, fmt.Errorf("%q row %d: duplicate sample_id %q", samplesPath, rowNum, sampleID)
		}
		seen[sampleID] = true
		assignID := strings.TrimSpace(cell(rec, col, "assignment_id"))
		assign, ok := assignments[assignID]
		if !ok {
			return nil, fmt.Errorf("%q row %d: unknown assignment_id %q", samplesPath, rowNum, assignID)
		}
		lang := strings.TrimSpace(cell(rec, col, "language"))
		if lang == "" {
			lang = assign.Language
		}
		split := strings.TrimSpace(cell(rec, col, "split"))
		if split == "" {
			split = "formal"
		}
		codeRel := strings.TrimSpace(cell(rec, col, "code_file"))
		code := cell(rec, col, "code")
		if strings.TrimSpace(code) == "" {
			if codeRel == "" {
				return nil, fmt.Errorf("%q row %d (%s): empty code_file and code", samplesPath, rowNum, sampleID)
			}
			codePath := resolveCodePath(codeRel, codeBaseDir, filepath.Dir(samplesPath))
			codeBytes, err := os.ReadFile(codePath)
			if err != nil {
				return nil, fmt.Errorf("%q row %d (%s): read code file %q: %w", samplesPath, rowNum, sampleID, codePath, err)
			}
			code = string(codeBytes)
		}
		samples = append(samples, SampleSpec{
			SampleID:     sampleID,
			AssignmentID: assignID,
			Language:     lang,
			SourceGroup:  strings.TrimSpace(cell(rec, col, "source_group")),
			Split:        split,
			RepeatTarget: parseBool(cell(rec, col, "repeat_target")),
			CodeFile:     codeRel,
			Code:         code,
		})
	}
	return samples, nil
}

func resolveCodePath(codeRel, primaryBase, fallbackBase string) string {
	if filepath.IsAbs(codeRel) {
		return codeRel
	}
	p1 := filepath.Join(primaryBase, codeRel)
	if _, err := os.Stat(p1); err == nil {
		return p1
	}
	p2 := filepath.Join(fallbackBase, codeRel)
	if _, err := os.Stat(p2); err == nil {
		return p2
	}
	return p1
}

// loadHumanRatingsCSV reads human blind ratings and converts them into
// domain.ExpertRating slices indexed by sample_id.
// Columns: sample_id, expert_name, [stage], [duration_seconds], [dim_scores_json OR dim_<key>...], [total], [comment]
// Supporting both explicit dim_<key> columns and a dim_scores_json / rubric-key columns
// makes multi-assignment CSVs with different rubric keys effortless to edit.
func loadHumanRatingsCSV(path string, ds *Dataset, stageFilter string) (map[string][]domain.ExpertRating, []HumanRatingRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	sampleMap := make(map[string]SampleSpec, len(ds.Samples))
	for _, s := range ds.Samples {
		sampleMap[s.SampleID] = s
	}

	r := csv.NewReader(f)
	r.TrimLeadingSpace = true
	header, err := r.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("read human ratings header: %w", err)
	}
	col := indexColumns(header)
	for _, req := range []string{"sample_id", "expert_name"} {
		if _, ok := col[req]; !ok {
			return nil, nil, fmt.Errorf("human ratings CSV missing required column %q", req)
		}
	}

	ratings := make(map[string][]domain.ExpertRating)
	var rows []HumanRatingRow
	seq := 0
	baseTime := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)

	for rowNum := 2; ; rowNum++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("human ratings CSV row %d: %w", rowNum, err)
		}
		sampleID := strings.TrimSpace(cell(rec, col, "sample_id"))
		expertName := strings.TrimSpace(cell(rec, col, "expert_name"))
		if sampleID == "" || expertName == "" {
			continue
		}
		stage := strings.TrimSpace(cell(rec, col, "stage"))
		if stageFilter != "" && !strings.EqualFold(stage, stageFilter) {
			continue
		}
		sample, ok := sampleMap[sampleID]
		if !ok {
			continue
		}
		assign := ds.Assignments[sample.AssignmentID]

		dimScores := make(map[string]int, len(assign.Rubric))
		// First check dim_scores_json if present.
		if rawJSON := strings.TrimSpace(cell(rec, col, "dim_scores_json")); rawJSON != "" {
			var parsed map[string]int
			if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
				return nil, nil, fmt.Errorf("human ratings row %d: invalid dim_scores_json: %w", rowNum, err)
			}
			for k, v := range parsed {
				dimScores[k] = v
			}
		}
		// Then check positional/named columns: dim_<key>, <key>, or canonical aliases (functionality/robustness/quality/efficiency).
		for i, item := range assign.Rubric {
			if _, exists := dimScores[item.Key]; exists {
				continue
			}
			candidates := []string{"dim_" + item.Key, item.Key, fmt.Sprintf("dim_%d", i+1)}
			if alias := canonicalDimAlias(item); alias != "" {
				candidates = append(candidates, "dim_"+alias, alias)
			}
			for _, cName := range candidates {
				if raw := strings.TrimSpace(cell(rec, col, cName)); raw != "" {
					val, err := strconv.Atoi(raw)
					if err != nil {
						return nil, nil, fmt.Errorf("human ratings row %d (%s): invalid integer for %s: %q", rowNum, sampleID, cName, raw)
					}
					dimScores[item.Key] = val
					break
				}
			}
		}
		// Skip incomplete/unfilled template rows cleanly.
		if len(dimScores) != len(assign.Rubric) {
			continue
		}

		dims := make([]domain.HumanScore, 0, len(assign.Rubric))
		total, maxTotal := 0, 0
		for _, item := range assign.Rubric {
			sc := dimScores[item.Key]
			dims = append(dims, domain.HumanScore{
				Key:      item.Key,
				Name:     item.Name,
				Score:    sc,
				MaxScore: item.Weight,
			})
			total += sc
			maxTotal += item.Weight
		}
		if rawTotal := strings.TrimSpace(cell(rec, col, "total")); rawTotal != "" {
			if parsedTotal, err := strconv.Atoi(rawTotal); err == nil && parsedTotal != total {
				return nil, nil, fmt.Errorf("human ratings row %d (%s): total=%d disagrees with sum of dimensions=%d", rowNum, sampleID, parsedTotal, total)
			}
		}
		dur := 0
		if rawDur := strings.TrimSpace(cell(rec, col, "duration_seconds")); rawDur != "" {
			if parsedDur, err := strconv.Atoi(rawDur); err == nil && parsedDur > 0 {
				dur = parsedDur
			}
		}
		comment := strings.TrimSpace(cell(rec, col, "comment"))
		seq++
		ratings[sampleID] = append(ratings[sampleID], domain.ExpertRating{
			ID:              strconv.Itoa(seq),
			ExpertName:      expertName,
			Comment:         comment,
			Dimensions:      dims,
			Total:           total,
			MaxTotal:        maxTotal,
			DurationSeconds: dur,
			CreatedAt:       baseTime.Add(time.Duration(seq) * time.Second),
		})
		rows = append(rows, HumanRatingRow{
			SampleID:        sampleID,
			ExpertName:      expertName,
			Stage:           stage,
			DurationSeconds: dur,
			DimensionScores: dimScores,
			Total:           total,
			Comment:         comment,
		})
	}
	return ratings, rows, nil
}

func canonicalDimAlias(item domain.RubricItem) string {
	v := strings.ToLower(item.Key + " " + item.Name)
	switch {
	case strings.Contains(v, "correct") || strings.Contains(v, "function") || strings.Contains(v, "功能") || strings.Contains(v, "正确"):
		return "functionality"
	case strings.Contains(v, "robust") || strings.Contains(v, "边界") || strings.Contains(v, "鲁棒") || strings.Contains(v, "异常"):
		return "robustness"
	case strings.Contains(v, "effic") || strings.Contains(v, "效率") || strings.Contains(v, "复杂度"):
		return "efficiency"
	case strings.Contains(v, "maintain") || strings.Contains(v, "quality") || strings.Contains(v, "可读") || strings.Contains(v, "质量") || strings.Contains(v, "维护") || strings.Contains(v, "结构"):
		return "maintainability"
	default:
		return ""
	}
}

func isFunctionalityRubric(item domain.RubricItem) bool {
	return canonicalDimAlias(item) == "functionality"
}

func indexColumns(header []string) map[string]int {
	idx := make(map[string]int, len(header))
	for i, h := range header {
		h = strings.TrimPrefix(strings.TrimSpace(h), "\ufeff")
		idx[strings.ToLower(h)] = i
	}
	return idx
}

func cell(rec []string, col map[string]int, key string) string {
	i, ok := col[strings.ToLower(key)]
	if !ok || i >= len(rec) {
		return ""
	}
	return rec[i]
}

func parseBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "y":
		return true
	default:
		return false
	}
}

func codeExtension(language string) string {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "c++", "cpp":
		return ".cpp"
	case "python", "py":
		return ".py"
	case "go", "golang":
		return ".go"
	case "java":
		return ".java"
	default:
		return ".txt"
	}
}

// exportDatasetFromDB copies assignments, test cases and graded submissions out
// of MySQL into a completely standalone, anonymized benchmark dataset directory.
// It never writes to MySQL or touches fixtures/recorded_seed.json.
func exportDatasetFromDB(cfg config.Config, outDir string, assignmentFilter []uint, repeatPerAssignment int, overwrite, writeBundle bool) error {
	dsn := mysqlDriver.NewConfig()
	dsn.User = cfg.Database.Username
	dsn.Passwd = cfg.Database.Password
	dsn.Net = "tcp"
	dsn.Addr = fmt.Sprintf("%s:%d", cfg.Database.Host, cfg.Database.Port)
	dsn.DBName = cfg.Database.Name
	dsn.ParseTime = true
	dsn.Timeout = 10 * time.Second
	dsn.ReadTimeout = 30 * time.Second
	dsn.WriteTimeout = 30 * time.Second

	db, err := gorm.Open(mysql.Open(dsn.FormatDSN()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()

	if !overwrite {
		if _, err := os.Stat(filepath.Join(outDir, "assignments.json")); err == nil {
			return fmt.Errorf("%s already contains assignments.json (pass --overwrite to replace)", outDir)
		}
	}
	if err := os.MkdirAll(filepath.Join(outDir, "codes"), 0755); err != nil {
		return err
	}

	var records []store.AssignmentRecord
	q := db.Order("id asc")
	if len(assignmentFilter) > 0 {
		q = q.Where("id IN ?", assignmentFilter)
	}
	if err := q.Find(&records).Error; err != nil {
		return err
	}
	if len(records) == 0 {
		return fmt.Errorf("no assignments found in database")
	}

	var benchAssignments []BenchmarkAssignment
	var allExported []exportedSub
	sampleSeq := 0

	for idx, rec := range records {
		assignID := fmt.Sprintf("A%02d", idx+1)
		var rubric []domain.RubricItem
		if err := json.Unmarshal(rec.RubricJSON, &rubric); err != nil {
			return fmt.Errorf("assignment %d rubric: %w", rec.ID, err)
		}
		var tests []store.TestCaseRecord
		if err := db.Where("assignment_id = ?", rec.ID).Order("id asc").Find(&tests).Error; err != nil {
			return err
		}
		testList := make([]domain.TestCase, 0, len(tests))
		for _, t := range tests {
			testList = append(testList, domain.TestCase{
				Name: t.Name, Input: t.Input, Expected: t.Expected,
				Hidden: t.Hidden, Weight: t.Weight, TimeoutMS: t.TimeoutMS,
			})
		}
		benchAssignments = append(benchAssignments, BenchmarkAssignment{
			ID:            assignID,
			SourceDBID:    rec.ID,
			Title:         rec.Title,
			Language:      rec.Language,
			Description:   rec.Description,
			StarterCode:   rec.StarterCode,
			KnowledgeBase: rec.KnowledgeBase,
			Rubric:        rubric,
			TestCases:     testList,
		})

		var subs []store.SubmissionRecord
		if err := db.Where("assignment_id = ? AND status = ?", rec.ID, "graded").Order("id asc").Find(&subs).Error; err != nil {
			return err
		}
		assignDir := filepath.Join(outDir, "codes", assignID)
		if err := os.MkdirAll(assignDir, 0755); err != nil {
			return err
		}

		// Collect exported submissions for this assignment first so we can select
		// stratified repeat targets across low/mid/high score bands.
		var bucket []exportedSub
		for _, sub := range subs {
			sampleSeq++
			sampleID := fmt.Sprintf("S%03d", sampleSeq)
			relCode := filepath.ToSlash(filepath.Join("codes", assignID, sampleID+codeExtension(rec.Language)))
			if err := os.WriteFile(filepath.Join(outDir, relCode), []byte(sub.Code), 0644); err != nil {
				return err
			}
			var ev domain.Evaluation
			_ = json.Unmarshal(sub.EvaluationJSON, &ev)
			bucket = append(bucket, exportedSub{
				spec: SampleSpec{
					SampleID:     sampleID,
					AssignmentID: assignID,
					Language:     rec.Language,
					SourceGroup:  fmt.Sprintf("%s-U%02d", assignID, sub.StudentID),
					Split:        "formal",
					RepeatTarget: false,
					CodeFile:     relCode,
					Code:         sub.Code,
				},
				sourceTotal: ev.Total,
				rubric:      rubric,
			})
		}
		markStratifiedRepeats(bucket, repeatPerAssignment)
		allExported = append(allExported, bucket...)
	}

	assignPayload, err := json.MarshalIndent(benchAssignments, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "assignments.json"), append(assignPayload, '\n'), 0644); err != nil {
		return err
	}

	// Write samples.csv
	sf, err := os.Create(filepath.Join(outDir, "samples.csv"))
	if err != nil {
		return err
	}
	sw := csv.NewWriter(sf)
	_ = sw.Write([]string{"sample_id", "assignment_id", "language", "source_group", "split", "repeat_target", "code_file"})
	for _, item := range allExported {
		_ = sw.Write([]string{
			item.spec.SampleID,
			item.spec.AssignmentID,
			item.spec.Language,
			item.spec.SourceGroup,
			item.spec.Split,
			strconv.FormatBool(item.spec.RepeatTarget),
			item.spec.CodeFile,
		})
	}
	sw.Flush()
	if err := sf.Close(); err != nil {
		return err
	}

	// Write blank human_ratings_template.csv with canonical 4-dimension headers so
	// human blind raters can score across multiple assignments in one unified CSV.
	tf, err := os.Create(filepath.Join(outDir, "human_ratings_template.csv"))
	if err != nil {
		return err
	}
	tw := csv.NewWriter(tf)
	_ = tw.Write([]string{"sample_id", "assignment_id", "expert_name", "stage", "duration_seconds", "functionality", "robustness", "maintainability", "efficiency", "total", "comment"})
	for _, item := range allExported {
		_ = tw.Write([]string{item.spec.SampleID, item.spec.AssignmentID, "ExpertA", "independent", "", "", "", "", "", "", ""})
		_ = tw.Write([]string{item.spec.SampleID, item.spec.AssignmentID, "ExpertB", "independent", "", "", "", "", "", "", ""})
	}
	tw.Flush()
	if err := tf.Close(); err != nil {
		return err
	}

	if writeBundle {
		bundle := BenchmarkBundle{
			Assignments: benchAssignments,
			Samples:     make([]BenchmarkBundleSample, 0, len(allExported)),
		}
		for _, item := range allExported {
			bundle.Samples = append(bundle.Samples, BenchmarkBundleSample{
				SampleID:     item.spec.SampleID,
				AssignmentID: item.spec.AssignmentID,
				Language:     item.spec.Language,
				SourceGroup:  item.spec.SourceGroup,
				Split:        item.spec.Split,
				RepeatTarget: item.spec.RepeatTarget,
				CodeFile:     item.spec.CodeFile,
				Code:         item.spec.Code,
			})
		}
		bundleBytes, err := json.MarshalIndent(bundle, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(outDir, "dataset_bundle.json"), append(bundleBytes, '\n'), 0644); err != nil {
			return err
		}
	}

	repeatCount := 0
	for _, item := range allExported {
		if item.spec.RepeatTarget {
			repeatCount++
		}
	}
	fmt.Printf("Exported standalone dataset to %s: %d assignments, %d anonymized samples (%d marked for repeatability)\n",
		outDir, len(benchAssignments), len(allExported), repeatCount)
	return nil
}

type exportedSub struct {
	spec        SampleSpec
	sourceTotal int
	rubric      []domain.RubricItem
}

func markStratifiedRepeats(bucket []exportedSub, k int) {
	if k <= 0 || len(bucket) == 0 {
		return
	}
	if k >= len(bucket) {
		for i := range bucket {
			bucket[i].spec.RepeatTarget = true
		}
		return
	}
	order := make([]int, len(bucket))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		if bucket[order[i]].sourceTotal != bucket[order[j]].sourceTotal {
			return bucket[order[i]].sourceTotal < bucket[order[j]].sourceTotal
		}
		return bucket[order[i]].spec.SampleID < bucket[order[j]].spec.SampleID
	})
	if k == 1 {
		bucket[order[len(order)/2]].spec.RepeatTarget = true
		return
	}
	for step := 0; step < k; step++ {
		idx := step * (len(order) - 1) / (k - 1)
		bucket[order[idx]].spec.RepeatTarget = true
	}
}
