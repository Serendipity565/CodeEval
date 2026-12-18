package store

import (
	"fmt"
	"time"

	"codeeval/server/internal/domain"
	"codeeval/server/internal/export"
	"gorm.io/gorm"
)

// AssignmentExportData loads the assignment, all currently enrolled students,
// their submission counts, and their latest submissions (with evaluation & latest review).
func (s *MySQLStore) AssignmentExportData(assignmentID, teacherID uint) (export.AssignmentExportData, error) {
	var rec AssignmentRecord
	if err := s.db.Where("id = ? AND teacher_id = ?", assignmentID, teacherID).First(&rec).Error; err != nil {
		return export.AssignmentExportData{}, err
	}
	assignment := assignmentFrom(rec)
	if err := s.PopulateAssignmentCourse(&assignment); err != nil {
		return export.AssignmentExportData{}, err
	}

	rows := make([]assignmentStudentRow, 0)
	err := s.db.Table("enrollment_records e").
		Select(`u.id, u.display_name AS name, u.username, COALESCE(totals.submission_count, 0) AS submission_count, COALESCE(CAST(s.id AS CHAR), '') AS submission_id, s.submitted_at, COALESCE(s.status, '') AS submission_status, s.evaluation_json`).
		Joins("JOIN users u ON u.id=e.student_id").
		Joins(`LEFT JOIN submission_records s ON s.id=(SELECT latest.id FROM submission_records latest WHERE latest.assignment_id=? AND latest.student_id=e.student_id ORDER BY latest.submitted_at DESC, latest.id DESC LIMIT 1)`, assignmentID).
		Joins(`LEFT JOIN (SELECT student_id, COUNT(*) AS submission_count FROM submission_records WHERE assignment_id=? GROUP BY student_id) totals ON totals.student_id=e.student_id`, assignmentID).
		Where("e.course_id = ?", rec.CourseID).
		Order("u.username ASC, u.id ASC").Scan(&rows).Error
	if err != nil {
		return export.AssignmentExportData{}, err
	}

	outRows := make([]export.AssignmentExportRow, len(rows))
	submissions := make([]domain.Submission, 0, len(rows))
	rowIndex := make([]int, 0, len(rows))

	for i, row := range rows {
		outRows[i] = export.AssignmentExportRow{
			StudentID:       row.ID,
			StudentName:     row.Name,
			Username:        row.Username,
			SubmissionCount: row.SubmissionCount,
		}
		if row.SubmissionID != "" {
			submittedAt := time.Time{}
			if row.SubmittedAt != nil {
				submittedAt = *row.SubmittedAt
			}
			sub := submissionFrom(SubmissionRecord{
				ID:             mustID(row.SubmissionID),
				AssignmentID:   assignmentID,
				StudentID:      mustID(row.ID),
				Status:         row.SubmissionStatus,
				SubmittedAt:    submittedAt,
				EvaluationJSON: row.EvaluationJSON,
			}, row.Name)
			submissions = append(submissions, sub)
			rowIndex = append(rowIndex, i)
		}
	}

	if err := attachLatestReviews(s.db, submissions); err != nil {
		return export.AssignmentExportData{}, err
	}
	for idx := range submissions {
		subCopy := submissions[idx]
		outRows[rowIndex[idx]].Latest = &subCopy
	}

	return export.AssignmentExportData{
		Assignment:  assignment,
		Rows:        outRows,
		GeneratedAt: time.Now(),
	}, nil
}

// CourseExportData loads the course, all enrolled students, all course assignments
// ordered by due date, and every student's latest submission per assignment (with reviews).
func (s *MySQLStore) CourseExportData(courseID, teacherID uint) (export.CourseExportData, error) {
	var courseRec CourseRecord
	if err := s.db.Where("id = ? AND teacher_id = ?", courseID, teacherID).First(&courseRec).Error; err != nil {
		return export.CourseExportData{}, err
	}

	course := domain.Course{
		ID:          fmt.Sprint(courseRec.ID),
		TeacherID:   fmt.Sprint(courseRec.TeacherID),
		Title:       courseRec.Title,
		Description: courseRec.Description,
	}

	students := make([]domain.CourseStudent, 0)
	if err := s.db.Table("enrollment_records e").
		Select("u.id, u.display_name AS name, u.username, e.created_at AS enrolled_at").
		Joins("JOIN users u ON u.id=e.student_id").
		Where("e.course_id = ?", courseID).
		Order("u.username ASC, u.id ASC").Scan(&students).Error; err != nil {
		return export.CourseExportData{}, err
	}

	var assignmentRecs []AssignmentRecord
	if err := s.db.Where("course_id = ? AND teacher_id = ?", courseID, teacherID).
		Order("due_at ASC, id ASC").Find(&assignmentRecs).Error; err != nil {
		return export.CourseExportData{}, err
	}
	assignments := make([]domain.Assignment, 0, len(assignmentRecs))
	assignmentIDs := make([]uint, 0, len(assignmentRecs))
	for _, rec := range assignmentRecs {
		a := assignmentFrom(rec)
		a.CourseTitle = course.Title
		assignments = append(assignments, a)
		assignmentIDs = append(assignmentIDs, rec.ID)
	}

	latestByAssignment := make(map[string]map[string]domain.Submission, len(assignments))
	if len(assignmentIDs) > 0 && len(students) > 0 {
		var subRecs []SubmissionRecord
		if err := s.db.Where("assignment_id IN ?", assignmentIDs).
			Order("submitted_at DESC, id DESC").Find(&subRecs).Error; err != nil && err != gorm.ErrRecordNotFound {
			return export.CourseExportData{}, err
		}
		seen := make(map[string]bool)
		latestSubs := make([]domain.Submission, 0)
		for _, rec := range subRecs {
			key := fmt.Sprintf("%d:%d", rec.AssignmentID, rec.StudentID)
			if seen[key] {
				continue
			}
			seen[key] = true
			latestSubs = append(latestSubs, submissionFrom(rec, ""))
		}
		if err := attachLatestReviews(s.db, latestSubs); err != nil {
			return export.CourseExportData{}, err
		}
		for _, sub := range latestSubs {
			bucket := latestByAssignment[sub.AssignmentID]
			if bucket == nil {
				bucket = make(map[string]domain.Submission)
				latestByAssignment[sub.AssignmentID] = bucket
			}
			bucket[sub.StudentID] = sub
		}
	}

	return export.CourseExportData{
		Course:             course,
		Students:           students,
		Assignments:        assignments,
		LatestByAssignment: latestByAssignment,
		GeneratedAt:        time.Now(),
	}, nil
}
