package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vuongthanh148/dodongtruongthoi_be/internal/domain"
)

type TikTokConnectionRepository struct {
	pool *pgxpool.Pool
}

func NewTikTokConnectionRepository(pool *pgxpool.Pool) *TikTokConnectionRepository {
	return &TikTokConnectionRepository{pool: pool}
}

func (r *TikTokConnectionRepository) Get(ctx context.Context) (domain.TikTokConnection, bool, error) {
	var c domain.TikTokConnection
	err := r.pool.QueryRow(ctx, `SELECT access_token_enc, scope, advertiser_ids, authorized_at,
		subscription_id, subscription_ok, subscription_error, subscription_checked_at
		FROM tiktok_connection WHERE id = 1`).Scan(&c.AccessTokenEnc, &c.Scope, &c.AdvertiserIDs,
		&c.AuthorizedAt, &c.SubscriptionID, &c.SubscriptionOK, &c.SubscriptionError, &c.SubscriptionCheckedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TikTokConnection{}, false, nil
	}
	return c, err == nil, err
}

func (r *TikTokConnectionRepository) SaveToken(ctx context.Context, c domain.TikTokConnection) error {
	_, err := r.pool.Exec(ctx, `INSERT INTO tiktok_connection
		(id, access_token_enc, scope, advertiser_ids, authorized_at)
		VALUES (1, $1, $2, $3, $4)
		ON CONFLICT (id) DO UPDATE SET access_token_enc = EXCLUDED.access_token_enc,
			scope = EXCLUDED.scope, advertiser_ids = EXCLUDED.advertiser_ids,
			authorized_at = EXCLUDED.authorized_at, subscription_id = '', subscription_ok = FALSE,
			subscription_error = '', subscription_checked_at = NULL`,
		c.AccessTokenEnc, c.Scope, c.AdvertiserIDs, c.AuthorizedAt)
	return err
}

func (r *TikTokConnectionRepository) SaveSubscription(ctx context.Context, subscriptionID string, at time.Time) error {
	_, err := r.pool.Exec(ctx, `UPDATE tiktok_connection SET subscription_id = $1, subscription_ok = TRUE,
		subscription_error = '', subscription_checked_at = $2 WHERE id = 1`, subscriptionID, at)
	return err
}

func (r *TikTokConnectionRepository) SaveHealth(ctx context.Context, ok bool, errText string, at time.Time) error {
	_, err := r.pool.Exec(ctx, `UPDATE tiktok_connection SET subscription_ok = $1, subscription_error = $2,
		subscription_checked_at = $3 WHERE id = 1`, ok, errText, at)
	return err
}
