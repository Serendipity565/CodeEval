package store

import (
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// seedRecordedCourses idempotently creates all courses and enrollments captured
// in a RecordedSeed snapshot without altering existing courses or enrollment times.
func seedRecordedCourses(tx *gorm.DB, courses []RecordedSeedCourse, users map[string]User) (map[seedCourseKey]uint, error) {
	courseIDs := make(map[seedCourseKey]uint, len(courses))
	for _, c := range courses {
		teacher, ok := users[c.Teacher]
		if !ok || teacher.Role != "teacher" {
			return nil, fmt.Errorf("invalid course teacher %s", c.Teacher)
		}
		course := CourseRecord{TeacherID: teacher.ID, Title: c.Title, Description: c.Description}
		if err := tx.Where("teacher_id = ? AND title = ?", teacher.ID, c.Title).FirstOrCreate(&course).Error; err != nil {
			return nil, err
		}
		courseIDs[seedCourseKey{c.Teacher, c.Title}] = course.ID
		for _, stuUsername := range c.Students {
			student, ok := users[stuUsername]
			if !ok || student.Role != "student" {
				return nil, fmt.Errorf("invalid course student %s", stuUsername)
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&EnrollmentRecord{
				CourseID:  course.ID,
				StudentID: student.ID,
			}).Error; err != nil {
				return nil, err
			}
		}
	}
	return courseIDs, nil
}
