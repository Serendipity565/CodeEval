package main

import (
	"bufio"
	"bytes"
	"embed"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"codeeval/server/internal/domain"
)

//go:embed dashboard/*
var dashboardFS embed.FS

// ExperimentMeta matches the metadata file written by cmdRun.
type ExperimentMeta struct {
	Arms            []string `json:"arms"`
	AssignmentsFile string   `json:"assignmentsFile"`
	DataFile        string   `json:"dataFile"`
	DatasetDir      string   `json:"datasetDir"`
	ExperimentName  string   `json:"experimentName"`
	RatingsFile     string   `json:"ratingsFile"`
	Repeat          int      `json:"repeat"`
	SampleCount     int      `json:"sampleCount"`
	SamplesFile     string   `json:"samplesFile"`
	Split           string   `json:"split"`
	StartedAt       string   `json:"startedAt"`
}

type ExperimentSummaryItem struct {
	ID                string    `json:"id"`
	DatasetName       string    `json:"datasetName"`
	ExperimentName    string    `json:"experimentName"`
	OutDir            string    `json:"outDir"`
	DatasetDir        string    `json:"datasetDir"`
	GeneratedAt       time.Time `json:"generatedAt"`
	SampleCount       int       `json:"sampleCount"`
	RatedSampleCount  int       `json:"ratedSampleCount"`
	RepeatSampleCount int       `json:"repeatSampleCount"`
	Languages         []string  `json:"languages"`
	Arms              []string  `json:"arms"`
}

type DashboardPayload struct {
	Meta                 ExperimentSummaryItem        `json:"meta"`
	Report               *BenchmarkReport             `json:"report"`
	Assignments          []DashboardAssignmentInfo    `json:"assignments"`
	Samples              []DashboardSampleRow         `json:"samples"`
	Agreement            *ArmAgreementStats           `json:"agreement,omitempty"`
	HumanCorrelation     map[string]*CorrelationStats `json:"humanCorrelation,omitempty"`
	BucketBreakdown      []GroupScoreStats            `json:"bucketBreakdown"`
	SourceGroupBreakdown []GroupScoreStats            `json:"sourceGroupBreakdown,omitempty"`
	AssignmentOverview   []AssignmentOverviewRow      `json:"assignmentOverview"`
	LangRepeatability    []LangRepeatabilityRow       `json:"langRepeatability,omitempty"`
	DimensionComparison  []DimensionB1B2Comparison    `json:"dimensionComparison,omitempty"`
	Retries              []RetryEventRow              `json:"retries"`
	FeedbackRichness     *FeedbackRichnessStats       `json:"feedbackRichness,omitempty"`
}

type DashboardAssignmentInfo struct {
	ID       string              `json:"id"`
	Title    string              `json:"title"`
	Language string              `json:"language"`
	Rubric   []domain.RubricItem `json:"rubric"`
}

type DashboardSampleRow struct {
	SampleID        string   `json:"sampleId"`
	AssignmentID    string   `json:"assignmentId"`
	AssignmentTitle string   `json:"assignmentTitle"`
	Language        string   `json:"language"`
	SourceGroup     string   `json:"sourceGroup,omitempty"`
	SourceCategory  string   `json:"sourceCategory,omitempty"`
	RepeatTarget    bool     `json:"repeatTarget"`
	SandboxPassed   string   `json:"sandboxPassed"`
	PassedCount     int      `json:"passedCount"`
	TotalTests      int      `json:"totalTests"`
	CompileOK       bool     `json:"compileOk"`
	SandboxBucket   string   `json:"sandboxBucket"`
	ExpertTotal     *float64 `json:"expertTotal,omitempty"`
	ExpertFunc      *float64 `json:"expertFunc,omitempty"`
	B0Func          *int     `json:"b0Func,omitempty"`
	B0FuncDiff      *float64 `json:"b0FuncDiff,omitempty"`
	B1Total         *float64 `json:"b1Total,omitempty"`
	B1Diff          *float64 `json:"b1Diff,omitempty"`
	B1Status        string   `json:"b1Status"`
	B2Total         *float64 `json:"b2Total,omitempty"`
	B2Diff          *float64 `json:"b2Diff,omitempty"`
	B2Status        string   `json:"b2Status"`
	B2MinusB1       *float64 `json:"b2MinusB1,omitempty"`
	B1RepeatRange   *float64 `json:"b1RepeatRange,omitempty"`
	B1RepeatSD      *float64 `json:"b1RepeatSd,omitempty"`
	B2RepeatRange   *float64 `json:"b2RepeatRange,omitempty"`
	B2RepeatSD      *float64 `json:"b2RepeatSd,omitempty"`
	RetryCount      int      `json:"retryCount"`
}

type CorrelationStats struct {
	Count    int     `json:"count"`
	PearsonR float64 `json:"pearsonR"`
	Spearman float64 `json:"spearmanRho"`
}

type ArmAgreementStats struct {
	PairedCount int     `json:"pairedCount"`
	B1Mean      float64 `json:"b1Mean"`
	B1SD        float64 `json:"b1Sd"`
	B2Mean      float64 `json:"b2Mean"`
	B2SD        float64 `json:"b2Sd"`
	MeanDiff    float64 `json:"meanDiff"` // B2 - B1
	DiffSD      float64 `json:"diffSd"`
	MAE         float64 `json:"mae"`
	WithinThree float64 `json:"withinThreeRate"`
	WithinFive  float64 `json:"withinFiveRate"`
	PearsonR    float64 `json:"pearsonR"`
	SpearmanRho float64 `json:"spearmanRho"`
}

