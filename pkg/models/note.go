package models

import "time"

// Note holds only fields that may be returned to an authorized reader.
type Note struct {
	ID        NoteID    `gorm:"primaryKey" json:"id"`
	OwnerID   UserID    `gorm:"not null;index" json:"owner_id"`
	Title     string    `gorm:"not null" json:"title"`
	Content   string    `gorm:"not null" json:"content"`
	CreatedAt time.Time `gorm:"not null;index;autoCreateTime:false" json:"created_at"`
	UpdatedAt time.Time `gorm:"not null;index;autoUpdateTime:false" json:"updated_at"`
}

type NoteShare struct {
	NoteID  NoteID `gorm:"primaryKey;autoIncrement:false;not null" json:"-"`
	TeamID  TeamID `gorm:"primaryKey;autoIncrement:false;not null;index" json:"team_id"`
	CanEdit bool   `gorm:"not null" json:"can_edit"`
}

const maxTitleBytes = 200
const maxContentBytes = 64 << 10

type Text struct {
	Title   string
	Content string
}

func (t Text) Valid() bool {
	return ValidName(t.Title, maxTitleBytes) && len(t.Content) <= maxContentBytes
}
