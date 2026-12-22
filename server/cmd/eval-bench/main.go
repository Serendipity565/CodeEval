// eval-bench is a standalone offline benchmark CLI for B0 / B1 / B2 controlled
// experiments and repeatability evaluation. It reuses domain/comparison.go metrics
// without touching the Web teaching UI or mutating the production database.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"codeeval/server/internal/config"
	"codeeval/server/internal/domain"
	"codeeval/server/internal/evaluator"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Println("No subcommand specified; defaulting to 'serve' (run 'eval-bench help' for all subcommands).")
		cmdServe(nil)
		return
	}
	sub := os.Args[1]
	args := os.Args[2:]
	switch sub {
	case "export-db":
		cmdExportDB(args)
	case "run":
		cmdRun(args)
	case "analyze":
		cmdAnalyze(args)
	case "export-blind":
		cmdExportBlind(args)
	case "serve":
		cmdServe(args)
	case "-h", "--help", "help":
		printUsage()
	default:
		fmt.Fprintf(os.Stderr, "unknown subcommand %q\n\n", sub)
		printUsage()
		os.Exit(2)
	}
}

func printUsage() {
	fmt.Println(`Usage: eval-bench <subcommand> [flags]

Subcommands:
  export-db     Copy assignments and graded submissions from MySQL into a standalone anonymized dataset
  run           Run B0 / B1 / B2 controlled experiments + repeatability runs (with sandbox cache & resume)
  analyze       Compute Chapter-6 metrics (reusing comparison.go) and export summary.md / JSON / CSVs
  export-blind  Export randomized A/B feedback blind-evaluation CSV and key
  serve         Launch interactive benchmark visualization dashboard (or export standalone HTML)

Data Input Modes (supported by run / analyze / export-blind):
  1. Directory mode:    --dataset <dir>
  2. Single-file mode:  --data-file <bundle.json> [--ratings <ratings.csv>]
  3. Per-file mode:     --assignments <a.json> --samples <s.csv> [--code-dir <dir>] [--ratings <r.csv>]
  (You may also combine --dataset with individual file overrides, e.g. --dataset dir --samples dir/samples_v2.csv)

Multi-Trial Isolation:
  --exp <name>          Save this trial under <base>/out/<name> (preserves previous trials)
  --new-run             Auto-create a timestamped directory <base>/out/run-YYYYMMDD-HHMMSS
  --out <dir>           Explicit output directory
  --sandbox-cache <f>   Share sandbox_cache.jsonl across multiple trials to skip re-running Docker`)
}

type datasetFlags struct {
	datasetDir      *string
	dataFile        *string
	assignmentsFile *string
	samplesFile     *string
	codeDir         *string
	ratingsFile     *string
}

func bindDatasetFlags(fs *flag.FlagSet) datasetFlags {
	return datasetFlags{
		datasetDir:      fs.String("dataset", "", "standalone dataset directory (defaults to eval-bench-data/pilot-db if no file flags given)"),
		dataFile:        fs.String("data-file", "", "single self-contained JSON bundle file (assignments + samples + optional ratings)"),
		assignmentsFile: fs.String("assignments", "", "explicit assignments JSON file path (overrides <dataset>/assignments.json)"),
		samplesFile:     fs.String("samples", "", "explicit samples CSV file path (overrides <dataset>/samples.csv)"),
		codeDir:         fs.String("code-dir", "", "base directory for resolving relative code_file paths in samples CSV or bundle"),
		ratingsFile:     fs.String("ratings", "", "explicit human blind ratings CSV file path (overrides <dataset>/human_ratings.csv)"),
	}
}

func (f datasetFlags) toSource() DatasetSource {
	src := DatasetSource{
		DatasetDir:      strings.TrimSpace(*f.datasetDir),
		DataFile:        strings.TrimSpace(*f.dataFile),
		AssignmentsFile: strings.TrimSpace(*f.assignmentsFile),
		SamplesFile:     strings.TrimSpace(*f.samplesFile),
		CodeDir:         strings.TrimSpace(*f.codeDir),
		RatingsFile:     strings.TrimSpace(*f.ratingsFile),
	}
	if src.DatasetDir == "" && src.DataFile == "" && src.AssignmentsFile == "" && src.SamplesFile == "" {
		src.DatasetDir = detectDefaultDatasetDir()
	}
	return src
}

func detectDefaultDatasetDir() string {
	for _, cand := range []string{"eval-bench-data/codecontests-180", "eval-bench-data/codecontests-120"} {
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand
		}
	}
	if entries, err := os.ReadDir("eval-bench-data"); err == nil {
		for _, e := range entries {
			if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				return filepath.Join("eval-bench-data", e.Name())
			}
		}
	}
	return "eval-bench-data/codecontests-180"
}

func resolveRatingsPath(src DatasetSource, ds *Dataset) string {
	if strings.TrimSpace(src.RatingsFile) != "" {
		return strings.TrimSpace(src.RatingsFile)
	}
	if strings.TrimSpace(src.DatasetDir) != "" {
		return filepath.Join(src.DatasetDir, "human_ratings.csv")
	}
	if ds != nil && ds.RootDir != "" && ds.DataFile == "" {
		return filepath.Join(ds.RootDir, "human_ratings.csv")
	}
	return ""
}

