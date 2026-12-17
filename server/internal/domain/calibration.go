package domain

import "time"

const (
	CalibrationStatusCandidate = "candidate"
	CalibrationStatusActive    = "active"
	CalibrationStatusArchived  = "archived"

	CalibrationItemActive     = "active"
	CalibrationItemDeprecated = "deprecated"
)

// CalibrationRule encodes an assignment-scoped grading boundary rule distilled
// from teacher review discrepancies.
type CalibrationRule struct {
	ID              string   `json:"id"`
	DimensionKey    string   `json:"dimensionKey"`
	TriggerPattern  string   `json:"triggerPattern"`
	CalibrationRule string   `json:"calibrationRule"`
	BiasType        string   `json:"biasType"`
	Status          string   `json:"status"`
	SupportCount    int      `json:"supportCount"`
	SourceReviewIDs []string `json:"sourceReviewIds,omitempty"`
}

// CalibrationRuleRefinement updates/merges an existing rule during evolution.
type CalibrationRuleRefinement struct {
	TargetID        string `json:"targetId"`
	TriggerPattern  string `json:"triggerPattern"`
	CalibrationRule string `json:"calibrationRule"`
	BiasType        string `json:"biasType,omitempty"`
}

// AnalysisFocusItem guides Stage-1 code analysis to check recurrent blind spots.
type AnalysisFocusItem struct {
	ID              string   `json:"id"`
	Category        string   `json:"category"`
	CheckItem       string   `json:"checkItem"`
	Status          string   `json:"status"`
	SupportCount    int      `json:"supportCount"`
	SourceReviewIDs []string `json:"sourceReviewIds,omitempty"`
}

// CalibrationExemplar is a de-identified anchor case calibrated by a teacher.
type CalibrationExemplar struct {
	ID               string       `json:"id"`
	CodeSummary      string       `json:"codeSummary"`
	ExecutionSummary string       `json:"executionSummary,omitempty"`
	Scores           []HumanScore `json:"scores"`
	Rationale        string       `json:"rationale"`
	Status           string       `json:"status"`
	SourceReviewID   string       `json:"sourceReviewId,omitempty"`
}

// CalibrationPatch is the structured output of the Reflection Agent.
type CalibrationPatch struct {
	ShouldEvolve      bool                        `json:"shouldEvolve"`
	Summary           string                      `json:"summary"`
	AddRules          []CalibrationRule           `json:"addRules,omitempty"`
	RefineRules       []CalibrationRuleRefinement `json:"refineRules,omitempty"`
	DeprecateRuleIDs  []string                    `json:"deprecateRuleIds,omitempty"`
	AddFocusItems     []AnalysisFocusItem         `json:"addFocusItems,omitempty"`
	DeprecateFocusIDs []string                    `json:"deprecateFocusIds,omitempty"`
	AddExemplar       *CalibrationExemplar        `json:"addExemplar,omitempty"`
}

// CalibrationMemory is a versioned, governable self-evolution snapshot for an
// assignment. Only one version may be active per assignment at a time.
type CalibrationMemory struct {
	ID                 string                `json:"id"`
	AssignmentID       string                `json:"assignmentId"`
	Version            int                   `json:"version"`
	Status             string                `json:"status"`
	SourceReviewID     string                `json:"sourceReviewId,omitempty"`
	SourceSubmissionID string                `json:"sourceSubmissionId,omitempty"`
	ScoreDelta         int                   `json:"scoreDelta"`
	Summary            string                `json:"summary"`
	Rules              []CalibrationRule     `json:"rules"`
	AnalysisFocus      []AnalysisFocusItem   `json:"analysisFocus"`
	Exemplars          []CalibrationExemplar `json:"exemplars"`
	CreatedAt          time.Time             `json:"createdAt"`
	ActivatedAt        *time.Time            `json:"activatedAt,omitempty"`
	ActivatedBy        string                `json:"activatedBy,omitempty"`
}

// ActiveRules returns only active calibration rules.
func (m *CalibrationMemory) ActiveRules() []CalibrationRule {
	if m == nil {
		return nil
	}
	out := make([]CalibrationRule, 0, len(m.Rules))
	for _, r := range m.Rules {
		if r.Status == "" || r.Status == CalibrationItemActive {
			out = append(out, r)
		}
	}
	return out
}

// ActiveFocusItems returns only active Stage-1 analysis checklist items.
func (m *CalibrationMemory) ActiveFocusItems() []AnalysisFocusItem {
	if m == nil {
		return nil
	}
	out := make([]AnalysisFocusItem, 0, len(m.AnalysisFocus))
	for _, f := range m.AnalysisFocus {
		if f.Status == "" || f.Status == CalibrationItemActive {
			out = append(out, f)
		}
	}
	return out
}

// ActiveExemplars returns only active anchor exemplars.
func (m *CalibrationMemory) ActiveExemplars() []CalibrationExemplar {
	if m == nil {
		return nil
	}
	out := make([]CalibrationExemplar, 0, len(m.Exemplars))
	for _, e := range m.Exemplars {
		if e.Status == "" || e.Status == CalibrationItemActive {
			out = append(out, e)
		}
	}
	return out
}
