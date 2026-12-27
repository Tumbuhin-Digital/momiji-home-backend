package warehouse

import (
	"context"
	"time"

	"gorm.io/gorm"
)

type PostgresStore struct {
	db *gorm.DB
}

func NewPostgresStore(db *gorm.DB) Store {
	return &PostgresStore{db: db}
}

func (s *PostgresStore) List(ctx context.Context) ([]Warehouse, error) {
	var rows []Warehouse
	err := s.db.WithContext(ctx).
		Order("is_default DESC, code ASC").
		Find(&rows).Error
	return rows, err
}

func (s *PostgresStore) GetByCode(ctx context.Context, code string) (*Warehouse, error) {
	var row Warehouse
	err := s.db.WithContext(ctx).Where("code = ?", code).First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (s *PostgresStore) UpdateByCode(ctx context.Context, code string, updates map[string]interface{}) (*Warehouse, error) {
	updates["updated_at"] = time.Now().UTC()
	result := s.db.WithContext(ctx).Model(&Warehouse{}).Where("code = ?", code).Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return s.GetByCode(ctx, code)
}

// SetDefault moves the segment's default flag to code. The old flag is cleared first because
// a unique index allows a single default row per segment.
func (s *PostgresStore) SetDefault(ctx context.Context, segment, code string) error {
	column := "is_default"
	if segment == SegmentShipReady {
		column = "is_ship_ready_default"
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if err := tx.Model(&Warehouse{}).
			Where(column+" = ? AND code <> ?", true, code).
			Updates(map[string]interface{}{column: false, "updated_at": now}).Error; err != nil {
			return err
		}
		result := tx.Model(&Warehouse{}).Where("code = ?", code).
			Updates(map[string]interface{}{column: true, "updated_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}
