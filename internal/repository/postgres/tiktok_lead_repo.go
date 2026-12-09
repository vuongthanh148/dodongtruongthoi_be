package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

type TikTokLeadRepository struct {
	pool *pgxpool.Pool
}

func NewTikTokLeadRepository(pool *pgxpool.Pool) *TikTokLeadRepository {
	return &TikTokLeadRepository{pool: pool}
}

// InsertIgnore writes all leads in one round trip (a delivery may batch many).
func (r *TikTokLeadRepository) InsertIgnore(ctx context.Context, leads []domain.TikTokLead) (int, error) {
	const query = `INSERT INTO tiktok_leads
	(id, tiktok_lead_id, form_page_id, source, name, phone, size_answer, raw_payload, lead_created_at, received_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	ON CONFLICT (tiktok_lead_id) DO NOTHING`

	batch := &pgx.Batch{}
	for _, l := range leads {
		batch.Queue(query, l.ID, l.TikTokLeadID, l.FormPageID, l.Source, l.Name, l.Phone,
			l.SizeAnswer, string(l.RawPayload), l.LeadCreatedAt, l.ReceivedAt)
	}

	results := r.pool.SendBatch(ctx, batch)
	defer results.Close()

	inserted := 0
	for range leads {
		tag, err := results.Exec()
		if err != nil {
			return 0, err
		}
		inserted += int(tag.RowsAffected())
	}
	return inserted, results.Close()
}
