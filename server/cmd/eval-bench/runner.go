package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"codeeval/server/internal/domain"
	"codeeval/server/internal/evaluator"
)

type SandboxCacheEntry struct {
	SampleID     string                    `json:"sampleId"`
	AssignmentID string                    `json:"assignmentId"`
	Language     string                    `json:"language"`
	SandboxMS    int64                     `json:"sandboxMs"`
	Execution    *domain.ExecutionEvidence `json:"execution,omitempty"`
	Error        string                    `json:"error,omitempty"`
	Timestamp    time.Time                 `json:"timestamp"`
}

type RunRecord struct {
	SampleID      string             `json:"sampleId"`
	AssignmentID  string             `json:"assignmentId"`
	Language      string             `json:"language"`
	Arm           string             `json:"arm"`
	RunIndex      int                `json:"runIndex"`
	Timestamp     time.Time          `json:"timestamp"`
	SandboxMS     int64              `json:"sandboxMs"`
	Stage1MS      int64              `json:"stage1Ms"`
	Stage2MS      int64              `json:"stage2Ms"`
	LLMMS         int64              `json:"llmMs"`
	EndToEndMS    int64              `json:"endToEndMs"`
	Stage1Calls   int                `json:"stage1Calls"`
	Stage2Calls   int                `json:"stage2Calls"`
	ModelCalls    int                `json:"modelCalls"`
	RetryOccurred bool               `json:"retryOccurred"`
	Success       bool               `json:"success"`
	ErrorKind     string             `json:"errorKind"`
	ErrorMessage  string             `json:"errorMessage,omitempty"`
	Evaluation    *domain.Evaluation `json:"evaluation,omitempty"`
}

type RunKey struct {
	SampleID string
	Arm      string
	RunIndex int
}

type RunOptions struct {
	Arms             []string
	Repeat           int
	Split            string
	Concurrency      int
	OutDir           string
	SandboxCacheFile string
	RetryFailed      bool
	NoSandboxCache   bool
}

type BenchEvaluator interface {
	RunSandbox(ctx context.Context, assignment domain.Assignment, code string) (*domain.ExecutionEvidence, int64, error)
	EvaluateB0(assignment domain.Assignment, code string, execution *domain.ExecutionEvidence) evaluator.BenchmarkRunDetail
	EvaluateB1(ctx context.Context, assignment domain.Assignment, code string, execution *domain.ExecutionEvidence) (evaluator.BenchmarkRunDetail, error)
	EvaluateB2(ctx context.Context, assignment domain.Assignment, code string, execution *domain.ExecutionEvidence) (evaluator.BenchmarkRunDetail, error)
}

