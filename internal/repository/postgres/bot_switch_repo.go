package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

const botSwitchColumns = `page_slug, name, enabled, changed_by, changed_at`

type BotSwitchRepository struct {
	pool *pgxpool.Pool
}

func NewBotSwitchRepository(pool *pgxpool.Pool) *BotSwitchRepository {
	return &BotSwitchRepository{pool: pool}
}

func scanBotSwitch(row pgx.Row) (domain.BotSwitch, error) {
	var s domain.BotSwitch
	err := row.Scan(&s.PageSlug, &s.Name, &s.Enabled, &s.ChangedBy, &s.ChangedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, domain.ErrNotFound
	}
	return s, err
}

func (r *BotSwitchRepository) List(ctx context.Context) ([]domain.BotSwitch, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+botSwitchColumns+` FROM bot_switches ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.BotSwitch
	for rows.Next() {
		s, err := scanBotSwitch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *BotSwitchRepository) Get(ctx context.Context, slug string) (domain.BotSwitch, error) {
	return scanBotSwitch(r.pool.QueryRow(ctx, `SELECT `+botSwitchColumns+` FROM bot_switches WHERE page_slug = $1`, slug))
}

func (r *BotSwitchRepository) Set(ctx context.Context, slug string, enabled bool, by string, at time.Time) (domain.BotSwitch, bool, error) {
	s, err := scanBotSwitch(r.pool.QueryRow(ctx, `UPDATE bot_switches SET enabled = $2, changed_by = $3, changed_at = $4
		WHERE page_slug = $1 AND enabled <> $2 RETURNING `+botSwitchColumns, slug, enabled, by, at))
	if errors.Is(err, domain.ErrNotFound) { // already in that state, or no such Page
		s, err = r.Get(ctx, slug)
		return s, false, err
	}
	return s, err == nil, err
}
