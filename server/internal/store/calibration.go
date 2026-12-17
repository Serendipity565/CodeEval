package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"codeeval/server/internal/domain"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type CalibrationMemoryRecord struct {
	ID                 uint   `gorm:"primaryKey"`
	AssignmentID       uint   `gorm:"index;not null"`
	Version            int    `gorm:"not null"`
	Status             string `gorm:"size:20;index;not null"`
	SourceReviewID     uint   `gorm:"index"`
	SourceSubmissionID uint   `gorm:"index"`
	ScoreDelta         int
	Summary            string `gorm:"type:text"`
	MemoryJSON         []byte `gorm:"type:json;not null"`
	ActivatedAt        *time.Time
	ActivatedBy        string `gorm:"size:120"`
	CreatedAt          time.Time
}

func (CalibrationMemoryRecord) TableName() string { return "calibration_memories" }

type calibrationMemoryPayload struct {
	Rules         []domain.CalibrationRule     `json:"rules"`
	AnalysisFocus []domain.AnalysisFocusItem   `json:"analysisFocus"`
	Exemplars     []domain.CalibrationExemplar `json:"exemplars"`
}

func calibrationMemoryFromRecord(row CalibrationMemoryRecord) (domain.CalibrationMemory, error) {
	var payload calibrationMemoryPayload
	if len(row.MemoryJSON) > 0 {
		if err := json.Unmarshal(row.MemoryJSON, &payload); err != nil {
			return domain.CalibrationMemory{}, fmt.Errorf("decode calibration memory %d: %w", row.ID, err)
		}
	}
	if payload.Rules == nil {
		payload.Rules = []domain.CalibrationRule{}
	}
	if payload.AnalysisFocus == nil {
		payload.AnalysisFocus = []domain.AnalysisFocusItem{}
	}
	if payload.Exemplars == nil {
		payload.Exemplars = []domain.CalibrationExemplar{}
	}
	mem := domain.CalibrationMemory{
		ID:            fmt.Sprint(row.ID),
		AssignmentID:  fmt.Sprint(row.AssignmentID),
		Version:       row.Version,
		Status:        row.Status,
		ScoreDelta:    row.ScoreDelta,
		Summary:       row.Summary,
		Rules:         payload.Rules,
		AnalysisFocus: payload.AnalysisFocus,
		Exemplars:     payload.Exemplars,
		CreatedAt:     row.CreatedAt,
		ActivatedAt:   row.ActivatedAt,
		ActivatedBy:   row.ActivatedBy,
	}
	if row.SourceReviewID > 0 {
		mem.SourceReviewID = fmt.Sprint(row.SourceReviewID)
	}
	if row.SourceSubmissionID > 0 {
		mem.SourceSubmissionID = fmt.Sprint(row.SourceSubmissionID)
	}
	return mem, nil
}

// ActiveCalibrationMemory returns the currently active calibration memory for
// an assignment, or (nil, nil) if none has been activated yet.
func (s *MySQLStore) ActiveCalibrationMemory(ctx context.Context, assignmentID string) (*domain.CalibrationMemory, error) {
	id, err := strconv.ParseUint(assignmentID, 10, 64)
	if err != nil || id == 0 {
		return nil, nil
	}
	var row CalibrationMemoryRecord
	err = s.db.WithContext(ctx).
		Where("assignment_id = ? AND status = ?", uint(id), domain.CalibrationStatusActive).
		Order("version desc, id desc").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	mem, err := calibrationMemoryFromRecord(row)
	if err != nil {
		return nil, err
	}
	return &mem, nil
}

// LatestCalibrationMemory returns the highest-version memory (active or
// candidate) for an assignment so new reflections build on the latest state.
func (s *MySQLStore) LatestCalibrationMemory(ctx context.Context, assignmentID uint) (*domain.CalibrationMemory, error) {
	var row CalibrationMemoryRecord
	err := s.db.WithContext(ctx).
		Where("assignment_id = ? AND status IN ?", assignmentID, []string{domain.CalibrationStatusActive, domain.CalibrationStatusCandidate}).
		Order("version desc, id desc").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	mem, err := calibrationMemoryFromRecord(row)
	if err != nil {
		return nil, err
	}
	return &mem, nil
}

// ListCalibrationMemories lists all versions for an assignment owned by teacherID.
func (s *MySQLStore) ListCalibrationMemories(assignmentID, teacherID uint) ([]domain.CalibrationMemory, error) {
	var assignment AssignmentRecord
	if err := s.db.Where("id = ? AND teacher_id = ?", assignmentID, teacherID).First(&assignment).Error; err != nil {
		return nil, err
	}
	var rows []CalibrationMemoryRecord
	if err := s.db.Where("assignment_id = ?", assignmentID).Order("version desc, id desc").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.CalibrationMemory, 0, len(rows))
	for _, row := range rows {
		mem, err := calibrationMemoryFromRecord(row)
		if err != nil {
			return nil, err
		}
		out = append(out, mem)
	}
	return out, nil
}

