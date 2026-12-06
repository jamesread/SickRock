package repo

import (
	"context"
	"database/sql"
	"errors"
)

// UIUsageTracking reports whether a user has opted in to UI usage tracking.
func (r *Repository) UIUsageTracking(ctx context.Context, userID int) (bool, error) {
	var enabled int
	err := r.db.GetContext(ctx, &enabled, `SELECT ui_usage_tracking FROM user_accounts WHERE id = ?`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return enabled != 0, err
}

// SetUIUsageTracking turns UI usage tracking on or off for a user.
func (r *Repository) SetUIUsageTracking(ctx context.Context, userID int, enabled bool) error {
	// RowsAffected is not checked: MySQL reports 0 when the value does not change.
	_, err := r.db.ExecContext(ctx, `UPDATE user_accounts SET ui_usage_tracking = ? WHERE id = ?`, boolInt(enabled), userID)
	return err
}

// UIUsageBundleSharing reports whether a user lets administrators include their UI usage log in
// the activity log bundle.
func (r *Repository) UIUsageBundleSharing(ctx context.Context, userID int) (bool, error) {
	var enabled int
	err := r.db.GetContext(ctx, &enabled, `SELECT ui_usage_bundle_sharing FROM user_accounts WHERE id = ?`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return enabled != 0, err
}

// SetUIUsageBundleSharing turns sharing of a user's UI usage log in the activity log bundle on or off.
func (r *Repository) SetUIUsageBundleSharing(ctx context.Context, userID int, enabled bool) error {
	_, err := r.db.ExecContext(ctx, `UPDATE user_accounts SET ui_usage_bundle_sharing = ? WHERE id = ?`, boolInt(enabled), userID)
	return err
}

// UIUsageBundleUserIDs lists, by id, the users whose UI usage log goes in the activity log bundle:
// those who are tracking UI usage and have also agreed to share it.
func (r *Repository) UIUsageBundleUserIDs(ctx context.Context) ([]int, error) {
	var ids []int
	err := r.db.SelectContext(ctx, &ids, `SELECT id FROM user_accounts WHERE ui_usage_tracking = 1 AND ui_usage_bundle_sharing = 1 ORDER BY id`)
	return ids, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
