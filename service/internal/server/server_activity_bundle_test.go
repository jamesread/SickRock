package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/authn"
	"connectrpc.com/connect"
	"github.com/jamesread/armature-health/v2/errorlog"
	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sickrockpb "github.com/jamesread/SickRock/gen/proto"
	"github.com/jamesread/SickRock/internal/activitybundle"
)

func downloadBundle(srv *SickRockServer, ctx context.Context) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	srv.ActivityLogBundleHandler().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, http.MethodGet, ActivityLogBundlePath, nil))
	return rec
}

func readZip(t *testing.T, b []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	require.NoError(t, err)
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		out[f.Name] = string(data)
	}
	return out
}

func TestActivityLogBundleNeedsSystemSettings(t *testing.T) {
	srv := newUIUsageTestServer(t)
	assert.Equal(t, http.StatusUnauthorized, downloadBundle(srv, context.Background()).Code)
	assert.Equal(t, http.StatusForbidden, downloadBundle(srv, userContext(1, "alice")).Code)
	assert.Equal(t, http.StatusOK, downloadBundle(srv, authn.SetInfo(context.Background(), authUserWith(false, "system.settings"))).Code)
	assert.Equal(t, http.StatusOK, downloadBundle(srv, authn.SetInfo(context.Background(), authUserWith(true))).Code)
}

func setTracking(t *testing.T, srv *SickRockServer, ctx context.Context, tracking, sharing bool) {
	t.Helper()
	_, err := srv.SetUIUsageTracking(ctx, connect.NewRequest(&sickrockpb.SetUIUsageTrackingRequest{Enabled: tracking}))
	require.NoError(t, err)
	_, err = srv.SetUIUsageBundleSharing(ctx, connect.NewRequest(&sickrockpb.SetUIUsageBundleSharingRequest{Enabled: sharing}))
	require.NoError(t, err)
}

func TestActivityLogBundleHoldsSharedLogsAndErrors(t *testing.T) {
	srv := newUIUsageTestServer(t)
	_, err := srv.repo.DB().ExecContext(t.Context(), `INSERT INTO user_accounts (id, username, password_hash, created_by) VALUES (3, 'carol', '', 'test')`)
	require.NoError(t, err)
	alice, bob, carol := userContext(1, "alice"), userContext(2, "bob"), userContext(3, "carol")
	setTracking(t, srv, alice, true, true)
	setTracking(t, srv, bob, true, true)
	setTracking(t, srv, carol, true, false)
	recordRoute(t, alice, srv, "/table/pantry")
	recordRoute(t, bob, srv, "/bob-page")
	recordRoute(t, carol, srv, "/carol-page")
	setTracking(t, srv, bob, false, true)

	errorLog := errorlog.New()
	require.NoError(t, errorLog.Fire(&log.Entry{Message: "query failed for row 42", Level: log.ErrorLevel, Data: log.Fields{}}))
	srv.SetErrorLog(errorLog)

	rec := downloadBundle(srv, authn.SetInfo(context.Background(), authUserWith(true)))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"))
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "sickrock-activity-")

	files := readZip(t, rec.Body.Bytes())
	assert.Contains(t, files["ui-usage/user-1.jsonl"], `"to":"/table/pantry"`)
	assert.NotContains(t, files, "ui-usage/user-2.jsonl", "bob turned tracking off")
	assert.NotContains(t, files, "ui-usage/user-3.jsonl", "carol tracks but does not share")
	assert.Contains(t, files[activitybundle.RecentErrorsPath], "query failed for row 42")
	assert.Contains(t, files, activitybundle.ReadmePath)
	for name, data := range files {
		assert.NotContains(t, data, "alice", "%s names a user", name)
	}

	var manifest struct {
		Notes []string `json:"notes"`
		Files []struct {
			Path    string `json:"path"`
			Records int    `json:"records"`
		} `json:"files"`
	}
	require.NoError(t, json.Unmarshal([]byte(files[activitybundle.ManifestPath]), &manifest))
	assert.Contains(t, manifest.Notes, "Health checks are not running, so there are no health issues or check runs.")
	records := map[string]int{}
	for _, f := range manifest.Files {
		records[f.Path] = f.Records
	}
	assert.Equal(t, 1, records["ui-usage/user-1.jsonl"])
	assert.Equal(t, 1, records[activitybundle.RecentErrorsPath])
	assert.Equal(t, 0, records[activitybundle.IssuesPath])
}