func resolveOutDir(ds *Dataset, outFlag, expName string, newRun bool, now time.Time) (string, string) {
	expName = strings.TrimSpace(expName)
	outFlag = strings.TrimSpace(outFlag)
	if outFlag != "" {
		if expName == "" {
			expName = filepath.Base(outFlag)
		}
		return outFlag, expName
	}
	base := ds.RootDir
	if strings.TrimSpace(base) == "" {
		base = "."
	}
	if expName != "" {
		return filepath.Join(base, "out", expName), expName
	}
	if newRun {
		auto := "run-" + now.Format("20060102-150405")
		return filepath.Join(base, "out", auto), auto
	}
	return filepath.Join(base, "out"), ""
}

func cmdExportDB(args []string) {
	fs := flag.NewFlagSet("export-db", flag.ExitOnError)
	configPath := fs.String("config", "config.yaml", "backend configuration file")
	assignmentsFlag := fs.String("assignments", "", "comma-separated DB assignment IDs (empty = all)")
	repeatPerAssign := fs.Int("repeat-per-assignment", 3, "stratified samples per assignment marked for repeatability")
	outDir := fs.String("out", "eval-bench-data/pilot-db", "standalone dataset output directory")
	overwrite := fs.Bool("overwrite", false, "overwrite existing dataset files")
	bundle := fs.Bool("bundle", true, "also write a single-file dataset_bundle.json usable with --data-file")
	_ = fs.Parse(args)

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	ids, err := parseUintList(*assignmentsFlag)
	if err != nil {
		log.Fatal(err)
	}
	if err := exportDatasetFromDB(cfg, *outDir, ids, *repeatPerAssign, *overwrite, *bundle); err != nil {
		log.Fatal(err)
	}
}

func cmdRun(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	configPath := fs.String("config", "config.yaml", "backend configuration file")
	dFlags := bindDatasetFlags(fs)
	armsFlag := fs.String("arms", "B0,B1,B2", "comma-separated arms to execute (B0,B1,B2)")
	repeat := fs.Int("repeat", 3, "number of repeated runs for samples with repeat_target=true")
	split := fs.String("split", "formal", "sample split filter (formal, pilot, or all)")
	concurrency := fs.Int("concurrency", 2, "concurrent LLM evaluation workers")
	outDir := fs.String("out", "", "explicit output directory")
	expName := fs.String("exp", "", "experiment name (writes to <base>/out/<exp> to keep multiple trials separate)")
	newRun := fs.Bool("new-run", false, "create a new timestamped output folder <base>/out/run-YYYYMMDD-HHMMSS")
	sandboxCache := fs.String("sandbox-cache", "", "optional shared sandbox_cache.jsonl path to reuse across multiple trials")
	ratingStage := fs.String("rating-stage", "", "optional stage filter for human ratings CSV")
	retryFailed := fs.Bool("retry-failed", false, "re-run previously failed tasks in runs.jsonl")
	noSandboxCache := fs.Bool("no-sandbox-cache", false, "ignore sandbox_cache.jsonl and re-run sandbox")
	_ = fs.Parse(args)

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatal(err)
	}
	src := dFlags.toSource()
	ds, err := loadDatasetFromSource(src)
	if err != nil {
		log.Fatal(err)
	}
	arms := parseArms(*armsFlag)
	targetOut, resolvedExp := resolveOutDir(ds, *outDir, *expName, *newRun, time.Now())
	ds.ExperimentName = resolvedExp

	if err := writeExperimentMeta(targetOut, ds, src, arms, *repeat, *split); err != nil {
		log.Fatal(err)
	}

	svc := evaluator.NewService(cfg)
	err = runBenchmark(context.Background(), ds, svc, RunOptions{
		Arms:             arms,
		Repeat:           *repeat,
		Split:            *split,
		Concurrency:      *concurrency,
		OutDir:           targetOut,
		SandboxCacheFile: strings.TrimSpace(*sandboxCache),
		RetryFailed:      *retryFailed,
		NoSandboxCache:   *noSandboxCache,
	})
	if err != nil {
		log.Fatal(err)
	}

	rPath := resolveRatingsPath(src, ds)
	if err := runAnalyzeFlow(ds, filepath.Join(targetOut, "runs.jsonl"), rPath, *ratingStage, arms, *split, targetOut); err != nil {
		log.Fatal(err)
	}
}