func runBenchmark(ctx context.Context, ds *Dataset, svc BenchEvaluator, opts RunOptions) error {
	if err := os.MkdirAll(opts.OutDir, 0755); err != nil {
		return err
	}
	if opts.Concurrency < 1 {
		opts.Concurrency = 1
	}
	if opts.Repeat < 1 {
		opts.Repeat = 1
	}

	selected := filterSamplesBySplit(ds.Samples, opts.Split)
	if len(selected) == 0 {
		return fmt.Errorf("no samples matched split=%q", opts.Split)
	}

	cachePath := strings.TrimSpace(opts.SandboxCacheFile)
	if cachePath == "" {
		cachePath = filepath.Join(opts.OutDir, "sandbox_cache.jsonl")
	}
	if err := os.MkdirAll(filepath.Dir(cachePath), 0755); err != nil {
		return err
	}
	runsPath := filepath.Join(opts.OutDir, "runs.jsonl")

	// Phase 1: Sandbox execution (once per sample, cached & shared across B0/B1/B2).
	sandboxCache := map[string]SandboxCacheEntry{}
	if !opts.NoSandboxCache {
		loaded, err := loadSandboxCache(cachePath)
		if err != nil {
			return err
		}
		sandboxCache = loaded
	}

	cacheWriter, err := newJSONLWriter(cachePath)
	if err != nil {
		return err
	}
	defer cacheWriter.Close()

	needSandbox := make([]SampleSpec, 0, len(selected))
	for _, s := range selected {
		if entry, ok := sandboxCache[s.SampleID]; ok && entry.Error == "" {
			continue
		}
		needSandbox = append(needSandbox, s)
	}
	if len(needSandbox) > 0 {
		fmt.Printf("[Phase 1/2] Running sandbox for %d/%d samples (cached: %d)...\n", len(needSandbox), len(selected), len(selected)-len(needSandbox))
		for i, s := range needSandbox {
			assign := ds.Assignments[s.AssignmentID].toDomain()
			execEv, elapsed, runErr := svc.RunSandbox(ctx, assign, s.Code)
			entry := SandboxCacheEntry{
				SampleID:     s.SampleID,
				AssignmentID: s.AssignmentID,
				Language:     s.Language,
				SandboxMS:    elapsed,
				Execution:    execEv,
				Timestamp:    time.Now().UTC(),
			}
			if runErr != nil {
				entry.Error = runErr.Error()
				fmt.Printf("  [sandbox %d/%d] %s (%s) ERROR: %v\n", i+1, len(needSandbox), s.SampleID, s.AssignmentID, runErr)
			} else {
				passed, total := 0, 0
				if execEv != nil {
					passed, total = execEv.Passed, execEv.Total
				}
				fmt.Printf("  [sandbox %d/%d] %s (%s) passed=%d/%d (%dms)\n", i+1, len(needSandbox), s.SampleID, s.AssignmentID, passed, total, elapsed)
			}
			sandboxCache[s.SampleID] = entry
			if err := cacheWriter.Append(entry); err != nil {
				return err
			}
		}
	} else {
		fmt.Printf("[Phase 1/2] Reusing cached sandbox evidence for all %d samples.\n", len(selected))
	}

	// Phase 2: Run B0 / B1 / B2 + repeatability runs with resume support.
	existingRuns, err := loadRunRecordsMap(runsPath)
	if err != nil {
		return err
	}
	runWriter, err := newJSONLWriter(runsPath)
	if err != nil {
		return err
	}
	defer runWriter.Close()

	type taskItem struct {
		sample   SampleSpec
		arm      string
		runIndex int
	}
	var queue []taskItem
	for _, arm := range opts.Arms {
		for _, s := range selected {
			runs := 1
			if s.RepeatTarget && arm != "B0" && opts.Repeat > 1 {
				runs = opts.Repeat
			}
			for r := 1; r <= runs; r++ {
				key := RunKey{SampleID: s.SampleID, Arm: arm, RunIndex: r}
				if prev, exists := existingRuns[key]; exists {
					if prev.Success || !opts.RetryFailed {
						continue
					}
				}
				queue = append(queue, taskItem{sample: s, arm: arm, runIndex: r})
			}
		}
	}

	if len(queue) == 0 {
		fmt.Println("[Phase 2/2] All scheduled runs already completed in runs.jsonl.")
		return nil
	}
	fmt.Printf("[Phase 2/2] Executing %d evaluation tasks (arms=%s, repeat=%d, concurrency=%d)...\n",
		len(queue), strings.Join(opts.Arms, ","), opts.Repeat, opts.Concurrency)

	sem := make(chan struct{}, opts.Concurrency)
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var writeErr error
	var doneCount int
	var countMu sync.Mutex

	for _, item := range queue {
		item := item
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()

			rec := executeOneTask(ctx, ds, svc, sandboxCache[item.sample.SampleID], item.sample, item.arm, item.runIndex)
			if err := runWriter.Append(rec); err != nil {
				errMu.Lock()
				if writeErr == nil {
					writeErr = err
				}
				errMu.Unlock()
			}
			countMu.Lock()
			doneCount++
			cur := doneCount
			countMu.Unlock()

			if rec.Success && rec.Evaluation != nil {
				fmt.Printf("  [%d/%d] %s %s#run%d OK total=%d calls=%d retry=%t llm=%dms e2e=%dms\n",
					cur, len(queue), rec.SampleID, rec.Arm, rec.RunIndex, rec.Evaluation.Total, rec.ModelCalls, rec.RetryOccurred, rec.LLMMS, rec.EndToEndMS)
			} else {
				fmt.Printf("  [%d/%d] %s %s#run%d FAIL kind=%s calls=%d err=%s\n",
					cur, len(queue), rec.SampleID, rec.Arm, rec.RunIndex, rec.ErrorKind, rec.ModelCalls, rec.ErrorMessage)
			}
		}()
	}
	wg.Wait()
	return writeErr
}

