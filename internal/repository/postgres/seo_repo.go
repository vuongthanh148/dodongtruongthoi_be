package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

type SEORepository struct {
	pool *pgxpool.Pool
}

func NewSEORepository(pool *pgxpool.Pool) *SEORepository {
	return &SEORepository{pool: pool}
}

func (r *SEORepository) Get(ctx context.Context, source string) (domain.SEOSource, error) {
	var s domain.SEOSource
	var raw []byte
	err := r.pool.QueryRow(ctx, `SELECT state, attempted_at, succeeded_at, data FROM seo_source WHERE source = $1`, source).
		Scan(&s.State, &s.AttemptedAt, &s.SucceededAt, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SEOSource{}, nil
	}
	if err != nil {
		return s, err
	}
	if len(raw) > 0 {
		s.Data = &domain.SEOReport{}
		err = json.Unmarshal(raw, s.Data)
	}
	return s, err
}

func (r *SEORepository) Claim(ctx context.Context, source string, now, notSince time.Time) (bool, error) {
	tag, err := r.pool.Exec(ctx, `INSERT INTO seo_source (source, attempted_at) VALUES ($1, $2)
		ON CONFLICT (source) DO UPDATE SET attempted_at = EXCLUDED.attempted_at
		WHERE seo_source.attempted_at IS NULL OR seo_source.attempted_at < $3`, source, now, notSince)
	return err == nil && tag.RowsAffected() == 1, err
}

func (r *SEORepository) SaveReport(ctx context.Context, source string, data domain.SEOReport, days []domain.SEODay, now, keepFrom time.Time) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	dates := make([]time.Time, len(days))
	metrics := make([]string, len(days))
	for i, d := range days {
		m, err := json.Marshal(d.SEOMetrics)
		if err != nil {
			return err
		}
		dates[i], metrics[i] = d.Day, string(m)
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO seo_source (source, state, attempted_at, succeeded_at, data)
			VALUES ($1, 'ok', $2, $2, $3::jsonb)
			ON CONFLICT (source) DO UPDATE SET state = 'ok', succeeded_at = EXCLUDED.succeeded_at, data = EXCLUDED.data`,
			source, now, string(raw)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO seo_daily (source, day, metrics)
			SELECT $1, d, m::jsonb FROM unnest($2::date[], $3::text[]) AS t(d, m)
			ON CONFLICT (source, day) DO UPDATE SET metrics = EXCLUDED.metrics`, source, dates, metrics); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM seo_daily WHERE source = $1 AND day < $2::date`, source, keepFrom)
		return err
	})
}

func (r *SEORepository) SaveFailure(ctx context.Context, source, state string) error {
	_, err := r.pool.Exec(ctx, `UPDATE seo_source SET state = $2 WHERE source = $1`, source, state)
	return err
}

func (r *SEORepository) Days(ctx context.Context, source string, from, to time.Time) ([]domain.SEODay, error) {
	rows, err := r.pool.Query(ctx, `SELECT day, metrics FROM seo_daily
		WHERE source = $1 AND day BETWEEN $2::date AND $3::date ORDER BY day`, source, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.SEODay
	for rows.Next() {
		var d domain.SEODay
		var raw []byte
		if err := rows.Scan(&d.Day, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &d.SEOMetrics); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