// SaveCandidateCalibrationMemory atomically persists a newly evolved candidate
// version for the assignment.
func (s *MySQLStore) SaveCandidateCalibrationMemory(ctx context.Context, assignmentID, submissionID, reviewID uint, mem domain.CalibrationMemory) (domain.CalibrationMemory, error) {
	payloadBytes, err := json.Marshal(calibrationMemoryPayload{
		Rules:         mem.Rules,
		AnalysisFocus: mem.AnalysisFocus,
		Exemplars:     mem.Exemplars,
	})
	if err != nil {
		return domain.CalibrationMemory{}, err
	}
	var saved CalibrationMemoryRecord
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var assignment AssignmentRecord
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", assignmentID).First(&assignment).Error; err != nil {
			return err
		}
		var maxVersion int
		if err := tx.Model(&CalibrationMemoryRecord{}).
			Where("assignment_id = ?", assignmentID).
			Select("COALESCE(MAX(version), 0)").
			Scan(&maxVersion).Error; err != nil {
			return err
		}
		saved = CalibrationMemoryRecord{
			AssignmentID:       assignmentID,
			Version:            maxVersion + 1,
			Status:             domain.CalibrationStatusCandidate,
			SourceReviewID:     reviewID,
			SourceSubmissionID: submissionID,
			ScoreDelta:         mem.ScoreDelta,
			Summary:            mem.Summary,
			MemoryJSON:         payloadBytes,
		}
		return tx.Create(&saved).Error
	})
	if err != nil {
		return domain.CalibrationMemory{}, err
	}
	return calibrationMemoryFromRecord(saved)
}

// ActivateCalibrationMemory promotes a candidate (or rolls back to an archived)
// version to active, archiving any previously active version for the assignment.
func (s *MySQLStore) ActivateCalibrationMemory(assignmentID, memoryID, teacherID uint, teacherName string) (domain.CalibrationMemory, error) {
	var updated CalibrationMemoryRecord
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var assignment AssignmentRecord
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND teacher_id = ?", assignmentID, teacherID).
			First(&assignment).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ? AND assignment_id = ?", memoryID, assignmentID).First(&updated).Error; err != nil {
			return err
		}
		if err := tx.Model(&CalibrationMemoryRecord{}).
			Where("assignment_id = ? AND status = ? AND id <> ?", assignmentID, domain.CalibrationStatusActive, memoryID).
			Update("status", domain.CalibrationStatusArchived).Error; err != nil {
			return err
		}
		now := time.Now()
		if err := tx.Model(&updated).Updates(map[string]any{
			"status":       domain.CalibrationStatusActive,
			"activated_at": &now,
			"activated_by": teacherName,
		}).Error; err != nil {
			return err
		}
		updated.Status = domain.CalibrationStatusActive
		updated.ActivatedAt = &now
		updated.ActivatedBy = teacherName
		return nil
	})
	if err != nil {
		return domain.CalibrationMemory{}, err
	}
	return calibrationMemoryFromRecord(updated)
}

// ArchiveCalibrationMemory marks a candidate or active memory version archived.
func (s *MySQLStore) ArchiveCalibrationMemory(assignmentID, memoryID, teacherID uint) (domain.CalibrationMemory, error) {
	var updated CalibrationMemoryRecord
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var assignment AssignmentRecord
		if err := tx.Where("id = ? AND teacher_id = ?", assignmentID, teacherID).First(&assignment).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ? AND assignment_id = ?", memoryID, assignmentID).First(&updated).Error; err != nil {
			return err
		}
		if err := tx.Model(&updated).Update("status", domain.CalibrationStatusArchived).Error; err != nil {
			return err
		}
		updated.Status = domain.CalibrationStatusArchived
		return nil
	})
	if err != nil {
		return domain.CalibrationMemory{}, err
	}
	return calibrationMemoryFromRecord(updated)
}

// ReviewReflectionContext bundles the assignment, submission, and latest review
// needed to run reflection asynchronously after a teacher review.
type ReviewReflectionContext struct {
	Assignment   domain.Assignment
	Submission   domain.Submission
	AssignmentID uint
	SubmissionID uint
	ReviewID     uint
}

func (s *MySQLStore) LoadReviewReflectionContext(submissionID, teacherID uint) (ReviewReflectionContext, error) {
	var subRow SubmissionRecord
	if err := ownedSubmissionQuery(s.db, submissionID, teacherID).First(&subRow).Error; err != nil {
		return ReviewReflectionContext{}, err
	}
	var asgnRow AssignmentRecord
	if err := s.db.Where("id = ?", subRow.AssignmentID).First(&asgnRow).Error; err != nil {
		return ReviewReflectionContext{}, err
	}
	var reviewRow ReviewRecord
	if err := s.db.Where("submission_id = ?", submissionID).Order("id desc").First(&reviewRow).Error; err != nil {
		return ReviewReflectionContext{}, err
	}
	var student User
	_ = s.db.Where("id = ?", subRow.StudentID).First(&student).Error

	assignment := assignmentFrom(asgnRow)
	submission := submissionFrom(subRow, student.DisplayName)
	review, err := reviewFrom(reviewRow)
	if err != nil {
		return ReviewReflectionContext{}, err
	}
	submission.Review = &review
	return ReviewReflectionContext{
		Assignment:   assignment,
		Submission:   submission,
		AssignmentID: asgnRow.ID,
		SubmissionID: subRow.ID,
		ReviewID:     reviewRow.ID,
	}, nil
}
