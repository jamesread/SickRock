package server

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/jamesread/armature-health/v2/errorlog"
	log "github.com/sirupsen/logrus"

	"github.com/jamesread/SickRock/internal/activitybundle"
	"github.com/jamesread/SickRock/internal/audit"
	"github.com/jamesread/SickRock/internal/buildinfo"
	"github.com/jamesread/SickRock/internal/repo"
)

// ActivityLogBundlePath is where administrators download the activity log bundle, below /api.
const ActivityLogBundlePath = "/activity-log-bundle.zip"

// SetErrorLog sets the log of recent server errors that the activity log bundle includes.
func (s *SickRockServer) SetErrorLog(l *errorlog.ErrorLog) {
	s.errorLog = l
}

// ActivityLogBundleHandler serves GET /api/activity-log-bundle.zip to callers with system.settings
// (see activitybundle for what it holds). It must be wrapped by the auth layer.
func (s *SickRockServer) ActivityLogBundleHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := s.requireSystemSettings(r.Context()); err != nil {
			http.Error(w, err.Error(), httpStatusFor(err))
			return
		}
		now := time.Now()
		b, err := s.activityLogBundle(r.Context(), now)
		if err != nil {
			log.WithError(err).Error("build activity log bundle")
			http.Error(w, "could not build the activity log bundle", http.StatusInternalServerError)
			return
		}
		var buf bytes.Buffer
		if err := activitybundle.Write(&buf, b); err != nil {
			log.WithError(err).Error("write activity log bundle")
			http.Error(w, "could not build the activity log bundle", http.StatusInternalServerError)
			return
		}
		s.auditActivityLogBundle(r.Context(), len(b.UIUsage))
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="sickrock-activity-%s.zip"`, now.UTC().Format("20060102-150405")))
		w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
		_, _ = w.Write(buf.Bytes())
	})
}

// activityLogBundle gathers the bundle's contents. Parts that are not available on this server
// (health checks not running, no UI usage store) are left out with a note saying so.
func (s *SickRockServer) activityLogBundle(ctx context.Context, now time.Time) (activitybundle.Bundle, error) {
	b := activitybundle.Bundle{GeneratedAt: now, AppVersion: buildinfo.Version, AppCommit: buildinfo.Commit}
	if s.health == nil {
		b.Notes = append(b.Notes, "Health checks are not running, so there are no health issues or check runs.")
	} else {
		var err error
		if b.HealthIssues, err = s.health.ListIssues(ctx, true, true); err != nil {
			return b, fmt.Errorf("list health issues: %w", err)
		}
		if b.HealthChecks, err = s.health.Statuses(ctx); err != nil {
			return b, fmt.Errorf("list health checks: %w", err)
		}
	}
	if s.errorLog == nil {
		b.Notes = append(b.Notes, "Logged errors are not being captured on this server.")
	} else {
		recent, err := errorlog.RecentErrorsCheck{Log: s.errorLog}.Run(ctx)
		if err != nil {
			return b, fmt.Errorf("recent errors: %w", err)
		}
		b.RecentErrors = recent
	}
	logs, err := s.optedInUIUsageLogs(ctx)
	if err != nil {
		return b, err
	}
	if s.uiUsage == nil {
		b.Notes = append(b.Notes, "UI usage logging is not available on this server.")
	}
	b.UIUsage = logs
	return b, nil
}

// optedInUIUsageLogs reads the UI usage log of every user who is tracking UI usage and has agreed
// to share it in the bundle, as they are now. A user who has turned either off is left out, even
// if their log is still on disk.
func (s *SickRockServer) optedInUIUsageLogs(ctx context.Context) ([]activitybundle.UserLog, error) {
	if s.uiUsage == nil {
		return nil, nil
	}
	ids, err := s.repo.UIUsageBundleUserIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list users sharing UI usage: %w", err)
	}
	var out []activitybundle.UserLog
	for _, id := range ids {
		b, err := s.uiUsage.Read(id)
		if err != nil {
			return nil, fmt.Errorf("read UI usage log of user %d: %w", id, err)
		}
		if len(b) > 0 {
			out = append(out, activitybundle.UserLog{UserID: id, Log: b})
		}
	}
	return out, nil
}

// httpStatusFor maps an access check's error to an HTTP status: 401 when not signed in, else 403.
func httpStatusFor(err error) int {
	if connect.CodeOf(err) == connect.CodeUnauthenticated {
		return http.StatusUnauthorized
	}
	return http.StatusForbidden
}

func (s *SickRockServer) auditActivityLogBundle(ctx context.Context, uiUsageUsers int) {
	actorID, actorName := s.auditActorFromContext(ctx)
	s.recordAudit(ctx, repo.AuditLogEntry{
		EventType:     audit.EventActivityLogBundle,
		Message:       "activity log bundle downloaded",
		ActorUserID:   actorID,
		ActorUsername: actorName,
		Details:       map[string]string{"ui_usage_users": strconv.Itoa(uiUsageUsers)},
		Success:       true,
	})
}
