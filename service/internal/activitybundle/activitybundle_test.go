package activitybundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"testing"
	"time"

	armhealth "github.com/jamesread/armature-health/v2"
	"github.com/jamesread/armature-health/v2/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWrite(t *testing.T) {
	resolved := int64(1_700_000_100)
	b := Bundle{
		GeneratedAt: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
		AppVersion:  "1.2.3",
		AppCommit:   "abc",
		HealthIssues: []armhealth.IssueView{{CheckTitle: "Broken links", Issue: store.Issue{
			ID: 7, CheckID: "nav.links", IssueKey: "nav:42", Severity: "warning", Title: "Link 42 is broken",
			FirstSeen: 1_700_000_000, LastSeen: 1_700_000_050, ResolvedAt: &resolved, Occurrences: 3,
		}}},
		HealthChecks: []armhealth.CheckStatus{{CheckID: "nav.links", Title: "Broken links", Status: "ok"}},
		RecentErrors: []armhealth.Issue{{Key: "log:1", Title: "Logged error: boom", Detail: "once"}},
		UIUsage:      []UserLog{{UserID: 3, Log: []byte("{\"kind\":\"route\"}\n{\"kind\":\"feedback\"}\n")}},
		Notes:        []string{"a note"},
	}
	var buf bytes.Buffer
	require.NoError(t, Write(&buf, b))

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	require.NoError(t, err)
	files := map[string]string{}
	var names []string
	for _, f := range zr.File {
		rc, err := f.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(rc)
		require.NoError(t, err)
		files[f.Name] = string(data)
		names = append(names, f.Name)
	}
	assert.Equal(t, []string{ManifestPath, ReadmePath, IssuesPath, ChecksPath, RecentErrorsPath, "ui-usage/user-3.jsonl"}, names)

	var issue map[string]any
	require.NoError(t, json.Unmarshal([]byte(files[IssuesPath]), &issue))
	assert.Equal(t, "nav:42", issue["key"])
	assert.Equal(t, "2023-11-14T22:13:20Z", issue["first_seen"])
	assert.Equal(t, "2023-11-14T22:15:00Z", issue["resolved_at"])
	assert.NotContains(t, issue, "acknowledged_at")

	var check map[string]any
	require.NoError(t, json.Unmarshal([]byte(files[ChecksPath]), &check))
	assert.NotContains(t, check, "last_run_at", "a check that never ran has no run time")

	var recent map[string]any
	require.NoError(t, json.Unmarshal([]byte(files[RecentErrorsPath]), &recent))
	assert.EqualValues(t, 1, recent["count"], "a zero count means once")

	var m manifest
	require.NoError(t, json.Unmarshal([]byte(files[ManifestPath]), &m))
	assert.Equal(t, FormatVersion, m.FormatVersion)
	assert.Equal(t, "2026-12-06T12:00:00Z", m.GeneratedAt)
	assert.Equal(t, []string{"a note"}, m.Notes)
	assert.Contains(t, m.Files, manifestFile{Path: "ui-usage/user-3.jsonl", Records: 2})
	assert.Contains(t, m.Files, manifestFile{Path: IssuesPath, Records: 1})
}
