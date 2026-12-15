// Package activitybundle writes the activity log bundle: one zip of what the server knows about
// how it is being used and where it goes wrong (health issues, health check runs, recently logged
// errors, and the UI usage logs of users who opted in to sharing them), for an administrator to
// hand to someone, or an agent, analysing the app for improvements.
//
// Users appear only by numeric id, never by username, so the bundle can be passed on without
// identifying anyone directly.
package activitybundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"time"

	armhealth "github.com/jamesread/armature-health/v2"
)

// FormatVersion changes when the bundle's layout or record fields change incompatibly.
const FormatVersion = 1

// Bundle is everything that goes into the zip.
type Bundle struct {
	GeneratedAt  time.Time
	AppVersion   string
	AppCommit    string
	HealthIssues []armhealth.IssueView
	HealthChecks []armhealth.CheckStatus
	// RecentErrors are errors logged in the last 24 hours, as the logs.recent_errors check
	// reports them now (the stored health issues are only as fresh as the check's last run).
	RecentErrors []armhealth.Issue
	UIUsage      []UserLog
	// Notes explain anything left out, e.g. that health checks are not running.
	Notes []string
}

// UserLog is one opted-in user's UI usage log, as stored (JSONL).
type UserLog struct {
	Log    []byte
	UserID int
}

// Paths inside the zip.
const (
	ManifestPath     = "manifest.json"
	ReadmePath       = "README.md"
	IssuesPath       = "health/issues.jsonl"
	ChecksPath       = "health/checks.jsonl"
	RecentErrorsPath = "health/recent-errors.jsonl"
	uiUsagePattern   = "ui-usage/user-%d.jsonl"
)

type manifest struct {
	GeneratedAt   string         `json:"generated_at"`
	AppVersion    string         `json:"app_version"`
	AppCommit     string         `json:"app_commit"`
	Notes         []string       `json:"notes,omitempty"`
	Files         []manifestFile `json:"files"`
	FormatVersion int            `json:"format_version"`
}

// bundleFile is one file of the zip, with how many records (lines) it holds.
type bundleFile struct {
	path    string
	data    []byte
	records int
}

type manifestFile struct {
	Path    string `json:"path"`
	Records int    `json:"records"`
}

type issueRecord struct {
	Attributes     map[string]string `json:"attributes,omitempty"`
	ResolvedAt     string            `json:"resolved_at,omitempty"`
	AcknowledgedAt string            `json:"acknowledged_at,omitempty"`
	CheckID        string            `json:"check_id"`
	CheckTitle     string            `json:"check_title"`
	Key            string            `json:"key"`
	Severity       string            `json:"severity"`
	Title          string            `json:"title"`
	Detail         string            `json:"detail,omitempty"`
	Link           string            `json:"link,omitempty"`
	FirstSeen      string            `json:"first_seen"`
	LastSeen       string            `json:"last_seen"`
	ID             int64             `json:"id"`
	Occurrences    int               `json:"occurrences"`
}