func cmdAnalyze(args []string) {
	fs := flag.NewFlagSet("analyze", flag.ExitOnError)
	dFlags := bindDatasetFlags(fs)
	runsPath := fs.String("runs", "", "path to runs.jsonl (defaults to <out>/runs.jsonl)")
	expName := fs.String("exp", "", "experiment name under <base>/out/<exp>")
	ratingStage := fs.String("rating-stage", "", "optional stage filter for human ratings CSV")
	armsFlag := fs.String("arms", "B0,B1,B2", "comma-separated arms to include")
	split := fs.String("split", "formal", "sample split filter (formal, pilot, or all)")
	outDir := fs.String("out", "", "output directory (defaults to directory of runs.jsonl)")
	_ = fs.Parse(args)

	src := dFlags.toSource()
	ds, err := loadDatasetFromSource(src)
	if err != nil {
		log.Fatal(err)
	}
	defaultOut, resolvedExp := resolveOutDir(ds, *outDir, *expName, false, time.Now())
	ds.ExperimentName = resolvedExp

	rFile := strings.TrimSpace(*runsPath)
	if rFile == "" {
		rFile = filepath.Join(defaultOut, "runs.jsonl")
	}
	hFile := resolveRatingsPath(src, ds)
	targetOut := strings.TrimSpace(*outDir)
	if targetOut == "" {
		targetOut = filepath.Dir(rFile)
	}
	if err := runAnalyzeFlow(ds, rFile, hFile, *ratingStage, parseArms(*armsFlag), *split, targetOut); err != nil {
		log.Fatal(err)
	}
}

func cmdExportBlind(args []string) {
	fs := flag.NewFlagSet("export-blind", flag.ExitOnError)
	dFlags := bindDatasetFlags(fs)
	runsPath := fs.String("runs", "", "path to runs.jsonl (defaults to <out>/runs.jsonl)")
	expName := fs.String("exp", "", "experiment name under <base>/out/<exp>")
	outDir := fs.String("out", "", "output directory (defaults to <runs-dir>/blind)")
	seed := fs.Int64("seed", 2027, "random seed for A/B feedback shuffling")
	_ = fs.Parse(args)

	src := dFlags.toSource()
	ds, err := loadDatasetFromSource(src)
	if err != nil {
		log.Fatal(err)
	}
	defaultOut, _ := resolveOutDir(ds, "", *expName, false, time.Now())
	rFile := strings.TrimSpace(*runsPath)
	if rFile == "" {
		rFile = filepath.Join(defaultOut, "runs.jsonl")
	}
	runs, err := loadRunRecordsMap(rFile)
	if err != nil {
		log.Fatal(err)
	}
	targetOut := strings.TrimSpace(*outDir)
	if targetOut == "" {
		targetOut = filepath.Join(filepath.Dir(rFile), "blind")
	}
	if err := exportBlindFeedback(targetOut, ds, runs, *seed); err != nil {
		log.Fatal(err)
	}
}

func writeExperimentMeta(outDir string, ds *Dataset, src DatasetSource, arms []string, repeat int, split string) error {
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return err
	}
	meta := map[string]any{
		"experimentName":  ds.ExperimentName,
		"startedAt":       time.Now().UTC(),
		"datasetDir":      src.DatasetDir,
		"dataFile":        ds.DataFile,
		"assignmentsFile": ds.AssignmentsFile,
		"samplesFile":     ds.SamplesFile,
		"ratingsFile":     resolveRatingsPath(src, ds),
		"arms":            arms,
		"repeat":          repeat,
		"split":           split,
		"sampleCount":     len(filterSamplesBySplit(ds.Samples, split)),
	}
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "experiment_meta.json"), append(b, '\n'), 0644)
}

func runAnalyzeFlow(ds *Dataset, runsPath, ratingsPath, ratingStage string, arms []string, split, outDir string) error {
	runs, err := loadRunRecordsMap(runsPath)
	if err != nil {
		return err
	}
	ratings := map[string][]domain.ExpertRating{}
	for k, v := range ds.InlineRatings {
		ratings[k] = append([]domain.ExpertRating(nil), v...)
	}
	if strings.TrimSpace(ratingsPath) != "" {
		if _, statErr := os.Stat(ratingsPath); statErr == nil {
			loaded, _, err := loadHumanRatingsCSV(ratingsPath, ds, ratingStage)
			if err != nil {
				return err
			}
			ratings = loaded
			ds.RatingsFile = ratingsPath
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return statErr
		}
	}
	report := buildBenchmarkReport(ds, runs, ratings, arms, split)
	if err := writeBenchmarkOutputs(outDir, ds, report, arms); err != nil {
		return err
	}
	fmt.Printf("Wrote benchmark report to %s (summary.md, summary.json, per_sample_comparison.csv, repeatability_detail.csv)\n", outDir)
	return nil
}

func parseArms(raw string) []string {
	parts := strings.Split(raw, ",")
	seen := map[string]bool{}
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		arm := strings.ToUpper(strings.TrimSpace(p))
		if arm == "" || seen[arm] {
			continue
		}
		seen[arm] = true
		out = append(out, arm)
	}
	if len(out) == 0 {
		return []string{"B0", "B1", "B2"}
	}
	return out
}

func parseUintList(raw string) ([]uint, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]uint, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		v, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid assignment id %q: %w", p, err)
		}
		out = append(out, uint(v))
	}
	return out, nil
}
