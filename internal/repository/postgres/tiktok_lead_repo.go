package postgres

import (
	"context"
	"errors"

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
func (r *TikTokLeadRepository) InsertIgnore(ctx context.Context, leads []domain.TikTokLead) ([]domain.TikTokLead, error) {
	const query = `INSERT INTO tiktok_leads
	(id, tiktok_lead_id, form_page_id, source, name, phone, size_answer, raw_payload, lead_created_at, received_at, city)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	ON CONFLICT (tiktok_lead_id) DO NOTHING`

	batch := &pgx.Batch{}
	for _, l := range leads {
		batch.Queue(query, l.ID, l.TikTokLeadID, l.FormPageID, l.Source, l.Name, l.Phone,
			l.SizeAnswer, string(l.RawPayload), l.LeadCreatedAt, l.ReceivedAt, l.City)
	}

	results := r.pool.SendBatch(ctx, batch)
	defer results.Close()

	var inserted []domain.TikTokLead
	for _, l := range leads {
		tag, err := results.Exec()
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() > 0 {
			inserted = append(inserted, l)
		}
	}
	return inserted, results.Close()
}

const tiktokLeadColumns = `id, tiktok_lead_id, form_page_id, source, name, phone, size_answer, city,
	status, note, status_changed_at, lead_created_at, received_at`

func scanTikTokLead(row pgx.Row, withRaw bool) (domain.TikTokLead, error) {
	var l domain.TikTokLead
	dest := []any{&l.ID, &l.TikTokLeadID, &l.FormPageID, &l.Source, &l.Name, &l.Phone, &l.SizeAnswer, &l.City,
		&l.Status, &l.Note, &l.StatusChangedAt, &l.LeadCreatedAt, &l.ReceivedAt}
	if withRaw {
		dest = append(dest, &l.RawPayload)
	}
	err := row.Scan(dest...)
	return l, err
}

func (r *TikTokLeadRepository) List(ctx context.Context, status string, limit int) ([]domain.TikTokLead, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT `+tiktokLeadColumns+` FROM tiktok_leads
		 WHERE ($1 = '' OR status = $1) ORDER BY received_at DESC LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	leads := []domain.TikTokLead{}
	for rows.Next() {
		l, err := scanTikTokLead(rows, false)
		if err != nil {
			return nil, err
		}
		leads = append(leads, l)
	}
	return leads, rows.Err()
}

func (r *TikTokLeadRepository) Get(ctx context.Context, id string) (domain.TikTokLead, error) {
	l, err := scanTikTokLead(r.pool.QueryRow(ctx,
		`SELECT `+tiktokLeadColumns+`, raw_payload FROM tiktok_leads WHERE id = $1`, id), true)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TikTokLead{}, domain.ErrNotFound
	}
	return l, err
}

func (r *TikTokLeadRepository) Update(ctx context.Context, id string, status, note *string) (domain.TikTokLead, error) {
	l, err := scanTikTokLead(r.pool.QueryRow(ctx,
		`UPDATE tiktok_leads SET
			status = COALESCE($2::text, status),
			note = COALESCE($3::text, note),
			status_changed_at = CASE WHEN $2::text IS NOT NULL AND $2::text <> status
				THEN now() ELSE status_changed_at END
		 WHERE id = $1 RETURNING `+tiktokLeadColumns, id, status, note), false)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TikTokLead{}, domain.ErrNotFound
	}
	return l, err
}

func (r *TikTokLeadRepository) Delete(ctx context.Context, id string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM tiktok_leads WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *TikTokLeadRepository) FillMissing(ctx context.Context, leads []domain.TikTokLead) ([]domain.TikTokLead, error) {
	const query = `UPDATE tiktok_leads SET
		name = $2, phone = $3, size_answer = CASE WHEN size_answer = '' THEN $4 ELSE size_answer END,
		city = CASE WHEN city = '' THEN $7 ELSE city END,
		form_page_id = CASE WHEN form_page_id = '' THEN $5 ELSE form_page_id END,
		lead_created_at = COALESCE(lead_created_at, $6)
		WHERE tiktok_lead_id = $1 AND name = '' AND phone = ''`

	batch := &pgx.Batch{}
	for _, l := range leads {
		batch.Queue(query, l.TikTokLeadID, l.Name, l.Phone, l.SizeAnswer, l.FormPageID, l.LeadCreatedAt, l.City)
	}
	results := r.pool.SendBatch(ctx, batch)
	defer results.Close()

	var changed []domain.TikTokLead
	for _, l := range leads {
		tag, err := results.Exec()
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() > 0 {
			changed = append(changed, l)
		}
	}
	return changed, results.Close()
}
