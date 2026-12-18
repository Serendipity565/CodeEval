package evaluator

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"codeeval/server/internal/config"
	"codeeval/server/internal/domain"
	"codeeval/server/internal/sandbox"
)

type Service struct {
	deepseek         *DeepSeekClient
	maxCodeBytes     int
	detection        *detectionRouter
	sandbox          executionRunner
	aiSampleStore    AISampleStore
	calibrationStore CalibrationStore
	aiSampleMu       sync.Mutex
	aiSampleFlights  map[string]chan struct{}
}

type AISampleStore interface {
	LoadAISampleBank(context.Context, string, string) (*domain.AISampleBank, error)
	SaveAISampleBank(context.Context, string, domain.AISampleBank) error
}

// SetAISampleStore is called once at server startup, before requests are served.
func (s *Service) SetAISampleStore(repository AISampleStore) { s.aiSampleStore = repository }

// SetCalibrationStore is called once at server startup, before requests are served.
func (s *Service) SetCalibrationStore(repository CalibrationStore) { s.calibrationStore = repository }

type executionRunner interface {
	Enabled() bool
	Run(context.Context, string, string, []domain.TestCase) (*domain.ExecutionEvidence, error)
}

func applyExecutionEvidence(result *domain.Evaluation, assignment domain.Assignment, execution *domain.ExecutionEvidence) {
	if execution == nil {
		return
	}
	result.Execution = execution
	if result.Static != nil {
		merged := MergeStaticEvidence(*result.Static, execution)
		result.Static = &merged
	}
	result.Verified = false
	for i := range result.Dimensions {
		item := assignment.Rubric[i]
		if !isFunctionalityCriterion(item) || execution.TotalWeight <= 0 {
			continue
		}
		ratio := 0.0
		if execution.TotalWeight > 0 {
			ratio = float64(execution.PassedWeight) / float64(execution.TotalWeight)
		}
		result.Dimensions[i].Score = int(math.Round(float64(item.Weight) * ratio))
		result.Dimensions[i].Unscored = false
		result.Dimensions[i].Confidence = 1
		result.Dimensions[i].Verified = true
		result.Dimensions[i].EvidenceType = "execution"
		if !execution.CompileOK {
			result.Dimensions[i].Evidence = "沙箱编译失败：" + strings.TrimSpace(execution.CompileError)
		} else {
			result.Dimensions[i].Evidence = fmt.Sprintf("沙箱测试通过 %d/%d，按测试权重通过 %d/%d", execution.Passed, execution.Total, execution.PassedWeight, execution.TotalWeight)
		}
	}
	result.Total = 0
	confidence := 0.0
	for _, dimension := range result.Dimensions {
		result.Total += dimension.Score
		confidence += dimension.Confidence
	}
	if len(result.Dimensions) > 0 {
		result.Confidence = confidence / float64(len(result.Dimensions))
	}
	domain.NormalizeLegacyEvaluation(result)
}

func NewService(cfg config.Config) *Service {
	s := &Service{
		deepseek:     NewDeepSeekClient(cfg.DeepSeek.BaseURL, cfg.DeepSeek.APIKey, cfg.DeepSeek.Model, cfg.DeepSeek.TimeoutSecs, cfg.DeepSeek.MaxTokens),
		maxCodeBytes: cfg.DeepSeek.MaxCodeBytes,
		sandbox:      sandbox.New(cfg.Sandbox.Enabled, cfg.Sandbox.RunnerURL, cfg.Sandbox.RunnerToken, time.Duration(cfg.Sandbox.JobTimeoutSeconds)*time.Second),
	}
	local := NewLocalDetectorClient(cfg.AIDetection.URL, cfg.AIDetection.Token, time.Duration(cfg.AIDetection.TimeoutSecs)*time.Second)
	local.requiredDevice = cfg.AIDetection.Device
	s.detection = newDetectionRouter(cfg.AIDetection.Provider, local, s)
	return s
}

func (s *Service) Evaluate(ctx context.Context, assignment domain.Assignment, code string, history []domain.Submission) (result domain.Evaluation, err error) {
	started := time.Now()
	defer func() {
		if err == nil {
			result.DurationMS = time.Since(started).Milliseconds()
		}
	}()
	execution, err := s.sandbox.Run(ctx, assignment.Language, code, assignment.TestCases)
	if err != nil {
		return domain.Evaluation{}, err
	}
	if !assignment.LLMEvaluationEnabled {
		result := evaluateLocal(assignment.Language, code, assignment.Rubric)
		result.Provider = "rules"
		applyExecutionEvidence(&result, assignment, execution)
		domain.NormalizeLegacyEvaluation(&result)
		return result, nil
	}
	if s.deepseek.APIKeyMissing() {
		return domain.Evaluation{}, fmt.Errorf("DeepSeek API key is not configured")
	}
	if len([]byte(code)) > s.maxCodeBytes {
		return domain.Evaluation{}, fmt.Errorf("code exceeds the %d byte LLM evaluation limit", s.maxCodeBytes)
	}
	var calibration *domain.CalibrationMemory
	if s.calibrationStore != nil && strings.TrimSpace(assignment.ID) != "" {
		if loaded, loadErr := s.calibrationStore.ActiveCalibrationMemory(ctx, assignment.ID); loadErr == nil {
			calibration = loaded
		}
	}
	return s.deepseek.EvaluateWithCalibration(ctx, assignment, code, history, execution, calibration)
}

// ReflectFromReview runs the Reflection Agent on a teacher review discrepancy
// and returns the next candidate CalibrationMemory snapshot if evolution applies.
func (s *Service) ReflectFromReview(
	ctx context.Context,
	assignment domain.Assignment,
	submission domain.Submission,
	current *domain.CalibrationMemory,
	scoreDelta int,
) (domain.CalibrationMemory, bool, error) {
	if s.deepseek.APIKeyMissing() {
		return domain.CalibrationMemory{}, false, fmt.Errorf("DeepSeek API key is not configured")
	}
	if submission.Evaluation == nil || submission.Review == nil {
		return domain.CalibrationMemory{}, false, fmt.Errorf("submission lacks evaluation or teacher review")
	}
	patch, _, err := s.deepseek.ReflectFromReview(ctx, assignment, submission.Code, *submission.Evaluation, *submission.Review, current)
	if err != nil {
		return domain.CalibrationMemory{}, false, err
	}
	if !patch.ShouldEvolve {
		return domain.CalibrationMemory{}, false, nil
	}
	evolved := ApplyCalibrationPatch(current, patch, assignment.ID, submission.ID, submission.Review.ID, scoreDelta)
	return evolved, true, nil
}

func (s *Service) GenerateTestCases(ctx context.Context, title, language, description, _ string) ([]domain.TestCase, error) {
	if s.deepseek.APIKeyMissing() {
		return nil, fmt.Errorf("DeepSeek API key is not configured")
	}
	if strings.TrimSpace(title) == "" || strings.TrimSpace(language) == "" || strings.TrimSpace(description) == "" {
		return nil, fmt.Errorf("title, language and description are required")
	}
	if len(description) > 200000 {
		return nil, fmt.Errorf("assignment material exceeds 200000 bytes")
	}
	return s.deepseek.GenerateTestCases(ctx, title, language, description, "")
}