type checkRecord struct {
	CheckID    string `json:"check_id"`
	Title      string `json:"title"`
	Status     string `json:"status"`
	Error      string `json:"error,omitempty"`
	LastRunAt  string `json:"last_run_at,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

type recentErrorRecord struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Count  int    `json:"count"`
}

// Write writes b to w as a zip.
func Write(w io.Writer, b Bundle) error {
	zw := zip.NewWriter(w)
	m := manifest{
		FormatVersion: FormatVersion,
		GeneratedAt:   b.GeneratedAt.UTC().Format(time.RFC3339),
		AppVersion:    b.AppVersion,
		AppCommit:     b.AppCommit,
		Notes:         b.Notes,
	}
	files := []bundleFile{
		jsonl(IssuesPath, issueRecords(b.HealthIssues)),
		jsonl(ChecksPath, checkRecords(b.HealthChecks)),
		jsonl(RecentErrorsPath, recentErrorRecords(b.RecentErrors)),
	}
	for _, u := range b.UIUsage {
		files = append(files, bundleFile{fmt.Sprintf(uiUsagePattern, u.UserID), u.Log, bytes.Count(u.Log, []byte("\n"))})
	}
	for _, f := range files {
		m.Files = append(m.Files, manifestFile{Path: f.path, Records: f.records})
	}
	mb, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := add(zw, ManifestPath, b.GeneratedAt, append(mb, '\n')); err != nil {
		return err
	}
	if err := add(zw, ReadmePath, b.GeneratedAt, []byte(readme)); err != nil {
		return err
	}
	for _, f := range files {
		if err := add(zw, f.path, b.GeneratedAt, f.data); err != nil {
			return err
		}
	}
	return zw.Close()
}

func add(zw *zip.Writer, path string, modified time.Time, data []byte) error {
	fw, err := zw.CreateHeader(&zip.FileHeader{Name: path, Method: zip.Deflate, Modified: modified})
	if err != nil {
		return err
	}
	_, err = fw.Write(data)
	return err
}

// jsonl encodes records one per line. Records are plain structs, so encoding cannot fail.
func jsonl[T any](path string, records []T) bundleFile {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, r := range records {
		_ = enc.Encode(r)
	}
	return bundleFile{path, buf.Bytes(), len(records)}
}

func issueRecords(issues []armhealth.IssueView) []issueRecord {
	out := make([]issueRecord, 0, len(issues))
	for _, i := range issues {
		out = append(out, issueRecord{
			ID:             i.ID,
			CheckID:        i.CheckID,
			CheckTitle:     i.CheckTitle,
			Key:            i.IssueKey,
			Severity:       i.Severity,
			Title:          i.Title,
			Detail:         i.Detail,
			Link:           i.Link,
			Attributes:     i.Attributes,
			FirstSeen:      unixTime(i.FirstSeen),
			LastSeen:       unixTime(i.LastSeen),
			ResolvedAt:     optionalUnixTime(i.ResolvedAt),
			AcknowledgedAt: optionalUnixTime(i.AcknowledgedAt),
			Occurrences:    i.Occurrences,
		})
	}
	return out
}

func checkRecords(checks []armhealth.CheckStatus) []checkRecord {
	out := make([]checkRecord, 0, len(checks))
	for _, c := range checks {
		r := checkRecord{CheckID: c.CheckID, Title: c.Title, Status: c.Status, Error: c.Error, DurationMs: c.DurationMs}
		if c.LastRunAt > 0 {
			r.LastRunAt = unixTime(c.LastRunAt)
		}
		out = append(out, r)
	}
	return out
}

func recentErrorRecords(issues []armhealth.Issue) []recentErrorRecord {
	out := make([]recentErrorRecord, 0, len(issues))
	for _, i := range issues {
		out = append(out, recentErrorRecord{Key: i.Key, Title: i.Title, Detail: i.Detail, Count: max(i.Count, 1)})
	}
	return out
}

func unixTime(sec int64) string {
	return time.Unix(sec, 0).UTC().Format(time.RFC3339)
}

func optionalUnixTime(sec *int64) string {
	if sec == nil {
		return ""
	}
	return unixTime(*sec)
}

const readme = `# SickRock activity log bundle

What this SickRock server knows about how it is used and where it goes wrong, for finding
things to fix and improve. manifest.json lists every file with its record count, the app
version and commit, and notes on anything left out.

Every .jsonl file holds one JSON object per line. Times are RFC 3339, in UTC.

- health/issues.jsonl: issues found by background health checks, including resolved and
  acknowledged ones (resolved_at, acknowledged_at). Issues from the logs.recent_errors check
  are errors the server logged.
- health/checks.jsonl: each health check with its last run (status, error, duration_ms).
- health/recent-errors.jsonl: errors the server logged in the last 24 hours, grouped by
  message with values such as ids and numbers ignored, as of when the bundle was made.
  Counts start from when the server last started.
- ui-usage/user-<id>.jsonl: the UI usage log of each user who has opted in to tracking and
  to sharing it in this bundle (user control panel -> UI usage), keeping their newest 1000
  events. Users are identified
  by id only. Fields: ts, version (app version the browser loaded), session (random per page
  load), kind (route, sidebar, header or feedback), from, to, label, and text (what the user
  wrote, feedback only). A feedback event follows the navigation that led to it, in the same
  session.
`
