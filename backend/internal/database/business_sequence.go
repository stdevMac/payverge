package database

// Names of the numbers a venue counts up on its own.
const (
	BusinessSequenceBill  = "bill"
	BusinessSequenceOrder = "order"
)

// BusinessSequence holds the last number a venue gave out. A missing row means
// none yet. Take the next one inside the transaction that uses it, as its last
// lock: the row serializes that venue's bills or orders until the commit.
type BusinessSequence struct {
	BusinessID uint   `gorm:"primaryKey;autoIncrement:false"`
	Name       string `gorm:"primaryKey;size:32"`
	LastValue  int64  `gorm:"not null;default:0"`
}