type ScoreBand struct {
	Count int     `json:"count"`
	Mean  float64 `json:"mean"`
	SD    float64 `json:"sd"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
}

type GroupScoreStats struct {
	Key          string    `json:"key"`
	Label        string    `json:"label"`
	Count        int       `json:"count"`
	PassRate     float64   `json:"passRate"`
	B0           ScoreBand `json:"b0"`
	B1           ScoreBand `json:"b1"`
	B2           ScoreBand `json:"b2"`
	B2MinusB1Avg float64   `json:"b2MinusB1Avg"`
}

type AssignmentOverviewRow struct {
	AssignmentID string   `json:"assignmentId"`
	Title        string   `json:"title"`
	Language     string   `json:"language"`
	SampleCount  int      `json:"sampleCount"`
	PassRate     float64  `json:"passRate"`
	B0Mean       float64  `json:"b0Mean"`
	B1Mean       float64  `json:"b1Mean"`
	B1SD         float64  `json:"b1Sd"`
	B2Mean       float64  `json:"b2Mean"`
	B2SD         float64  `json:"b2Sd"`
	ExpertMean   *float64 `json:"expertMean,omitempty"`
	B1MAE        *float64 `json:"b1Mae,omitempty"`
	B2MAE        *float64 `json:"b2Mae,omitempty"`
}

type LangRepeatabilityRow struct {
	Language    string  `json:"language"`
	SampleCount int     `json:"sampleCount"`
	B1MeanSD    float64 `json:"b1MeanSd"`
	B2MeanSD    float64 `json:"b2MeanSd"`
	B1MeanRange float64 `json:"b1MeanRange"`
	B2MeanRange float64 `json:"b2MeanRange"`
	B1MaxRange  float64 `json:"b1MaxRange"`
	B2MaxRange  float64 `json:"b2MaxRange"`
}

type DimensionB1B2Comparison struct {
	CanonicalKey string  `json:"canonicalKey"`
	DisplayName  string  `json:"displayName"`
	MaxScore     float64 `json:"maxScore"`
	Count        int     `json:"count"`
	B1Mean       float64 `json:"b1Mean"`
	B2Mean       float64 `json:"b2Mean"`
	MeanDiff     float64 `json:"meanDiff"` // B2 - B1
	MAE          float64 `json:"mae"`
	B1RepeatSD   float64 `json:"b1RepeatSd"`
	B2RepeatSD   float64 `json:"b2RepeatSd"`
}

type RetryEventRow struct {
	SampleID     string  `json:"sampleId"`
	AssignmentID string  `json:"assignmentId"`
	Language     string  `json:"language"`
	Arm          string  `json:"arm"`
	RunIndex     int     `json:"runIndex"`
	Stage1Calls  int     `json:"stage1Calls"`
	Stage2Calls  int     `json:"stage2Calls"`
	ModelCalls   int     `json:"modelCalls"`
	TotalScore   float64 `json:"totalScore"`
	Success      bool    `json:"success"`
}

type FeedbackRichnessStats struct {
	B1AvgEvidenceChars   float64 `json:"b1AvgEvidenceChars"`
	B2AvgEvidenceChars   float64 `json:"b2AvgEvidenceChars"`
	B1AvgSuggestionChars float64 `json:"b1AvgSuggestionChars"`
	B2AvgSuggestionChars float64 `json:"b2AvgSuggestionChars"`
	B2AvgAnalysisItems   float64 `json:"b2AvgAnalysisItems"`
}

type DashboardSampleDetail struct {
	Sample        DashboardSampleRow          `json:"sample"`
	Assignment    *DashboardAssignmentInfo    `json:"assignment,omitempty"`
	Description   string                      `json:"description,omitempty"`
	Code          string                      `json:"code"`
	CodeFile      string                      `json:"codeFile,omitempty"`
	Execution     *domain.ExecutionEvidence   `json:"execution,omitempty"`
	Static        *domain.StaticEvidence      `json:"static,omitempty"`
	ExpertRatings []ExpertRatingDetail        `json:"expertRatings,omitempty"`
	RunsByArm     map[string][]SampleRunEntry `json:"runsByArm"`
}

type ExpertRatingDetail struct {
	ExpertName      string         `json:"expertName"`
	Stage           string         `json:"stage"`
	Total           int            `json:"total"`
	DimensionScores map[string]int `json:"dimensionScores,omitempty"`
	Comment         string         `json:"comment,omitempty"`
}

type SampleRunEntry struct {
	Arm           string             `json:"arm"`
	RunIndex      int                `json:"runIndex"`
	Success       bool               `json:"success"`
	RetryOccurred bool               `json:"retryOccurred"`
	Stage1Calls   int                `json:"stage1Calls"`
	Stage2Calls   int                `json:"stage2Calls"`
	ModelCalls    int                `json:"modelCalls"`
	SandboxMS     int64              `json:"sandboxMs"`
	Stage1MS      int64              `json:"stage1Ms"`
	Stage2MS      int64              `json:"stage2Ms"`
	LLMMS         int64              `json:"llmMs"`
	EndToEndMS    int64              `json:"endToEndMs"`
	ErrorKind     string             `json:"errorKind,omitempty"`
	ErrorMessage  string             `json:"errorMessage,omitempty"`
	Evaluation    *domain.Evaluation `json:"evaluation,omitempty"`
}

type StaticExportBundle struct {
	GeneratedAt   time.Time                                    `json:"generatedAt"`
	Experiments   []ExperimentSummaryItem                      `json:"experiments"`
	Payloads      map[string]*DashboardPayload                 `json:"payloads"`
	SampleDetails map[string]map[string]*DashboardSampleDetail `json:"sampleDetails"`
}

type loadedExperiment struct {
	summary  ExperimentSummaryItem
	payload  *DashboardPayload
	details  map[string]*DashboardSampleDetail
	loadedAt time.Time
}

type dashboardStore struct {
	rootDir string
	jobs    *jobManager
	mu      sync.RWMutex
	items   []ExperimentSummaryItem
	byID    map[string]*loadedExperiment
}

func cmdServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	rootDir := fs.String("root", "eval-bench-data", "Root directory containing benchmark datasets/outputs (or a single experiment out directory)")
	addr := fs.String("addr", "127.0.0.1:8090", "HTTP listen address")
	exportHTML := fs.String("export-html", "", "Export a self-contained single-file HTML dashboard to this path instead of starting a server")
	expFilter := fs.String("exp", "", "Optional experiment ID filter when using --export-html (e.g. codecontests-180/formal-180)")
	_ = fs.Parse(args)

	resolvedRoot := resolveServeRoot(*rootDir)
	store, err := newDashboardStore(resolvedRoot)
	if err != nil {
		log.Fatalf("load benchmark outputs failed: %v", err)
	}

	if strings.TrimSpace(*exportHTML) != "" {
		if len(store.items) == 0 {
			log.Fatalf("no completed benchmark experiments (summary.json) found under %q to export", resolvedRoot)
		}
		if err := store.exportStandaloneHTML(*exportHTML, strings.TrimSpace(*expFilter)); err != nil {
			log.Fatalf("export html failed: %v", err)
		}
		fmt.Printf("Exported standalone dashboard HTML to %s (%d experiment(s))\n", *exportHTML, len(store.filterItems(strings.TrimSpace(*expFilter))))
		return
	}

	mux := store.httpHandler()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatalf("listen %s failed: %v", *addr, err)
	}
	url := fmt.Sprintf("http://%s", ln.Addr().String())
	fmt.Printf("CodeEval Benchmark Dashboard ready at %s\n", url)
	fmt.Printf("Workspace root: %s (%d completed experiment(s))\n", resolvedRoot, len(store.items))
	for _, it := range store.items {
		fmt.Printf("  - %s (%d samples, rated=%d, repeat=%d)\n", it.ID, it.SampleCount, it.RatedSampleCount, it.RepeatSampleCount)
	}
	if len(store.items) == 0 {
		fmt.Println("  (No summary.json yet — open the '实验运行台' tab in your browser to run or analyze local datasets.)")
	}
	fmt.Println("Press Ctrl+C to stop.")
	if err := http.Serve(ln, mux); err != nil {
		log.Fatalf("http server error: %v", err)
	}
}

// resolveServeRoot lets users run `eval-bench` directly from an IDE (e.g. GoLand)
// regardless of whether the working directory is the package dir, server dir, or repo root.
func resolveServeRoot(rootDir string) string {
	if st, err := os.Stat(rootDir); err == nil && st.IsDir() {
		return rootDir
	}
	if rootDir != "eval-bench-data" {
		return rootDir
	}
	candidates := []string{
		filepath.Join("..", "..", "eval-bench-data"),
		filepath.Join("server", "eval-bench-data"),
		filepath.Join("SourceCode", "server", "eval-bench-data"),
	}
	for _, cand := range candidates {
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand
		}
	}
	return rootDir
}

func newDashboardStore(rootDir string) (*dashboardStore, error) {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, err
	}
	st := &dashboardStore{
		rootDir: absRoot,
		byID:    make(map[string]*loadedExperiment),
	}
	st.jobs = newJobManager(st)
	if err := st.discover(); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *dashboardStore) discover() error {
	var summaryFiles []string
	err := filepath.WalkDir(s.rootDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "codes" || name == "blind" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "summary.json" {
			summaryFiles = append(summaryFiles, path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(summaryFiles)

	items := make([]ExperimentSummaryItem, 0, len(summaryFiles))
	byID := make(map[string]*loadedExperiment, len(summaryFiles))
	for _, sf := range summaryFiles {
		outDir := filepath.Dir(sf)
		exp, err := loadExperimentDir(outDir, s.rootDir)
		if err != nil {
			log.Printf("skip %s: %v", sf, err)
			continue
		}
		id := exp.summary.ID
		if _, dup := byID[id]; dup {
			rel, _ := filepath.Rel(s.rootDir, outDir)
			id = filepath.ToSlash(rel)
			exp.summary.ID = id
			exp.payload.Meta.ID = id
		}
		items = append(items, exp.summary)
		byID[id] = exp
	}
	// Sort newest first, with larger datasets preferred on tie
	sort.Slice(items, func(i, j int) bool {
		if !items[i].GeneratedAt.Equal(items[j].GeneratedAt) {
			return items[i].GeneratedAt.After(items[j].GeneratedAt)
		}
		return items[i].SampleCount > items[j].SampleCount
	})
	s.mu.Lock()
	s.items = items
	s.byID = byID
	s.mu.Unlock()
	return nil
}

func (s *dashboardStore) filterItems(filter string) []ExperimentSummaryItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if filter == "" {
		out := make([]ExperimentSummaryItem, len(s.items))
		copy(out, s.items)
		return out
	}
	var out []ExperimentSummaryItem
	for _, it := range s.items {
		if it.ID == filter || it.ExperimentName == filter || strings.HasSuffix(it.ID, "/"+filter) {
			out = append(out, it)
		}
	}
	return out
}

func (s *dashboardStore) httpHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			http.NotFound(w, r)
			return
		}
		data, err := dashboardFS.ReadFile("dashboard/index.html")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(data)
	})

	mux.HandleFunc("/assets/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/assets/")
		if strings.Contains(name, "..") || strings.Contains(name, "/") {
			http.NotFound(w, r)
			return
		}
		data, err := dashboardFS.ReadFile("dashboard/" + name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		switch filepath.Ext(name) {
		case ".css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case ".js":
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		case ".svg":
			w.Header().Set("Content-Type", "image/svg+xml")
		}
		_, _ = w.Write(data)
	})

	mux.HandleFunc("/api/experiments", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("refresh") == "1" {
			_ = s.discover()
		}
		s.mu.RLock()
		items := append([]ExperimentSummaryItem(nil), s.items...)
		s.mu.RUnlock()
		writeJSON(w, map[string]any{"experiments": items})
	})

	mux.HandleFunc("/api/experiment", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		s.mu.RLock()
		exp, ok := s.byID[id]
		if !ok && id == "" && len(s.items) > 0 {
			exp = s.byID[s.items[0].ID]
			ok = exp != nil
		}
		s.mu.RUnlock()
		if !ok {
			http.Error(w, "experiment not found", http.StatusNotFound)
			return
		}
		writeJSON(w, exp.payload)
	})

	mux.HandleFunc("/api/sample", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		sampleID := strings.TrimSpace(r.URL.Query().Get("sample"))
		s.mu.RLock()
		exp, ok := s.byID[id]
		s.mu.RUnlock()
		if !ok {
			http.Error(w, "experiment not found", http.StatusNotFound)
			return
		}
		detail, ok := exp.details[sampleID]
		if !ok {
			http.Error(w, "sample not found", http.StatusNotFound)
			return
		}
		writeJSON(w, detail)
	})

	if s.jobs != nil {
		s.jobs.registerRoutes(mux)
	}

	return mux
}

func (s *dashboardStore) exportStandaloneHTML(outPath string, expFilter string) error {
	items := s.filterItems(expFilter)
	if len(items) == 0 {
		return fmt.Errorf("no experiments matched filter %q", expFilter)
	}
	bundle := StaticExportBundle{
		GeneratedAt:   time.Now().UTC(),
		Experiments:   items,
		Payloads:      make(map[string]*DashboardPayload, len(items)),
		SampleDetails: make(map[string]map[string]*DashboardSampleDetail, len(items)),
	}
	s.mu.RLock()
	for _, it := range items {
		if exp, ok := s.byID[it.ID]; ok {
			bundle.Payloads[it.ID] = exp.payload
			bundle.SampleDetails[it.ID] = exp.details
		}
	}
	s.mu.RUnlock()

	htmlBytes, err := dashboardFS.ReadFile("dashboard/index.html")
	if err != nil {
		return err
	}
	cssBytes, err := dashboardFS.ReadFile("dashboard/styles.css")
	if err != nil {
		return err
	}
	jsBytes, err := dashboardFS.ReadFile("dashboard/app.js")
	if err != nil {
		return err
	}
	jsonBytes, err := json.Marshal(bundle)
	if err != nil {
		return err
	}
	// Prevent accidental </script> termination inside embedded JSON (e.g. HTML/C++ code)
	safeJSON := bytes.ReplaceAll(jsonBytes, []byte("</"), []byte("<\\/"))

	htmlStr := string(htmlBytes)
	htmlStr = strings.Replace(htmlStr,
		`<link rel="stylesheet" href="/assets/styles.css">`,
		"<style>\n"+string(cssBytes)+"\n</style>", 1)
	inlineScript := fmt.Sprintf("<script>window.__BENCH_BUNDLE__ = %s;</script>\n<script>\n%s\n</script>", string(safeJSON), string(jsBytes))
	htmlStr = strings.Replace(htmlStr,
		`<script src="/assets/app.js"></script>`,
		inlineScript, 1)

	if dir := filepath.Dir(outPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	return os.WriteFile(outPath, []byte(htmlStr), 0644)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func loadExperimentDir(outDir string, rootDir string) (*loadedExperiment, error) {
	summaryPath := filepath.Join(outDir, "summary.json")
	rawSummary, err := os.ReadFile(summaryPath)
	if err != nil {
		return nil, err
	}
	var report BenchmarkReport
	if err := json.Unmarshal(rawSummary, &report); err != nil {
		return nil, fmt.Errorf("parse summary.json: %w", err)
	}

	var meta ExperimentMeta
	if rawMeta, err := os.ReadFile(filepath.Join(outDir, "experiment_meta.json")); err == nil {
		_ = json.Unmarshal(rawMeta, &meta)
	}

	datasetDir := resolveDatasetDir(outDir, rootDir, report.DatasetDir, meta.DatasetDir)
	datasetName := filepath.Base(datasetDir)
	if datasetName == "" || datasetName == "." || datasetName == string(filepath.Separator) {
		datasetName = filepath.Base(filepath.Dir(outDir))
	}
	expName := report.ExperimentName
	if expName == "" {
		expName = meta.ExperimentName
	}
	if expName == "" {
		expName = filepath.Base(outDir)
	}
	id := datasetName + "/" + expName

	// Load runs.jsonl (optional but expected)
	runs := readRunsJSONL(filepath.Join(outDir, "runs.jsonl"))

	// Load assignments.json (optional)
	assignmentsByID, assignmentOrder := readAssignmentsJSON(resolveInputFile(datasetDir, outDir, rootDir, report.AssignmentsFile, "assignments.json"))

	// Load samples.csv (optional)
	samplesByID := readSamplesCSV(resolveInputFile(datasetDir, outDir, rootDir, report.SamplesFile, "samples.csv"))

	// Load human_ratings.csv (optional)
	ratingsBySample := readExpertRatingsCSV(resolveInputFile(datasetDir, outDir, rootDir, report.RatingsFile, "human_ratings.csv"))

	// Build indexed run maps
	primaryRuns := make(map[string]map[string]RunRecord) // sampleId -> arm -> run1
	allRunsBySample := make(map[string]map[string][]RunRecord)
	retries := make([]RetryEventRow, 0)
	langSet := make(map[string]struct{})
	armSet := make(map[string]struct{})

	for _, r := range runs {
		if r.Language != "" {
			langSet[r.Language] = struct{}{}
		}
		if r.Arm != "" {
			armSet[r.Arm] = struct{}{}
		}
		if allRunsBySample[r.SampleID] == nil {
			allRunsBySample[r.SampleID] = make(map[string][]RunRecord)
		}
		allRunsBySample[r.SampleID][r.Arm] = append(allRunsBySample[r.SampleID][r.Arm], r)
		if r.RunIndex == 1 {
			if primaryRuns[r.SampleID] == nil {
				primaryRuns[r.SampleID] = make(map[string]RunRecord)
			}
			primaryRuns[r.SampleID][r.Arm] = r
		}
		if r.RetryOccurred {
			var tot float64
			if r.Evaluation != nil {
				tot = float64(r.Evaluation.Total)
			}
			retries = append(retries, RetryEventRow{
				SampleID:     r.SampleID,
				AssignmentID: r.AssignmentID,
				Language:     r.Language,
				Arm:          r.Arm,
				RunIndex:     r.RunIndex,
				Stage1Calls:  r.Stage1Calls,
				Stage2Calls:  r.Stage2Calls,
				ModelCalls:   r.ModelCalls,
				TotalScore:   tot,
				Success:      r.Success,
			})
		}
	}

	// Ensure per-sample arm runs sorted by runIndex
	for _, armMap := range allRunsBySample {
		for arm := range armMap {
			sort.Slice(armMap[arm], func(i, j int) bool {
				return armMap[arm][i].RunIndex < armMap[arm][j].RunIndex
			})
		}
	}
	sort.Slice(retries, func(i, j int) bool {
		if retries[i].Arm != retries[j].Arm {
			return retries[i].Arm < retries[j].Arm
		}
		if retries[i].SampleID != retries[j].SampleID {
			return retries[i].SampleID < retries[j].SampleID
		}
		return retries[i].RunIndex < retries[j].RunIndex
	})

	// Index repeatability detail by (arm, sampleId)
	repByArmSample := make(map[string]map[string]RepeatabilitySampleRow)
	for _, rr := range report.RepeatabilityDetail {
		if repByArmSample[rr.Arm] == nil {
			repByArmSample[rr.Arm] = make(map[string]RepeatabilitySampleRow)
		}
		repByArmSample[rr.Arm][rr.SampleID] = rr
	}

	// Build enriched samples + sample details
	dashSamples := make([]DashboardSampleRow, 0, len(report.PerSampleRows))
	details := make(map[string]*DashboardSampleDetail, len(report.PerSampleRows))

	for _, row := range report.PerSampleRows {
		if row.Language != "" {
			langSet[row.Language] = struct{}{}
		}
		spec := samplesByID[row.SampleID]
		assign, hasAssign := assignmentsByID[row.AssignmentID]

		// Determine sandbox pass details & bucket
		passedCount, totalTests := parsePassRatio(row.SandboxPassed)
		compileOK := true
		var execEv *domain.ExecutionEvidence
		var staticEv *domain.StaticEvidence
		if pMap := primaryRuns[row.SampleID]; pMap != nil {
			for _, preferred := range []string{"B0", "B1", "B2"} {
				if rec, ok := pMap[preferred]; ok && rec.Evaluation != nil {
					if execEv == nil && rec.Evaluation.Execution != nil {
						execEv = rec.Evaluation.Execution
						compileOK = execEv.CompileOK
						passedCount = execEv.Passed
						totalTests = execEv.Total
					}
					if staticEv == nil && rec.Evaluation.Static != nil {
						staticEv = rec.Evaluation.Static
					}
				}
			}
		}

		bucket := classifySandboxBucket(compileOK, passedCount, totalTests)
		srcCat := classifySourceCategory(spec.SourceGroup)

		var b2MinusB1 *float64
		if row.B1Total != nil && row.B2Total != nil {
			d := *row.B2Total - *row.B1Total
			b2MinusB1 = &d
		}
		var b1Range, b1SD, b2Range, b2SD *float64
		if m := repByArmSample["B1"]; m != nil {
			if rr, ok := m[row.SampleID]; ok {
				v1, v2 := rr.Range, rr.SampleSD
				b1Range, b1SD = &v1, &v2
			}
		}
		if m := repByArmSample["B2"]; m != nil {
			if rr, ok := m[row.SampleID]; ok {
				v1, v2 := rr.Range, rr.SampleSD
				b2Range, b2SD = &v1, &v2
			}
		}

		retryCnt := 0
		if armMap := allRunsBySample[row.SampleID]; armMap != nil {
			for _, rs := range armMap {
				for _, r := range rs {
					if r.RetryOccurred {
						retryCnt++
					}
				}
			}
		}

		title := row.AssignmentID
		if hasAssign && assign.Title != "" {
			title = assign.Title
		}
		dsRow := DashboardSampleRow{
			SampleID:        row.SampleID,
			AssignmentID:    row.AssignmentID,
			AssignmentTitle: title,
			Language:        row.Language,
			SourceGroup:     spec.SourceGroup,
			SourceCategory:  srcCat,
			RepeatTarget:    spec.RepeatTarget || b1Range != nil || b2Range != nil,
			SandboxPassed:   row.SandboxPassed,
			PassedCount:     passedCount,
			TotalTests:      totalTests,
			CompileOK:       compileOK,
			SandboxBucket:   bucket,
			ExpertTotal:     row.ExpertTotal,
			ExpertFunc:      row.ExpertFunc,
			B0Func:          row.B0Func,
			B0FuncDiff:      row.B0FuncDiff,
			B1Total:         row.B1Total,
			B1Diff:          row.B1Diff,
			B1Status:        row.B1Status,
			B2Total:         row.B2Total,
			B2Diff:          row.B2Diff,
			B2Status:        row.B2Status,
			B2MinusB1:       b2MinusB1,
			B1RepeatRange:   b1Range,
			B1RepeatSD:      b1SD,
			B2RepeatRange:   b2Range,
			B2RepeatSD:      b2SD,
			RetryCount:      retryCnt,
		}
		dashSamples = append(dashSamples, dsRow)

		// Load source code if available
		codeText := spec.Code
		if codeText == "" && spec.CodeFile != "" {
			codePath := spec.CodeFile
			if !filepath.IsAbs(codePath) {
				codePath = filepath.Join(datasetDir, codePath)
			}
			if raw, err := os.ReadFile(codePath); err == nil {
				codeText = string(raw)
			}
		}

		// Sanitize hidden execution details (match design.md 1.14)
		sanitizedExec := sanitizeExecutionEvidence(execEv)

		runsByArm := make(map[string][]SampleRunEntry)
		if armMap := allRunsBySample[row.SampleID]; armMap != nil {
			for arm, rs := range armMap {
				entries := make([]SampleRunEntry, 0, len(rs))
				for _, r := range rs {
					var evalCopy *domain.Evaluation
					if r.Evaluation != nil {
						cp := *r.Evaluation
						// Keep sample detail payload lean by omitting duplicated execution/static on every run
						cp.Execution = nil
						cp.Static = nil
						evalCopy = &cp
					}
					entries = append(entries, SampleRunEntry{
						Arm:           r.Arm,
						RunIndex:      r.RunIndex,
						Success:       r.Success,
						RetryOccurred: r.RetryOccurred,
						Stage1Calls:   r.Stage1Calls,
						Stage2Calls:   r.Stage2Calls,
						ModelCalls:    r.ModelCalls,
						SandboxMS:     r.SandboxMS,
						Stage1MS:      r.Stage1MS,
						Stage2MS:      r.Stage2MS,
						LLMMS:         r.LLMMS,
						EndToEndMS:    r.EndToEndMS,
						ErrorKind:     r.ErrorKind,
						ErrorMessage:  r.ErrorMessage,
						Evaluation:    evalCopy,
					})
				}
				runsByArm[arm] = entries
			}
		}

		var assignInfo *DashboardAssignmentInfo
		var desc string
		if hasAssign {
			assignInfo = &DashboardAssignmentInfo{
				ID:       assign.ID,
				Title:    assign.Title,
				Language: assign.Language,
				Rubric:   assign.Rubric,
			}
			desc = assign.Description
		}
		details[row.SampleID] = &DashboardSampleDetail{
			Sample:        dsRow,
			Assignment:    assignInfo,
			Description:   desc,
			Code:          codeText,
			CodeFile:      spec.CodeFile,
			Execution:     sanitizedExec,
			Static:        staticEv,
			ExpertRatings: ratingsBySample[row.SampleID],
			RunsByArm:     runsByArm,
		}
	}

	// Build languages and arms order
	langs := make([]string, 0, len(langSet))
	for k := range langSet {
		langs = append(langs, k)
	}
	sort.Strings(langs)
	arms := orderedArms(armSet, report.Arms)

	// Build assignment list
	dashAssigns := make([]DashboardAssignmentInfo, 0, len(assignmentOrder))
	for _, aid := range assignmentOrder {
		a := assignmentsByID[aid]
		dashAssigns = append(dashAssigns, DashboardAssignmentInfo{
			ID:       a.ID,
			Title:    a.Title,
			Language: a.Language,
			Rubric:   a.Rubric,
		})
	}

	// Compute supplementary analytics
	agreement := computeArmAgreement(dashSamples)
	humanCorr := computeHumanCorrelations(dashSamples)
	buckets := computeBucketBreakdown(dashSamples)
	sourceGroups := computeSourceGroupBreakdown(dashSamples)
	assignOverview := computeAssignmentOverview(dashSamples, assignmentsByID, assignmentOrder, &report)
	langRep := computeLangRepeatability(report.RepeatabilityDetail)
	dimComp := computeDimensionB1B2Comparison(dashSamples, primaryRuns, allRunsBySample)
	richness := computeFeedbackRichness(dashSamples, primaryRuns)

	summary := ExperimentSummaryItem{
		ID:                id,
		DatasetName:       datasetName,
		ExperimentName:    expName,
		OutDir:            outDir,
		DatasetDir:        datasetDir,
		GeneratedAt:       report.GeneratedAt,
		SampleCount:       report.SampleCount,
		RatedSampleCount:  report.RatedSampleCount,
		RepeatSampleCount: report.RepeatSampleCount,
		Languages:         langs,
		Arms:              arms,
	}

	payload := &DashboardPayload{
		Meta:                 summary,
		Report:               &report,
		Assignments:          dashAssigns,
		Samples:              dashSamples,
		Agreement:            agreement,
		HumanCorrelation:     humanCorr,
		BucketBreakdown:      buckets,
		SourceGroupBreakdown: sourceGroups,
		AssignmentOverview:   assignOverview,
		LangRepeatability:    langRep,
		DimensionComparison:  dimComp,
		Retries:              retries,
		FeedbackRichness:     richness,
	}

	return &loadedExperiment{
		summary:  summary,
		payload:  payload,
		details:  details,
		loadedAt: time.Now(),
	}, nil
}

func resolveDatasetDir(outDir, rootDir, reportDir, metaDir string) string {
	// Standard layout: <datasetDir>/out/<expName>
	parent := filepath.Dir(outDir)
	if filepath.Base(parent) == "out" {
		cand := filepath.Dir(parent)
		if _, err := os.Stat(filepath.Join(cand, "samples.csv")); err == nil {
			return cand
		}
		if _, err := os.Stat(filepath.Join(cand, "assignments.json")); err == nil {
			return cand
		}
		return cand
	}
	for _, cand := range []string{reportDir, metaDir} {
		if cand == "" {
			continue
		}
		if filepath.IsAbs(cand) {
			if _, err := os.Stat(cand); err == nil {
				return cand
			}
		} else {
			for _, base := range []string{filepath.Dir(rootDir), rootDir, "."} {
				p := filepath.Join(base, cand)
				if _, err := os.Stat(p); err == nil {
					return p
				}
			}
		}
	}
	return parent
}

func resolveInputFile(datasetDir, outDir, rootDir, configured, fallbackName string) string {
	candidates := []string{}
	if configured != "" {
		if filepath.IsAbs(configured) {
			candidates = append(candidates, configured)
		} else {
			candidates = append(candidates,
				filepath.Join(datasetDir, filepath.Base(configured)),
				filepath.Join(filepath.Dir(rootDir), configured),
				filepath.Join(rootDir, configured),
				configured,
			)
		}
	}
	candidates = append(candidates,
		filepath.Join(datasetDir, fallbackName),
		filepath.Join(outDir, fallbackName),
	)
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func readRunsJSONL(path string) []RunRecord {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []RunRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 256*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var r RunRecord
		if err := json.Unmarshal([]byte(line), &r); err == nil {
			out = append(out, r)
		}
	}
	return out
}

func readAssignmentsJSON(path string) (map[string]BenchmarkAssignment, []string) {
	out := make(map[string]BenchmarkAssignment)
	if path == "" {
		return out, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return out, nil
	}
	var list []BenchmarkAssignment
	if err := json.Unmarshal(raw, &list); err != nil {
		return out, nil
	}
	order := make([]string, 0, len(list))
	for _, a := range list {
		out[a.ID] = a
		order = append(order, a.ID)
	}
	return out, order
}

func readSamplesCSV(path string) map[string]SampleSpec {
	out := make(map[string]SampleSpec)
	if path == "" {
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	r := csv.NewReader(f)
	rows, err := r.ReadAll()
	if err != nil || len(rows) < 2 {
		return out
	}
	idx := headerIndex(rows[0])
	for _, row := range rows[1:] {
		sid := csvCell(row, idx, "sample_id")
		if sid == "" {
			continue
		}
		rep := strings.EqualFold(csvCell(row, idx, "repeat_target"), "true") || csvCell(row, idx, "repeat_target") == "1"
		out[sid] = SampleSpec{
			SampleID:     sid,
			AssignmentID: csvCell(row, idx, "assignment_id"),
			Language:     csvCell(row, idx, "language"),
			SourceGroup:  csvCell(row, idx, "source_group"),
			Split:        csvCell(row, idx, "split"),
			RepeatTarget: rep,
			CodeFile:     csvCell(row, idx, "code_file"),
			Code:         csvCell(row, idx, "code"),
		}
	}
	return out
}

func readExpertRatingsCSV(path string) map[string][]ExpertRatingDetail {
	out := make(map[string][]ExpertRatingDetail)
	if path == "" {
		return out
	}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	r := csv.NewReader(f)
	rows, err := r.ReadAll()
	if err != nil || len(rows) < 2 {
		return out
	}
	idx := headerIndex(rows[0])
	for _, row := range rows[1:] {
		sid := csvCell(row, idx, "sample_id")
		expert := csvCell(row, idx, "expert_name")
		if sid == "" || expert == "" {
			continue
		}
		tot, ok := parseIntCell(csvCell(row, idx, "total"))
		if !ok {
			continue
		}
		dims := make(map[string]int)
		for _, k := range []string{"functionality", "robustness", "maintainability", "efficiency"} {
			if v, ok := parseIntCell(csvCell(row, idx, k)); ok {
				dims[k] = v
			}
		}
		out[sid] = append(out[sid], ExpertRatingDetail{
			ExpertName:      expert,
			Stage:           csvCell(row, idx, "stage"),
			Total:           tot,
			DimensionScores: dims,
			Comment:         csvCell(row, idx, "comment"),
		})
	}
	return out
}

func headerIndex(hdr []string) map[string]int {
	m := make(map[string]int, len(hdr))
	for i, h := range hdr {
		h = strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))
		m[strings.ToLower(h)] = i
	}
	return m
}

func csvCell(row []string, idx map[string]int, name string) string {
	i, ok := idx[name]
	if !ok || i < 0 || i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

func parseIntCell(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	var v float64
	if _, err := fmt.Sscanf(s, "%f", &v); err != nil {
		return 0, false
	}
	return int(math.Round(v)), true
}

func parsePassRatio(s string) (int, int) {
	var p, t int
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d/%d", &p, &t); err == nil {
		return p, t
	}
	return 0, 0
}

func classifySandboxBucket(compileOK bool, passed, total int) string {
	if !compileOK {
		return "compile_error"
	}
	if total > 0 && passed == total {
		return "full_pass"
	}
	if passed == 0 {
		return "zero_pass"
	}
	return "partial_pass"
}

func classifySourceCategory(src string) string {
	lower := strings.ToLower(src)
	if lower == "" {
		return ""
	}
	if strings.Contains(lower, "incorrect") {
		return "incorrect"
	}
	if strings.Contains(lower, "solution") {
		return "solution"
	}
	return ""
}

func sanitizeExecutionEvidence(ev *domain.ExecutionEvidence) *domain.ExecutionEvidence {
	if ev == nil {
		return nil
	}
	cp := *ev
	if len(ev.Results) > 0 {
		cp.Results = make([]domain.TestResult, len(ev.Results))
		for i, tr := range ev.Results {
			if tr.Hidden {
				tr.Input = ""
				tr.Expected = ""
				tr.Actual = ""
			}
			cp.Results[i] = tr
		}
	}
	return &cp
}

func orderedArms(armSet map[string]struct{}, reportArms map[string]*ArmSummary) []string {
	for k := range reportArms {
		armSet[k] = struct{}{}
	}
	order := []string{"B0", "B1", "B2"}
	out := make([]string, 0, len(armSet))
	seen := make(map[string]bool)
	for _, a := range order {
		if _, ok := armSet[a]; ok {
			out = append(out, a)
			seen[a] = true
		}
	}
	var rest []string
	for a := range armSet {
		if !seen[a] {
			rest = append(rest, a)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

func computeArmAgreement(samples []DashboardSampleRow) *ArmAgreementStats {
	var b1s, b2s, diffs, absDiffs []float64
	within3, within5 := 0, 0
	for _, s := range samples {
		if s.B1Total != nil && s.B2Total != nil {
			v1, v2 := *s.B1Total, *s.B2Total
			b1s = append(b1s, v1)
			b2s = append(b2s, v2)
			d := v2 - v1
			ad := math.Abs(d)
			diffs = append(diffs, d)
			absDiffs = append(absDiffs, ad)
			if ad <= 3 {
				within3++
			}
			if ad <= 5 {
				within5++
			}
		}
	}
	n := len(b1s)
	if n == 0 {
		return nil
	}
	return &ArmAgreementStats{
		PairedCount: n,
		B1Mean:      meanFloat(b1s),
		B1SD:        sampleSDFloat(b1s),
		B2Mean:      meanFloat(b2s),
		B2SD:        sampleSDFloat(b2s),
		MeanDiff:    meanFloat(diffs),
		DiffSD:      sampleSDFloat(diffs),
		MAE:         meanFloat(absDiffs),
		WithinThree: float64(within3) / float64(n),
		WithinFive:  float64(within5) / float64(n),
		PearsonR:    pearsonFloat(b1s, b2s),
		SpearmanRho: spearmanFloat(b1s, b2s),
	}
}

func computeHumanCorrelations(samples []DashboardSampleRow) map[string]*CorrelationStats {
	out := make(map[string]*CorrelationStats)
	var exp1, b1s, exp2, b2s []float64
	for _, s := range samples {
		if s.ExpertTotal == nil {
			continue
		}
		if s.B1Total != nil {
			exp1 = append(exp1, *s.ExpertTotal)
			b1s = append(b1s, *s.B1Total)
		}
		if s.B2Total != nil {
			exp2 = append(exp2, *s.ExpertTotal)
			b2s = append(b2s, *s.B2Total)
		}
	}
	if len(exp1) >= 2 {
		out["B1"] = &CorrelationStats{
			Count:    len(exp1),
			PearsonR: pearsonFloat(exp1, b1s),
			Spearman: spearmanFloat(exp1, b1s),
		}
	}
	if len(exp2) >= 2 {
		out["B2"] = &CorrelationStats{
			Count:    len(exp2),
			PearsonR: pearsonFloat(exp2, b2s),
			Spearman: spearmanFloat(exp2, b2s),
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func computeBucketBreakdown(samples []DashboardSampleRow) []GroupScoreStats {
	order := []struct {
		key   string
		label string
	}{
		{"full_pass", "全部通过 (100%)"},
		{"partial_pass", "部分通过"},
		{"zero_pass", "零通过 (0%)"},
		{"compile_error", "编译错误 (CE)"},
	}
	byKey := make(map[string][]DashboardSampleRow)
	for _, s := range samples {
		byKey[s.SandboxBucket] = append(byKey[s.SandboxBucket], s)
	}
	out := make([]GroupScoreStats, 0, len(order))
	for _, item := range order {
		group := byKey[item.key]
		if len(group) == 0 {
			continue
		}
		out = append(out, aggregateGroupScores(item.key, item.label, group))
	}
	return out
}

func computeSourceGroupBreakdown(samples []DashboardSampleRow) []GroupScoreStats {
	order := []struct {
		key   string
		label string
	}{
		{"solution", "标准解组 (Solutions)"},
		{"incorrect", "缺陷解组 (Incorrect)"},
	}
	byKey := make(map[string][]DashboardSampleRow)
	for _, s := range samples {
		if s.SourceCategory != "" {
			byKey[s.SourceCategory] = append(byKey[s.SourceCategory], s)
		}
	}
	out := make([]GroupScoreStats, 0, len(order))
	for _, item := range order {
		group := byKey[item.key]
		if len(group) == 0 {
			continue
		}
		out = append(out, aggregateGroupScores(item.key, item.label, group))
	}
	return out
}

func aggregateGroupScores(key, label string, group []DashboardSampleRow) GroupScoreStats {
	var b0s, b1s, b2s, diffs, rates []float64
	for _, s := range group {
		if s.TotalTests > 0 {
			rates = append(rates, float64(s.PassedCount)/float64(s.TotalTests))
		}
		if s.B0Func != nil {
			b0s = append(b0s, float64(*s.B0Func))
		}
		if s.B1Total != nil {
			b1s = append(b1s, *s.B1Total)
		}
		if s.B2Total != nil {
			b2s = append(b2s, *s.B2Total)
		}
		if s.B2MinusB1 != nil {
			diffs = append(diffs, *s.B2MinusB1)
		}
	}
	return GroupScoreStats{
		Key:          key,
		Label:        label,
		Count:        len(group),
		PassRate:     meanFloat(rates),
		B0:           makeScoreBand(b0s),
		B1:           makeScoreBand(b1s),
		B2:           makeScoreBand(b2s),
		B2MinusB1Avg: meanFloat(diffs),
	}
}

func computeAssignmentOverview(samples []DashboardSampleRow, assigns map[string]BenchmarkAssignment, order []string, report *BenchmarkReport) []AssignmentOverviewRow {
	byAssign := make(map[string][]DashboardSampleRow)
	seen := make(map[string]bool)
	for _, s := range samples {
		byAssign[s.AssignmentID] = append(byAssign[s.AssignmentID], s)
	}
	ids := make([]string, 0, len(order))
	for _, id := range order {
		if len(byAssign[id]) > 0 {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	var extra []string
	for id := range byAssign {
		if !seen[id] {
			extra = append(extra, id)
		}
	}
	sort.Strings(extra)
	ids = append(ids, extra...)

	out := make([]AssignmentOverviewRow, 0, len(ids))
	for _, id := range ids {
		group := byAssign[id]
		var rates, b0s, b1s, b2s, exps []float64
		lang := group[0].Language
		title := group[0].AssignmentTitle
		if a, ok := assigns[id]; ok {
			if a.Title != "" {
				title = a.Title
			}
			if a.Language != "" {
				lang = a.Language
			}
		}
		for _, s := range group {
			if s.TotalTests > 0 {
				rates = append(rates, float64(s.PassedCount)/float64(s.TotalTests))
			}
			if s.B0Func != nil {
				b0s = append(b0s, float64(*s.B0Func))
			}
			if s.B1Total != nil {
				b1s = append(b1s, *s.B1Total)
			}
			if s.B2Total != nil {
				b2s = append(b2s, *s.B2Total)
			}
			if s.ExpertTotal != nil {
				exps = append(exps, *s.ExpertTotal)
			}
		}
		row := AssignmentOverviewRow{
			AssignmentID: id,
			Title:        title,
			Language:     lang,
			SampleCount:  len(group),
			PassRate:     meanFloat(rates),
			B0Mean:       meanFloat(b0s),
			B1Mean:       meanFloat(b1s),
			B1SD:         sampleSDFloat(b1s),
			B2Mean:       meanFloat(b2s),
			B2SD:         sampleSDFloat(b2s),
		}
		if len(exps) > 0 {
			m := meanFloat(exps)
			row.ExpertMean = &m
		}
		if report != nil && report.ByAssignment != nil {
			if am := report.ByAssignment[id]; am != nil {
				if a1 := am["B1"]; a1 != nil && a1.TotalMetrics != nil {
					v := a1.TotalMetrics.MeanAbsoluteError
					row.B1MAE = &v
				}
				if a2 := am["B2"]; a2 != nil && a2.TotalMetrics != nil {
					v := a2.TotalMetrics.MeanAbsoluteError
					row.B2MAE = &v
				}
			}
		}
		out = append(out, row)
	}
	return out
}

func computeLangRepeatability(rows []RepeatabilitySampleRow) []LangRepeatabilityRow {
	if len(rows) == 0 {
		return nil
	}
	byLangArm := make(map[string]map[string][]RepeatabilitySampleRow)
	for _, r := range rows {
		if byLangArm[r.Language] == nil {
			byLangArm[r.Language] = make(map[string][]RepeatabilitySampleRow)
		}
		byLangArm[r.Language][r.Arm] = append(byLangArm[r.Language][r.Arm], r)
	}
	langs := make([]string, 0, len(byLangArm))
	for l := range byLangArm {
		langs = append(langs, l)
	}
	sort.Strings(langs)

	out := make([]LangRepeatabilityRow, 0, len(langs))
	for _, l := range langs {
		b1 := byLangArm[l]["B1"]
		b2 := byLangArm[l]["B2"]
		cnt := len(b1)
		if len(b2) > cnt {
			cnt = len(b2)
		}
		var b1SDs, b2SDs, b1Rgs, b2Rgs []float64
		var b1Max, b2Max float64
		for _, r := range b1 {
			b1SDs = append(b1SDs, r.SampleSD)
			b1Rgs = append(b1Rgs, r.Range)
			if r.Range > b1Max {
				b1Max = r.Range
			}
		}
		for _, r := range b2 {
			b2SDs = append(b2SDs, r.SampleSD)
			b2Rgs = append(b2Rgs, r.Range)
			if r.Range > b2Max {
				b2Max = r.Range
			}
		}
		out = append(out, LangRepeatabilityRow{
			Language:    l,
			SampleCount: cnt,
			B1MeanSD:    meanFloat(b1SDs),
			B2MeanSD:    meanFloat(b2SDs),
			B1MeanRange: meanFloat(b1Rgs),
			B2MeanRange: meanFloat(b2Rgs),
			B1MaxRange:  b1Max,
			B2MaxRange:  b2Max,
		})
	}
	return out
}

func computeDimensionB1B2Comparison(samples []DashboardSampleRow, primary map[string]map[string]RunRecord, allRuns map[string]map[string][]RunRecord) []DimensionB1B2Comparison {
	order := []struct {
		key  string
		name string
	}{
		{"functionality", "功能正确性"},
		{"robustness", "鲁棒性 / 边界处理"},
		{"maintainability", "代码质量 / 可维护性"},
		{"efficiency", "算法效率"},
	}
	type acc struct {
		maxScore float64
		b1       []float64
		b2       []float64
		diffs    []float64
		absDiffs []float64
		b1RepSD  []float64
		b2RepSD  []float64
	}
	byKey := make(map[string]*acc)
	for _, o := range order {
		byKey[o.key] = &acc{}
	}

	for _, s := range samples {
		pm := primary[s.SampleID]
		r1, ok1 := pm["B1"]
		r2, ok2 := pm["B2"]
		if !ok1 || !ok2 || r1.Evaluation == nil || r2.Evaluation == nil {
			continue
		}
		m1 := mapCanonicalDims(r1.Evaluation.Dimensions)
		m2 := mapCanonicalDims(r2.Evaluation.Dimensions)
		for _, o := range order {
			d1, okA := m1[o.key]
			d2, okB := m2[o.key]
			if !okA || !okB {
				continue
			}
			a := byKey[o.key]
			a.maxScore = float64(d1.MaxScore)
			v1, v2 := float64(d1.Score), float64(d2.Score)
			a.b1 = append(a.b1, v1)
			a.b2 = append(a.b2, v2)
			a.diffs = append(a.diffs, v2-v1)
			a.absDiffs = append(a.absDiffs, math.Abs(v2-v1))
		}
	}

	// Per-dimension repeatability SD across repeat runs
	for _, armMap := range allRuns {
		for _, arm := range []string{"B1", "B2"} {
			rs := armMap[arm]
			if len(rs) < 2 {
				continue
			}
			perDim := make(map[string][]float64)
			for _, r := range rs {
				if r.Evaluation == nil {
					continue
				}
				for ck, d := range mapCanonicalDims(r.Evaluation.Dimensions) {
					perDim[ck] = append(perDim[ck], float64(d.Score))
				}
			}
			for ck, vals := range perDim {
				if a, ok := byKey[ck]; ok && len(vals) >= 2 {
					if arm == "B1" {
						a.b1RepSD = append(a.b1RepSD, sampleSDFloat(vals))
					} else {
						a.b2RepSD = append(a.b2RepSD, sampleSDFloat(vals))
					}
				}
			}
		}
	}

	out := make([]DimensionB1B2Comparison, 0, len(order))
	for _, o := range order {
		a := byKey[o.key]
		if len(a.b1) == 0 {
			continue
		}
		out = append(out, DimensionB1B2Comparison{
			CanonicalKey: o.key,
			DisplayName:  o.name,
			MaxScore:     a.maxScore,
			Count:        len(a.b1),
			B1Mean:       meanFloat(a.b1),
			B2Mean:       meanFloat(a.b2),
			MeanDiff:     meanFloat(a.diffs),
			MAE:          meanFloat(a.absDiffs),
			B1RepeatSD:   meanFloat(a.b1RepSD),
			B2RepeatSD:   meanFloat(a.b2RepSD),
		})
	}
	return out
}

func mapCanonicalDims(dims []domain.DimensionScore) map[string]domain.DimensionScore {
	out := make(map[string]domain.DimensionScore, len(dims))
	for idx, d := range dims {
		ck := canonicalDimKey(d.Key, d.Name, idx)
		out[ck] = d
	}
	return out
}

func canonicalDimKey(key, name string, idx int) string {
	combined := strings.ToLower(key + " " + name)
	switch {
	case strings.Contains(combined, "correct") || strings.Contains(combined, "function") || strings.Contains(combined, "功能") || strings.Contains(combined, "正确"):
		return "functionality"
	case strings.Contains(combined, "robust") || strings.Contains(combined, "边界") || strings.Contains(combined, "鲁棒") || strings.Contains(combined, "异常"):
		return "robustness"
	case strings.Contains(combined, "efficien") || strings.Contains(combined, "效率") || strings.Contains(combined, "复杂"):
		return "efficiency"
	case strings.Contains(combined, "maintain") || strings.Contains(combined, "quality") || strings.Contains(combined, "可读") || strings.Contains(combined, "结构") || strings.Contains(combined, "质量"):
		return "maintainability"
	}
	fallbacks := []string{"functionality", "robustness", "maintainability", "efficiency"}
	if idx >= 0 && idx < len(fallbacks) {
		return fallbacks[idx]
	}
	return key
}

func computeFeedbackRichness(samples []DashboardSampleRow, primary map[string]map[string]RunRecord) *FeedbackRichnessStats {
	var b1Ev, b2Ev, b1Sug, b2Sug, b2An []float64
	for _, s := range samples {
		pm := primary[s.SampleID]
		if r1, ok := pm["B1"]; ok && r1.Evaluation != nil {
			evChars, sugChars := 0, 0
			for _, d := range r1.Evaluation.Dimensions {
				evChars += len([]rune(d.Evidence))
				sugChars += len([]rune(d.Suggestion))
			}
			b1Ev = append(b1Ev, float64(evChars))
			b1Sug = append(b1Sug, float64(sugChars))
		}
		if r2, ok := pm["B2"]; ok && r2.Evaluation != nil {
			evChars, sugChars := 0, 0
			for _, d := range r2.Evaluation.Dimensions {
				evChars += len([]rune(d.Evidence))
				sugChars += len([]rune(d.Suggestion))
			}
			b2Ev = append(b2Ev, float64(evChars))
			b2Sug = append(b2Sug, float64(sugChars))
			b2An = append(b2An, float64(len(r2.Evaluation.Analysis)))
		}
	}
	if len(b1Ev) == 0 && len(b2Ev) == 0 {
		return nil
	}
	return &FeedbackRichnessStats{
		B1AvgEvidenceChars:   meanFloat(b1Ev),
		B2AvgEvidenceChars:   meanFloat(b2Ev),
		B1AvgSuggestionChars: meanFloat(b1Sug),
		B2AvgSuggestionChars: meanFloat(b2Sug),
		B2AvgAnalysisItems:   meanFloat(b2An),
	}
}

func makeScoreBand(vals []float64) ScoreBand {
	if len(vals) == 0 {
		return ScoreBand{}
	}
	mn, mx := vals[0], vals[0]
	for _, v := range vals[1:] {
		if v < mn {
			mn = v
		}
		if v > mx {
			mx = v
		}
	}
	return ScoreBand{
		Count: len(vals),
		Mean:  meanFloat(vals),
		SD:    sampleSDFloat(vals),
		Min:   mn,
		Max:   mx,
	}
}

func meanFloat(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	var sum float64
	for _, v := range vals {
		sum += v
	}
	return sum / float64(len(vals))
}

func sampleSDFloat(vals []float64) float64 {
	if len(vals) < 2 {
		return 0
	}
	m := meanFloat(vals)
	var sum float64
	for _, v := range vals {
		d := v - m
		sum += d * d
	}
	return math.Sqrt(sum / float64(len(vals)-1))
}

func pearsonFloat(xs, ys []float64) float64 {
	if len(xs) < 2 || len(xs) != len(ys) {
		return 0
	}
	mx, my := meanFloat(xs), meanFloat(ys)
	var num, dx2, dy2 float64
	for i := range xs {
		dx := xs[i] - mx
		dy := ys[i] - my
		num += dx * dy
		dx2 += dx * dx
		dy2 += dy * dy
	}
	den := math.Sqrt(dx2 * dy2)
	if den == 0 {
		return 0
	}
	return num / den
}

func spearmanFloat(xs, ys []float64) float64 {
	if len(xs) < 2 || len(xs) != len(ys) {
		return 0
	}
	return pearsonFloat(rankFloats(xs), rankFloats(ys))
}

func rankFloats(vals []float64) []float64 {
	type pair struct {
		v float64
		i int
	}
	ps := make([]pair, len(vals))
	for i, v := range vals {
		ps[i] = pair{v: v, i: i}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].v < ps[j].v })
	ranks := make([]float64, len(vals))
	for i := 0; i < len(ps); {
		j := i
		for j+1 < len(ps) && ps[j+1].v == ps[i].v {
			j++
		}
		avg := float64(i+j)/2.0 + 1.0
		for k := i; k <= j; k++ {
			ranks[ps[k].i] = avg
		}
		i = j + 1
	}
	return ranks
}
