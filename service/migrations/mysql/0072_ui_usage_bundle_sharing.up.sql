-- A second UI usage opt-in: whether administrators may include the user's log in the activity log
-- bundle. Off by default, and independent of ui_usage_tracking (the bundle needs both).
ALTER TABLE user_accounts ADD COLUMN ui_usage_bundle_sharing TINYINT(1) NOT NULL DEFAULT 0;