func executeOneTask(ctx context.Context, ds *Dataset, svc BenchEvaluator, sb SandboxCacheEntry, sample SampleSpec, arm string, runIdx int) RunRecord {
	rec := RunRecord{
		SampleID:     sample.SampleID,
		AssignmentID: sample.AssignmentID,
		Language:     sample.Language,
		Arm:          arm,
		RunIndex:     runIdx,
		Timestamp:    time.Now().UTC(),
		SandboxMS:    sb.SandboxMS,
		ErrorKind:    "none",
	}
	if sb.Error != "" {
		rec.ErrorKind = "sandbox_error"
		rec.ErrorMessage = sb.Error
		rec.EndToEndMS = sb.SandboxMS
		return rec
	}
	assign := ds.Assignments[sample.AssignmentID].toDomain()
	switch arm {
	case "B0":
		detail := svc.EvaluateB0(assign, sample.Code, sb.Execution)
		ev := detail.Evaluation
		ev.DurationMS = sb.SandboxMS + ev.DurationMS
		rec.EndToEndMS = ev.DurationMS
		rec.Success = true
		rec.Evaluation = &ev
	case "B1":
		detail, err := svc.EvaluateB1(ctx, assign, sample.Code, sb.Execution)
		rec.Stage1MS = detail.Stage1MS
		rec.Stage2MS = detail.Stage2MS
		rec.LLMMS = detail.LLMMS
		rec.Stage1Calls = detail.Stage1Calls
		rec.Stage2Calls = detail.Stage2Calls
		rec.ModelCalls = detail.Stage1Calls + detail.Stage2Calls
		rec.RetryOccurred = detail.Stage2Calls > 1
		rec.EndToEndMS = sb.SandboxMS + detail.LLMMS
		if err != nil {
			rec.ErrorKind = classifyEvalError(err)
			rec.ErrorMessage = err.Error()
			return rec
		}
		ev := detail.Evaluation
		ev.DurationMS = rec.EndToEndMS
		rec.Success = true
		rec.Evaluation = &ev
	case "B2":
		detail, err := svc.EvaluateB2(ctx, assign, sample.Code, sb.Execution)
		rec.Stage1MS = detail.Stage1MS
		rec.Stage2MS = detail.Stage2MS
		rec.LLMMS = detail.LLMMS
		rec.Stage1Calls = detail.Stage1Calls
		rec.Stage2Calls = detail.Stage2Calls
		rec.ModelCalls = detail.Stage1Calls + detail.Stage2Calls
		rec.RetryOccurred = detail.Stage1Calls > 1 || detail.Stage2Calls > 1
		rec.EndToEndMS = sb.SandboxMS + detail.LLMMS
		if err != nil {
			rec.ErrorKind = classifyEvalError(err)
			rec.ErrorMessage = err.Error()
			return rec
		}
		ev := detail.Evaluation
		ev.DurationMS = rec.EndToEndMS
		rec.Success = true
		rec.Evaluation = &ev
	default:
		rec.ErrorKind = "api_error"
		rec.ErrorMessage = fmt.Sprintf("unknown arm %q", arm)
	}
	return rec
}

func classifyEvalError(err error) string {
	if errors.Is(err, evaluator.ErrAIOutputTruncated) {
		return "truncated"
	}
	var moErr *evaluator.ModelOutputError
	if errors.As(err, &moErr) {
		return "format_validation"
	}
	return "api_error"
}

func filterSamplesBySplit(samples []SampleSpec, split string) []SampleSpec {
	split = strings.TrimSpace(strings.ToLower(split))
	if split == "" || split == "all" {
		return samples
	}
	out := make([]SampleSpec, 0, len(samples))
	for _, s := range samples {
		if strings.ToLower(s.Split) == split {
			out = append(out, s)
		}
	}
	return out
}

type jsonlWriter struct {
	mu   sync.Mutex
	file *os.File
}

func newJSONLWriter(path string) (*jsonlWriter, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, err
	}
	return &jsonlWriter{file: f}, nil
}

func (w *jsonlWriter) Append(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, err := w.file.Write(append(b, '\n')); err != nil {
		return err
	}
	return w.file.Sync()
}

func (w *jsonlWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.file.Close()
}

func loadSandboxCache(path string) (map[string]SandboxCacheEntry, error) {
	out := map[string]SandboxCacheEntry{}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 128*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var entry SandboxCacheEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		out[entry.SampleID] = entry
	}
	return out, sc.Err()
}

func loadRunRecordsMap(path string) (map[RunKey]RunRecord, error) {
	out := map[RunKey]RunRecord{}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 128*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec RunRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		out[RunKey{SampleID: rec.SampleID, Arm: rec.Arm, RunIndex: rec.RunIndex}] = rec
	}
	return out, sc.Err()
}
