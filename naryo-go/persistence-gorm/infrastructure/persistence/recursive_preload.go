package commonpersistence

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func RecursivePreload(d *gorm.DB, level int) *gorm.DB {
	if level <= 0 {
		return d
	}
	return d.Preload(clause.Associations, func(db *gorm.DB) *gorm.DB {
		return RecursivePreload(db, level-1)
	})
}
