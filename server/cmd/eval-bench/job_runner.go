package main

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type LocalSampleFileInfo struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	SampleCount int    `json:"sampleCount"`
	RepeatCount int    `json:"repeatCount"`
}

type LocalCacheFileInfo struct {
	Label      string `json:"label"`
	Path       string `json:"path"`
	EntryCount int    `json:"entryCount"`
}

type LocalRatingFileInfo struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	IsTemplate bool   `json:"isTemplate"`
	RowCount   int    `json:"rowCount"`
}

type LocalTrialInfo struct {
	ExpName         string    `json:"expName"`
	ExpID           string    `json:"expId"`
	OutDir          string    `json:"outDir"`
	HasSummary      bool      `json:"hasSummary"`
	HasRuns         bool      `json:"hasRuns"`
	HasSandboxCache bool      `json:"hasSandboxCache"`
	HasBlind        bool      `json:"hasBlind"`
	RunCount        int       `json:"runCount"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

type LocalDatasetInfo struct {
	Name            string                `json:"name"`
	Dir             string                `json:"dir"`
	AssignmentCount int                   `json:"assignmentCount"`
	Languages       []string              `json:"languages"`
	HasBundle       bool                  `json:"hasBundle"`
	SampleFiles     []LocalSampleFileInfo `json:"sampleFiles"`
	SandboxCaches   []LocalCacheFileInfo  `json:"sandboxCaches"`
	RatingFiles     []LocalRatingFileInfo `json:"ratingFiles"`
	Trials          []LocalTrialInfo      `json:"trials"`
}

type DatasetsResponse struct {
	RootDir      string             `json:"rootDir"`
	ServerDir    string             `json:"serverDir"`
	ConfigPath   string             `json:"configPath"`
	ConfigExists bool               `json:"configExists"`
	Datasets     []LocalDatasetInfo `json:"datasets"`
}

type StartJobRequest struct {
	Action         string   `json:"action"` // run | analyze | export-blind
	DatasetDir     string   `json:"datasetDir"`
	SamplesFile    string   `json:"samplesFile"`
	RatingsFile    string   `json:"ratingsFile"`
	SandboxCache   string   `json:"sandboxCache"`
	Arms           []string `json:"arms"`
	Repeat         int      `json:"repeat"`
	Concurrency    int      `json:"concurrency"`
	Split          string   `json:"split"`
	ExpName        string   `json:"expName"`
	NewRun         bool     `json:"newRun"`
	RetryFailed    bool     `json:"retryFailed"`
	NoSandboxCache bool     `json:"noSandboxCache"`
	Seed           int64    `json:"seed"`
	ConfigPath     string   `json:"configPath"`
}

type JobArtifact struct {
	Name string `json:"name"`
	Path string `json:"path"`
	URL  string `json:"url"`
}

type JobSnapshot struct {
	ID             string        `json:"id"`
	Action         string        `json:"action"`
	Status         string        `json:"status"` // running | succeeded | failed | canceled
	DatasetName    string        `json:"datasetName"`
	DatasetDir     string        `json:"datasetDir"`
	ExpName        string        `json:"expName"`
	ExpID          string        `json:"expId"`
	OutDir         string        `json:"outDir"`
	CommandDisplay string        `json:"commandDisplay"`
	StartedAt      time.Time     `json:"startedAt"`
	FinishedAt     *time.Time    `json:"finishedAt,omitempty"`
	ExitCode       int           `json:"exitCode"`
	Error          string        `json:"error,omitempty"`
	Phase          string        `json:"phase"`
	Completed      int           `json:"completed"`
	Total          int           `json:"total"`
	Percent        float64       `json:"percent"`
	TotalLogLines  int           `json:"totalLogLines"`
	Logs           []string      `json:"logs"`
	Artifacts      []JobArtifact `json:"artifacts,omitempty"`
}

type jobManager struct {
	store     *dashboardStore
	serverDir string

	mu        sync.Mutex
	active    *managedJob
	history   []*JobSnapshot
	cancelFn  context.CancelFunc
	activeCmd *exec.Cmd
}

type managedJob struct {
	snap JobSnapshot
	logs []string
}

var (
	rePhase1Total   = regexp.MustCompile(`\[Phase 1/2\]\s+Running sandbox for (\d+)/(\d+)`)
	reSandboxStep   = regexp.MustCompile(`\[sandbox (\d+)/(\d+)\]`)
	rePhase2Total   = regexp.MustCompile(`\[Phase 2/2\]\s+Executing (\d+) evaluation tasks`)
	reEvalStep      = regexp.MustCompile(`^\s*\[(\d+)/(\d+)\]\s+`)
	reWroteReport   = regexp.MustCompile(`Wrote benchmark report to\s+(.+?)\s+\(`)
	reBlindExported = regexp.MustCompile(`Exported blind feedback|blind_feedback\.csv`)
)

func newJobManager(store *dashboardStore) *jobManager {
	serverDir := resolveServerWorkDir(store.rootDir)
	return &jobManager{
		store:     store,
		serverDir: serverDir,
		history:   make([]*JobSnapshot, 0, 16),
	}
}

func resolveServerWorkDir(rootDir string) string {
	// Usually rootDir is <serverDir>/eval-bench-data
	parent := filepath.Dir(rootDir)
	if _, err := os.Stat(filepath.Join(parent, "config.yaml")); err == nil {
		return parent
	}
	if _, err := os.Stat(filepath.Join(parent, "go.mod")); err == nil {
		return parent
	}
	cwd, err := os.Getwd()
	if err == nil {
		for _, cand := range []string{cwd, filepath.Dir(cwd), filepath.Dir(filepath.Dir(cwd))} {
			if _, err := os.Stat(filepath.Join(cand, "config.yaml")); err == nil {
				return cand
			}
		}
		return cwd
	}
	return parent
}

func (jm *jobManager) resolveConfigPath(requested string) (string, bool) {
	candidates := []string{}
	if strings.TrimSpace(requested) != "" {
		c := strings.TrimSpace(requested)
		if filepath.IsAbs(c) {
			candidates = append(candidates, c)
		} else {
			candidates = append(candidates, filepath.Join(jm.serverDir, c), c)
		}
	}
	candidates = append(candidates,
		filepath.Join(jm.serverDir, "config.yaml"),
		filepath.Join(filepath.Dir(jm.store.rootDir), "config.yaml"),
		"config.yaml",
	)
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, true
		}
	}
	return filepath.Join(jm.serverDir, "config.yaml"), false
}

func (jm *jobManager) scanDatasets() DatasetsResponse {
	cfgPath, cfgOK := jm.resolveConfigPath("")
	resp := DatasetsResponse{
		RootDir:      jm.store.rootDir,
		ServerDir:    jm.serverDir,
		ConfigPath:   relOrBase(jm.serverDir, cfgPath),
		ConfigExists: cfgOK,
		Datasets:     make([]LocalDatasetInfo, 0),
	}

	entries, err := os.ReadDir(jm.store.rootDir)
	if err != nil {
		return resp
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || e.Name() == "out" {
			continue
		}
		dir := filepath.Join(jm.store.rootDir, e.Name())
		if info, ok := inspectLocalDataset(dir, jm.serverDir); ok {
			resp.Datasets = append(resp.Datasets, info)
		}
	}
	// If rootDir itself is a dataset directory
	if len(resp.Datasets) == 0 {
		if info, ok := inspectLocalDataset(jm.store.rootDir, jm.serverDir); ok {
			resp.Datasets = append(resp.Datasets, info)
		}
	}
	sort.Slice(resp.Datasets, func(i, j int) bool {
		return resp.Datasets[i].Name < resp.Datasets[j].Name
	})
	return resp
}

func inspectLocalDataset(dir string, serverDir string) (LocalDatasetInfo, bool) {
	assignPath := filepath.Join(dir, "assignments.json")
	bundlePath := filepath.Join(dir, "dataset_bundle.json")
	_, errA := os.Stat(assignPath)
	_, errB := os.Stat(bundlePath)
	if errA != nil && errB != nil {
		return LocalDatasetInfo{}, false
	}

	name := filepath.Base(dir)
	assigns, order := readAssignmentsJSON(assignPath)
	langSet := make(map[string]struct{})
	for _, a := range assigns {
		if a.Language != "" {
			langSet[a.Language] = struct{}{}
		}
	}
	langs := make([]string, 0, len(langSet))
	for l := range langSet {
		langs = append(langs, l)
	}
	sort.Strings(langs)

	info := LocalDatasetInfo{
		Name:            name,
		Dir:             relOrBase(serverDir, dir),
		AssignmentCount: len(order),
		Languages:       langs,
		HasBundle:       errB == nil,
		SampleFiles:     make([]LocalSampleFileInfo, 0),
		SandboxCaches:   make([]LocalCacheFileInfo, 0),
		RatingFiles:     make([]LocalRatingFileInfo, 0),
		Trials:          make([]LocalTrialInfo, 0),
	}

	// Scan sample CSVs, rating CSVs, and root sandbox_cache.jsonl
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		fn := f.Name()
		lower := strings.ToLower(fn)
		full := filepath.Join(dir, fn)
		if strings.HasPrefix(lower, "samples") && strings.HasSuffix(lower, ".csv") {
			sc, rc := countSampleCSV(full)
			info.SampleFiles = append(info.SampleFiles, LocalSampleFileInfo{
				Name:        fn,
				Path:        relOrBase(serverDir, full),
				SampleCount: sc,
				RepeatCount: rc,
			})
		} else if strings.HasPrefix(lower, "human_ratings") && strings.HasSuffix(lower, ".csv") {
			rows := countCSVDataRows(full)
			info.RatingFiles = append(info.RatingFiles, LocalRatingFileInfo{
				Name:       fn,
				Path:       relOrBase(serverDir, full),
				IsTemplate: strings.Contains(lower, "template"),
				RowCount:   rows,
			})
		} else if lower == "sandbox_cache.jsonl" {
			cnt := countJSONLLines(full)
			info.SandboxCaches = append(info.SandboxCaches, LocalCacheFileInfo{
				Label:      fmt.Sprintf("%s（根目录预热缓存，%d 条）", fn, cnt),
				Path:       relOrBase(serverDir, full),
				EntryCount: cnt,
			})
		}
	}
	sort.Slice(info.SampleFiles, func(i, j int) bool {
		if info.SampleFiles[i].Name == "samples.csv" {
			return true
		}
		if info.SampleFiles[j].Name == "samples.csv" {
			return false
		}
		return info.SampleFiles[i].Name < info.SampleFiles[j].Name
	})

	// Scan out/<exp> directories for existing trials & reusable sandbox caches
	outRoot := filepath.Join(dir, "out")
	if outEntries, err := os.ReadDir(outRoot); err == nil {
		for _, oe := range outEntries {
			if !oe.IsDir() || strings.HasPrefix(oe.Name(), ".") {
				continue
			}
			tDir := filepath.Join(outRoot, oe.Name())
			st, _ := oe.Info()
			modTime := time.Time{}
			if st != nil {
				modTime = st.ModTime()
			}
			hasSummary := fileExists(filepath.Join(tDir, "summary.json"))
			runsFile := filepath.Join(tDir, "runs.jsonl")
			hasRuns := fileExists(runsFile)
			runCnt := 0
			if hasRuns {
				runCnt = countJSONLLines(runsFile)
				if fi, err := os.Stat(runsFile); err == nil && fi.ModTime().After(modTime) {
					modTime = fi.ModTime()
				}
			}
			cacheFile := filepath.Join(tDir, "sandbox_cache.jsonl")
			hasCache := fileExists(cacheFile)
			if hasCache {
				cnt := countJSONLLines(cacheFile)
				info.SandboxCaches = append(info.SandboxCaches, LocalCacheFileInfo{
					Label:      fmt.Sprintf("out/%s/sandbox_cache.jsonl（%d 条）", oe.Name(), cnt),
					Path:       relOrBase(serverDir, cacheFile),
					EntryCount: cnt,
				})
			}
			hasBlind := fileExists(filepath.Join(tDir, "blind", "blind_feedback.csv"))
			info.Trials = append(info.Trials, LocalTrialInfo{
				ExpName:         oe.Name(),
				ExpID:           name + "/" + oe.Name(),
				OutDir:          relOrBase(serverDir, tDir),
				HasSummary:      hasSummary,
				HasRuns:         hasRuns,
				HasSandboxCache: hasCache,
				HasBlind:        hasBlind,
				RunCount:        runCnt,
				UpdatedAt:       modTime,
			})
		}
	}
	sort.Slice(info.Trials, func(i, j int) bool {
		return info.Trials[i].UpdatedAt.After(info.Trials[j].UpdatedAt)
	})
	return info, true
}

func (jm *jobManager) startJob(req StartJobRequest) (*JobSnapshot, int, error) {
	action := strings.TrimSpace(req.Action)
	if action != "run" && action != "analyze" && action != "export-blind" {
		return nil, http.StatusBadRequest, fmt.Errorf("不支持的操作类型：%q", action)
	}

	datasetDir, err := jm.resolveDatasetPath(req.DatasetDir)
	if err != nil {
		return nil, http.StatusBadRequest, err
	}
	datasetName := filepath.Base(datasetDir)
	relDataset := relOrBase(jm.serverDir, datasetDir)

	expName := sanitizeExpName(req.ExpName)
	if action == "run" && expName == "" && !req.NewRun {
		expName = "run-" + time.Now().Format("20060102-150405")
	}
	if (action == "analyze" || action == "export-blind") && expName == "" {
		return nil, http.StatusBadRequest, fmt.Errorf("请选择要操作的已有实验批次（expName 不能为空）")
	}

	outDir := filepath.Join(datasetDir, "out", expName)
	if action == "analyze" || action == "export-blind" {
		runsPath := filepath.Join(outDir, "runs.jsonl")
		if !fileExists(runsPath) {
			return nil, http.StatusBadRequest, fmt.Errorf("未找到 %s，请先运行实验生成 runs.jsonl", relOrBase(jm.serverDir, runsPath))
		}
	}

	// Build CLI args for child invocation of the same eval-bench binary
	args := []string{action}
	displayArgs := []string{"go", "run", "./cmd/eval-bench", action}

	if action == "run" {
		cfgPath, ok := jm.resolveConfigPath(req.ConfigPath)
		if !ok {
			return nil, http.StatusBadRequest, fmt.Errorf("未找到配置文件 config.yaml（检查路径：%s）", cfgPath)
		}
		relCfg := relOrBase(jm.serverDir, cfgPath)
		args = append(args, "--config", cfgPath)
		displayArgs = append(displayArgs, "--config", relCfg)
	}

	args = append(args, "--dataset", datasetDir)
	displayArgs = append(displayArgs, "--dataset", relDataset)

	if sf := strings.TrimSpace(req.SamplesFile); sf != "" {
		resolvedSF, err := jm.resolveOptionalFile(datasetDir, sf)
		if err != nil {
			return nil, http.StatusBadRequest, err
		}
		args = append(args, "--samples", resolvedSF)
		displayArgs = append(displayArgs, "--samples", relOrBase(jm.serverDir, resolvedSF))
	}

	if rf := strings.TrimSpace(req.RatingsFile); rf != "" {
		resolvedRF, err := jm.resolveOptionalFile(datasetDir, rf)
		if err != nil {
			return nil, http.StatusBadRequest, err
		}
		args = append(args, "--ratings", resolvedRF)
		displayArgs = append(displayArgs, "--ratings", relOrBase(jm.serverDir, resolvedRF))
	}

	arms := normalizeArmList(req.Arms)
	if action == "run" || action == "analyze" {
		armStr := strings.Join(arms, ",")
		args = append(args, "--arms", armStr)
		displayArgs = append(displayArgs, "--arms", armStr)

		split := strings.TrimSpace(req.Split)
		if split == "" {
			split = "formal"
		}
		args = append(args, "--split", split)
		displayArgs = append(displayArgs, "--split", split)
	}

	if action == "run" {
		rep := req.Repeat
		if rep < 1 {
			rep = 1
		}
		if rep > 10 {
			rep = 10
		}
		conc := req.Concurrency
		if conc < 1 {
			conc = 1
		}
		if conc > 16 {
			conc = 16
		}
		args = append(args, "--repeat", strconv.Itoa(rep), "--concurrency", strconv.Itoa(conc))
		displayArgs = append(displayArgs, "--repeat", strconv.Itoa(rep), "--concurrency", strconv.Itoa(conc))

		if sc := strings.TrimSpace(req.SandboxCache); sc != "" && !req.NoSandboxCache {
			resolvedSC, err := jm.resolveOptionalFile(datasetDir, sc)
			if err != nil {
				return nil, http.StatusBadRequest, err
			}
			args = append(args, "--sandbox-cache", resolvedSC)
			displayArgs = append(displayArgs, "--sandbox-cache", relOrBase(jm.serverDir, resolvedSC))
		}
		if req.NoSandboxCache {
			args = append(args, "--no-sandbox-cache")
			displayArgs = append(displayArgs, "--no-sandbox-cache")
		}
		if req.RetryFailed {
			args = append(args, "--retry-failed")
			displayArgs = append(displayArgs, "--retry-failed")
		}
	}

	if action == "export-blind" {
		seed := req.Seed
		if seed == 0 {
			seed = 2027
		}
		args = append(args, "--seed", strconv.FormatInt(seed, 10))
		displayArgs = append(displayArgs, "--seed", strconv.FormatInt(seed, 10))
	}

	args = append(args, "--exp", expName)
	displayArgs = append(displayArgs, "--exp", expName)

	exePath, err := os.Executable()
	if err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("无法定位当前可执行文件：%w", err)
	}

	jm.mu.Lock()
	if jm.active != nil && jm.active.snap.Status == "running" {
		jm.mu.Unlock()
		return nil, http.StatusConflict, fmt.Errorf("已有任务正在运行（%s / %s），请等待完成或先点击停止", jm.active.snap.Action, jm.active.snap.ExpID)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, exePath, args...)
	cmd.Dir = jm.serverDir
	cmd.Env = os.Environ()

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		jm.mu.Unlock()
		return nil, http.StatusInternalServerError, err
	}
	cmd.Stderr = cmd.Stdout

	jobID := fmt.Sprintf("job-%d", time.Now().UnixMilli())
	mj := &managedJob{
		snap: JobSnapshot{
			ID:             jobID,
			Action:         action,
			Status:         "running",
			DatasetName:    datasetName,
			DatasetDir:     relDataset,
			ExpName:        expName,
			ExpID:          datasetName + "/" + expName,
			OutDir:         relOrBase(jm.serverDir, outDir),
			CommandDisplay: strings.Join(displayArgs, " "),
			StartedAt:      time.Now().UTC(),
			Phase:          "初始化任务…",
		},
		logs: make([]string, 0, 256),
	}

	if err := cmd.Start(); err != nil {
		cancel()
		jm.mu.Unlock()
		return nil, http.StatusInternalServerError, fmt.Errorf("启动任务失败：%w", err)
	}

	jm.active = mj
	jm.cancelFn = cancel
	jm.activeCmd = cmd
	snapCopy := jm.snapshotLocked(mj, 0)
	jm.mu.Unlock()

	go jm.watchJob(ctx, cmd, stdout, mj, outDir)
	return &snapCopy, http.StatusAccepted, nil
}

func (jm *jobManager) watchJob(ctx context.Context, cmd *exec.Cmd, r io.Reader, mj *managedJob, outDir string) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		jm.mu.Lock()
		mj.logs = append(mj.logs, line)
		if len(mj.logs) > 4000 {
			mj.logs = mj.logs[len(mj.logs)-3000:]
		}
		updateJobProgress(&mj.snap, line)
		jm.mu.Unlock()
	}

	waitErr := cmd.Wait()
	now := time.Now().UTC()

	// Refresh discovered experiments on disk regardless of exit status (partial runs are valuable)
	_ = jm.store.discover()

	jm.mu.Lock()
	mj.snap.FinishedAt = &now
	if ctx.Err() != nil {
		mj.snap.Status = "canceled"
		mj.snap.Phase = "已手动停止（已完成记录已保存在 runs.jsonl，可随时续跑）"
		mj.snap.Error = "任务已取消"
	} else if waitErr != nil {
		mj.snap.Status = "failed"
		mj.snap.Phase = "执行失败"
		mj.snap.Error = waitErr.Error()
		if ee, ok := waitErr.(*exec.ExitError); ok {
			mj.snap.ExitCode = ee.ExitCode()
		} else {
			mj.snap.ExitCode = 1
		}
	} else {
		mj.snap.Status = "succeeded"
		mj.snap.Phase = "执行完成"
		mj.snap.Percent = 100
		if mj.snap.Total > 0 {
			mj.snap.Completed = mj.snap.Total
		}
	}
	mj.snap.Artifacts = collectJobArtifacts(jm.serverDir, outDir, mj.snap.ExpID)
	finalCopy := jm.snapshotLocked(mj, 0)
	// Keep concise log tail in history
	if len(finalCopy.Logs) > 200 {
		finalCopy.Logs = finalCopy.Logs[len(finalCopy.Logs)-200:]
	}
	jm.history = append([]*JobSnapshot{&finalCopy}, jm.history...)
	if len(jm.history) > 20 {
		jm.history = jm.history[:20]
	}
	jm.cancelFn = nil
	jm.activeCmd = nil
	jm.mu.Unlock()
}

func (jm *jobManager) cancelActive() (bool, error) {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	if jm.active == nil || jm.active.snap.Status != "running" {
		return false, nil
	}
	if jm.activeCmd != nil && jm.activeCmd.Process != nil {
		_ = jm.activeCmd.Process.Signal(os.Interrupt)
	}
	if jm.cancelFn != nil {
		cancel := jm.cancelFn
		go func() {
			time.Sleep(3 * time.Second)
			cancel()
		}()
	}
	jm.active.logs = append(jm.active.logs, "[dashboard] 收到停止请求，正在优雅中断当前进程…")
	return true, nil
}

func (jm *jobManager) currentSnapshot(since int) (*JobSnapshot, []*JobSnapshot) {
	jm.mu.Lock()
	defer jm.mu.Unlock()
	var active *JobSnapshot
	if jm.active != nil {
		cp := jm.snapshotLocked(jm.active, since)
		active = &cp
	}
	hist := make([]*JobSnapshot, len(jm.history))
	copy(hist, jm.history)
	return active, hist
}

func (jm *jobManager) snapshotLocked(mj *managedJob, since int) JobSnapshot {
	cp := mj.snap
	cp.TotalLogLines = len(mj.logs)
	if since < 0 {
		since = 0
	}
	if since < len(mj.logs) {
		cp.Logs = append([]string(nil), mj.logs[since:]...)
	} else {
		cp.Logs = []string{}
	}
	return cp
}

func updateJobProgress(s *JobSnapshot, line string) {
	if m := rePhase1Total.FindStringSubmatch(line); len(m) == 3 {
		tot, _ := strconv.Atoi(m[2])
		s.Phase = "Phase 1/2 · 沙箱执行"
		s.Total = tot
		s.Completed = 0
		s.Percent = 0
		return
	}
	if strings.Contains(line, "Reusing cached sandbox evidence") {
		s.Phase = "Phase 1/2 · 已复用沙箱缓存"
		return
	}
	if m := reSandboxStep.FindStringSubmatch(line); len(m) == 3 {
		cur, _ := strconv.Atoi(m[1])
		tot, _ := strconv.Atoi(m[2])
		s.Phase = fmt.Sprintf("Phase 1/2 · 沙箱执行 (%d/%d)", cur, tot)
		s.Completed = cur
		s.Total = tot
		if tot > 0 {
			s.Percent = float64(cur) / float64(tot) * 100
		}
		return
	}
	if m := rePhase2Total.FindStringSubmatch(line); len(m) == 2 {
		tot, _ := strconv.Atoi(m[1])
		s.Phase = fmt.Sprintf("Phase 2/2 · 模型评测 (0/%d)", tot)
		s.Total = tot
		s.Completed = 0
		s.Percent = 0
		return
	}
	if m := reEvalStep.FindStringSubmatch(line); len(m) == 3 {
		cur, _ := strconv.Atoi(m[1])
		tot, _ := strconv.Atoi(m[2])
		s.Phase = fmt.Sprintf("Phase 2/2 · 模型评测 (%d/%d)", cur, tot)
		s.Completed = cur
		s.Total = tot
		if tot > 0 {
			s.Percent = float64(cur) / float64(tot) * 100
		}
		return
	}
	if reWroteReport.MatchString(line) {
		s.Phase = "已生成汇总报告"
		s.Percent = 100
	} else if reBlindExported.MatchString(line) {
		s.Phase = "已导出盲评文件"
		s.Percent = 100
	}
}

func collectJobArtifacts(serverDir, outDir, expID string) []JobArtifact {
	checks := []struct {
		rel  string
		name string
	}{
		{"summary.md", "summary.md（论文汇总表）"},
		{"per_sample_comparison.csv", "per_sample_comparison.csv"},
		{"repeatability_detail.csv", "repeatability_detail.csv"},
		{filepath.Join("blind", "blind_feedback.csv"), "blind_feedback.csv（盲评打乱表）"},
		{filepath.Join("blind", "blind_key.json"), "blind_key.json（盲评映射密钥）"},
	}
	out := make([]JobArtifact, 0)
	for _, c := range checks {
		full := filepath.Join(outDir, c.rel)
		if fileExists(full) {
			out = append(out, JobArtifact{
				Name: c.name,
				Path: relOrBase(serverDir, full),
				URL:  fmt.Sprintf("/api/artifact?exp=%s&file=%s", expID, filepath.ToSlash(c.rel)),
			})
		}
	}
	return out
}

func (jm *jobManager) resolveDatasetPath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("请选择本地数据集目录")
	}
	candidates := []string{}
	if filepath.IsAbs(raw) {
		candidates = append(candidates, raw)
	} else {
		candidates = append(candidates,
			filepath.Join(jm.store.rootDir, raw),
			filepath.Join(jm.serverDir, raw),
			raw,
		)
	}
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		if st, err := os.Stat(abs); err == nil && st.IsDir() {
			if fileExists(filepath.Join(abs, "assignments.json")) || fileExists(filepath.Join(abs, "dataset_bundle.json")) {
				return abs, nil
			}
		}
	}
	return "", fmt.Errorf("无效的数据集目录 %q（需包含 assignments.json 或 dataset_bundle.json）", raw)
}

func (jm *jobManager) resolveOptionalFile(datasetDir, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	candidates := []string{}
	if filepath.IsAbs(raw) {
		candidates = append(candidates, raw)
	} else {
		candidates = append(candidates,
			filepath.Join(jm.serverDir, raw),
			filepath.Join(datasetDir, raw),
			raw,
		)
	}
	for _, c := range candidates {
		abs, err := filepath.Abs(c)
		if err != nil {
			continue
		}
		if fileExists(abs) {
			return abs, nil
		}
	}
	return "", fmt.Errorf("找不到指定文件：%s", raw)
}

func sanitizeExpName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), ".")
	return out
}

func normalizeArmList(arms []string) []string {
	valid := map[string]bool{"B0": true, "B1": true, "B2": true}
	seen := map[string]bool{}
	out := make([]string, 0, 3)
	for _, a := range arms {
		u := strings.ToUpper(strings.TrimSpace(a))
		if valid[u] && !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return []string{"B0", "B1", "B2"}
	}
	return out
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func relOrBase(base, target string) string {
	if base != "" {
		if rel, err := filepath.Rel(base, target); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(target)
}

func countSampleCSV(path string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	r := csv.NewReader(f)
	rows, err := r.ReadAll()
	if err != nil || len(rows) < 2 {
		return 0, 0
	}
	idx := headerIndex(rows[0])
	total, rep := 0, 0
	for _, row := range rows[1:] {
		if csvCell(row, idx, "sample_id") == "" {
			continue
		}
		total++
		rt := csvCell(row, idx, "repeat_target")
		if strings.EqualFold(rt, "true") || rt == "1" {
			rep++
		}
	}
	return total, rep
}

func countCSVDataRows(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	r := csv.NewReader(f)
	rows, err := r.ReadAll()
	if err != nil || len(rows) < 2 {
		return 0
	}
	return len(rows) - 1
}

func countJSONLLines(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	n := 0
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			n++
		}
	}
	return n
}

func (jm *jobManager) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/datasets", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, jm.scanDatasets())
	})

	mux.HandleFunc("/api/jobs", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.Atoi(r.URL.Query().Get("since"))
		active, hist := jm.currentSnapshot(since)
		writeJSON(w, map[string]any{
			"active":  active,
			"history": hist,
		})
	})

	mux.HandleFunc("/api/jobs/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req StartJobRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "请求参数解析失败: "+err.Error(), http.StatusBadRequest)
			return
		}
		snap, code, err := jm.startJob(req)
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(snap)
	})

	mux.HandleFunc("/api/jobs/cancel", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		canceled, err := jm.cancelActive()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"canceled": canceled})
	})

	mux.HandleFunc("/api/artifact", func(w http.ResponseWriter, r *http.Request) {
		expID := strings.TrimSpace(r.URL.Query().Get("exp"))
		relFile := filepath.Clean(strings.TrimSpace(r.URL.Query().Get("file")))
		if expID == "" || relFile == "" || strings.HasPrefix(relFile, "..") || filepath.IsAbs(relFile) {
			http.Error(w, "invalid artifact request", http.StatusBadRequest)
			return
		}
		// Resolve outDir via dataset/expName under rootDir
		parts := strings.SplitN(expID, "/", 2)
		if len(parts) != 2 {
			http.Error(w, "invalid exp id", http.StatusBadRequest)
			return
		}
		baseOut := filepath.Join(jm.store.rootDir, parts[0], "out", parts[1])
		target := filepath.Join(baseOut, relFile)
		absBase, _ := filepath.Abs(baseOut)
		absTarget, _ := filepath.Abs(target)
		if !strings.HasPrefix(absTarget, absBase+string(filepath.Separator)) || !fileExists(absTarget) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(absTarget)))
		http.ServeFile(w, r, absTarget)
	})

	mux.HandleFunc("/api/export-html", func(w http.ResponseWriter, r *http.Request) {
		expFilter := strings.TrimSpace(r.URL.Query().Get("exp"))
		tmpFile, err := os.CreateTemp("", "codeeval-bench-*.html")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		tmpPath := tmpFile.Name()
		_ = tmpFile.Close()
		defer os.Remove(tmpPath)

		if err := jm.store.exportStandaloneHTML(tmpPath, expFilter); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		name := "codeeval-dashboard-report.html"
		if expFilter != "" {
			name = strings.ReplaceAll(expFilter, "/", "_") + "_report.html"
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		http.ServeFile(w, r, tmpPath)
	})
}
