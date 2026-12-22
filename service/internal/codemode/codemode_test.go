package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	iamsqlite "github.com/jamesread/armature-iam/store/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sickrockpb "github.com/jamesread/SickRock/gen/proto"
	sickrockpbconnect "github.com/jamesread/SickRock/gen/sickrockpbconnect"
	"github.com/jamesread/SickRock/internal/iam"
	"github.com/jamesread/SickRock/internal/testdb"
)

func TestEveryAPIMethodIsAllowedOrRefused(t *testing.T) {
	methods := sickrockpb.File_sickrock_proto.Services().ByName("SickRock").Methods()
	known := map[string]bool{}
	for i := range methods.Len() {
		name := string(methods.Get(i).Name())
		known[name] = true
		_, refused := refusedMethods[name]
		assert.NotEqual(t, allowedMethods[name], refused, "%s must be in exactly one of allowedMethods and refusedMethods", name)
	}
	for name := range allowedMethods {
		assert.True(t, known[name], "%s is not an API method", name)
	}
	for name := range refusedMethods {
		assert.True(t, known[name], "%s is not an API method", name)
	}
}

func TestBuildSpec(t *testing.T) {
	doc, err := os.ReadFile("../../gen/openapi.json")
	require.NoError(t, err)
	spec, err := BuildSpec(doc)
	require.NoError(t, err)

	assert.Len(t, spec, len(allowedMethods))
	assert.NotContains(t, spec, "CreateAPIKey")
	assert.False(t, spec["ListItems"].Write)
	assert.True(t, spec["DeleteItem"].Write)

	out, err := json.Marshal(spec)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "$ref")
	items, err := json.Marshal(spec["ListItems"].Response)
	require.NoError(t, err)
	assert.Contains(t, string(items), "additionalFields", "nested schemas are inlined")
}

func TestInlineSchemaStopsAtRecursion(t *testing.T) {
	ref := map[string]any{"$ref": "#/components/schemas/Node"}
	schemas := map[string]any{"Node": map[string]any{"properties": map[string]any{"child": ref}}}
	out, err := json.Marshal(inlineSchema(ref, schemas, nil))
	require.NoError(t, err)
	assert.Contains(t, string(out), "recursive: Node")
}

// sameTable is a TableLookup for tables named after their configuration.
func sameTable(_ context.Context, name string) (database, table string, err error) {
	return "main", name, nil
}

func TestProtectedTablesAreRefusedWhateverTheyAreCalled(t *testing.T) {
	lookup := func(_ context.Context, name string) (database, table string, err error) {
		switch name {
		case "holiday_plans":
			return "main", "API_Keys", nil
		case "quoted":
			return "main", "`api_keys`", nil
		case "server_users":
			return "mysql", "user", nil
		case "feeds":
			return "main", "rss_calendar_feeds", nil
		case "missing":
			return "", "", errors.New("no such table")
		}
		return "main", name, nil
	}
	reached := 0
	s := NewBridge(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }), lookup, DefaultCallLimits).NewSession("")
	for _, c := range []struct{ method, params string }{
		{"ListItems", `{"tcName":"holiday_plans"}`},
		{"ListItems", `{"tc_name":"holiday_plans"}`},
		{"ListItems", `{"tcName":"recipes","tcName":"holiday_plans"}`},
		{"GetItem", `{"pageId":"quoted","id":"1"}`},
		{"GetItem", `{"pageId":"server_users","id":"1"}`},
		{"ListItems", `{"tcName":"missing"}`},
		{"CreateItem", `{"pageId":"feeds"}`},
		{"EditItem", `{"pageId":"table_configurations","id":"1"}`},
		{"CreateForeignKey", `{"tableName":"recipes","referencedTable":"holiday_plans"}`},
		{"CreateTableConfiguration", `{"name":"x","table":"user_accounts"}`},
		{"CreateTableConfiguration", `{"name":"x","table":"main.user_accounts"}`},
		{"CreateTableConfiguration", `{"name":"x","database":"mysql","table":"user"}`},
		{"CreateTableConfiguration", `{"name":"x","table":"sqlite_master"}`},
		{"ListItems", `["not an object"]`},
	} {
		_, err := s.Call(t.Context(), c.method, json.RawMessage(c.params))
		require.Error(t, err, "%s %s", c.method, c.params)
	}
	assert.Zero(t, reached)

	for _, c := range []struct{ method, params string }{
		{"ListItems", `{"tcName":"feeds"}`},
		{"CreateItem", `{"pageId":"recipes"}`},
		{"CreateTableConfiguration", `{"name":"x","table":"recipes"}`},
		{"ListItems", `null`},
	} {
		_, err := s.Call(t.Context(), c.method, json.RawMessage(c.params))
		require.NoError(t, err, "%s %s", c.method, c.params)
	}
	assert.Equal(t, 4, reached)
}

func respond(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

func TestCallReachesTheAPIAsTheCaller(t *testing.T) {
	var got *http.Request
	bridge := NewBridge(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		_, _ = w.Write([]byte(`{"deleted":true}`))
	}), sameTable, DefaultCallLimits)
	s := bridge.NewSession("Bearer sk_x")

	res, err := s.Call(t.Context(), "DeleteItem", json.RawMessage(`{"pageId":"a","id":"1"}`))
	require.NoError(t, err)
	assert.JSONEq(t, `{"deleted":true}`, string(res))
	assert.Equal(t, sickrockpbconnect.SickRockDeleteItemProcedure, got.URL.Path)
	assert.Equal(t, "Bearer sk_x", got.Header.Get("Authorization"))
	calls, writes := s.Calls()
	assert.Equal(t, 1, calls)
	assert.Equal(t, []string{"DeleteItem"}, writes)
}

