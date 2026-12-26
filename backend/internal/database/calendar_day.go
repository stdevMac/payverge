package database

import "gorm.io/gorm"

// Some timestamp columns name a calendar day as its UTC midnight. The driver
// gives them in the zone of the server, where the text of a server behind UTC
// starts with the day before. These hooks keep the day.

func (pr *PayrollRun) AfterFind(*gorm.DB) error {
	pr.PeriodStart, pr.PeriodEnd = pr.PeriodStart.UTC(), pr.PeriodEnd.UTC()
	return nil
}

func (s *Schedule) AfterFind(*gorm.DB) error {
	s.WeekStart = s.WeekStart.UTC()
	return nil
}

func (n *ShiftNote) AfterFind(*gorm.DB) error {
	n.ForDate = n.ForDate.UTC()
	return nil
}

func (r *ChecklistRun) AfterFind(*gorm.DB) error {
	r.ForDate = r.ForDate.UTC()
	return nil
}