func TestCallNeverSendsRefusedMethods(t *testing.T) {
	bridge := NewBridge(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the API was reached")
	}), sameTable, DefaultCallLimits)
	s := bridge.NewSession("Bearer sk_x")
	for _, method := range []string{"CreateAPIKey", "PreviewRssCalendarFeed", "DropColumn", "Nope", "", "../x", "ListItems/", "http://example.com/"} {
		_, err := s.Call(t.Context(), method, nil)
		require.Error(t, err, method)
	}
	calls, _ := s.Calls()
	assert.Zero(t, calls)
}

func TestCallLimits(t *testing.T) {
	limits := CallLimits{Calls: 3, Writes: 1, RequestBytes: 20, ResponseBytes: 10, TotalBytes: 100}
	call := func(s *Session, method, params string) error {
		_, err := s.Call(t.Context(), method, json.RawMessage(params))
		return err
	}

	s := NewBridge(respond(http.StatusOK, `{}`), sameTable, limits).NewSession("")
	require.ErrorContains(t, call(s, "ListItems", strings.Repeat(" ", 21)), "over 20 bytes")
	require.NoError(t, call(s, "DeleteItem", `{}`))
	require.ErrorContains(t, call(s, "DeleteItem", `{}`), "limit of 1 changes")
	require.NoError(t, call(s, "ListItems", `{}`))
	require.NoError(t, call(s, "ListItems", `{}`))
	require.ErrorContains(t, call(s, "ListItems", `{}`), "limit of 3 API calls")

	s = NewBridge(respond(http.StatusOK, strings.Repeat("x", 11)), sameTable, limits).NewSession("")
	require.ErrorContains(t, call(s, "ListItems", `{}`), "too large")

	limits.TotalBytes = 15
	s = NewBridge(respond(http.StatusOK, strings.Repeat("x", 10)), sameTable, limits).NewSession("")
	require.NoError(t, call(s, "ListItems", `{}`))
	require.ErrorContains(t, call(s, "ListItems", `{}`), "too large", "responses count together")
}

func TestFailedCallsReportTheAPIErrorAndAreNotWrites(t *testing.T) {
	s := NewBridge(respond(http.StatusForbidden, `{"code":"permission_denied","message":"no grant"}`), sameTable, DefaultCallLimits).NewSession("")
	_, err := s.Call(t.Context(), "DeleteItem", nil)
	require.EqualError(t, err, "DeleteItem: permission_denied: no grant")
	_, writes := s.Calls()
	assert.Empty(t, writes)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = s.Call(ctx, "ListItems", nil)
	require.ErrorIs(t, err, context.Canceled)
}

// TestCallIsAuthorizedByTheRealAuthLayer checks that a script has exactly its API key's rights.
func TestCallIsAuthorizedByTheRealAuthLayer(t *testing.T) {
	db := testdb.NewMigratedSQLite(t)
	st := iamsqlite.New(db.DB)
	_, err := db.ExecContext(t.Context(), `INSERT INTO user_accounts (id, username, password_hash, created_by) VALUES (1, 'admin', '', 'test')`)
	require.NoError(t, err)
	require.NoError(t, st.EnsureRBACBootstrap(t.Context()))
	_, err = st.CreateAPIKey(t.Context(), 1, "ro", "sk_readonly", true)
	require.NoError(t, err)
	auth, err := iam.NewAuthLayer(st, db.DB, nil)
	require.NoError(t, err)
	_, api := sickrockpbconnect.NewSickRockHandler(sickrockpbconnect.UnimplementedSickRockHandler{})
	bridge := NewBridge(auth.WrapHandler(api), sameTable, DefaultCallLimits)

	_, err = bridge.NewSession("Bearer sk_readonly").Call(t.Context(), "ListItems", nil)
	require.ErrorContains(t, err, "unimplemented", "a read passes authorization and reaches the API")
	_, err = bridge.NewSession("Bearer sk_readonly").Call(t.Context(), "DeleteItem", nil)
	require.ErrorContains(t, err, "read-only API key")
	_, err = bridge.NewSession("Bearer sk_wrong").Call(t.Context(), "ListItems", nil)
	require.ErrorContains(t, err, "unauthenticated")
	_, err = bridge.NewSession("").Call(t.Context(), "ListItems", nil)
	require.ErrorContains(t, err, "unauthenticated")
}

func TestAdmission(t *testing.T) {
	now := time.Unix(1000, 0)
	a := NewAdmission(AdmissionLimits{PerUser: 3, Window: time.Minute, ConcurrentPerUser: 1, Concurrent: 2})
	a.now = func() time.Time { return now }

	release1, err := a.Start(1)
	require.NoError(t, err)
	_, err = a.Start(1)
	require.ErrorIs(t, err, ErrBusy, "one at a time per user")
	release2, err := a.Start(2)
	require.NoError(t, err)
	_, err = a.Start(3)
	require.ErrorIs(t, err, ErrBusy, "two at a time for everyone")

	release1()
	release1() // releasing twice frees one place only
	for range 2 {
		release, startErr := a.Start(1)
		require.NoError(t, startErr)
		release()
	}
	_, err = a.Start(1)
	require.ErrorContains(t, err, "rate limit")
	require.ErrorContains(t, err, "1m0s")

	now = now.Add(61 * time.Second)
	release1, err = a.Start(1)
	require.NoError(t, err)
	_, err = a.Start(3)
	require.ErrorIs(t, err, ErrBusy)
	release1()
	release2()
	assert.Empty(t, a.running)
	assert.Zero(t, a.total)
}
