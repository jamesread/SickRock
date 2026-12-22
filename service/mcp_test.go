package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jamesread/SickRock/internal/iam"
	"github.com/jamesread/SickRock/internal/repo"
	srvpkg "github.com/jamesread/SickRock/internal/server"
	"github.com/jamesread/SickRock/internal/testdb"
)

// mcpClient sends MCP requests to the application's real router, database and auth.
type mcpClient struct {
	t       *testing.T
	router  http.Handler
	key     string
	session string
}

// newMCPClients returns clients with a full-access and a read-only key of the admin.
func newMCPClients(t *testing.T) (full, readOnly *mcpClient) {
	t.Helper()
	t.Setenv("DB_NAME", "main")
	ctx := t.Context()
	db := testdb.NewMigratedSQLite(t)
	repository := repo.NewRepository(db)
	require.NoError(t, repository.UpdateSystemTableConfigurations(ctx))
	store := iam.NewStore(db)
	require.NoError(t, bootstrapIAM(ctx, store))
	admin, err := store.GetUserByUsername(ctx, "admin")
	require.NoError(t, err)
	_, err = store.CreateAPIKey(ctx, admin.ID, "full", "sk_full", false)
	require.NoError(t, err)
	_, err = store.CreateAPIKey(ctx, admin.ID, "ro", "sk_ro", true)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `CREATE TABLE fruit (id INTEGER PRIMARY KEY, name TEXT)`)
	require.NoError(t, err)
	// Two innocent-looking configurations: an ordinary table, and one made in the UI over a secret one.
	_, err = db.ExecContext(ctx, `INSERT INTO table_configurations (name, title, db, "table") VALUES ('fruit', 'Fruit', 'main', 'fruit'), ('innocent', 'Innocent', 'main', 'api_keys')`)
	require.NoError(t, err)
	auth, err := iam.NewAuthLayer(store, db.DB, nil)
	require.NoError(t, err)
	router := newRouter(srvpkg.NewSickRockServer(repository, auth), auth, t.TempDir(), repository)
	return connectMCP(t, router, "sk_full"), connectMCP(t, router, "sk_ro")
}

func connectMCP(t *testing.T, router http.Handler, key string) *mcpClient {
	t.Helper()
	c := &mcpClient{t: t, router: router, key: key}
	w := c.post(map[string]any{"jsonrpc": "2.0", "id": 0, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "test", "version": "1"},
	}})
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	c.session = w.Header().Get("Mcp-Session-Id")
	return c
}

func (c *mcpClient) post(body any) *httptest.ResponseRecorder {
	c.t.Helper()
	b, err := json.Marshal(body)
	require.NoError(c.t, err)
	req := httptest.NewRequestWithContext(c.t.Context(), http.MethodPost, "/mcp", strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+c.key)
	if c.session != "" {
		req.Header.Set("Mcp-Session-Id", c.session)
	}
	w := httptest.NewRecorder()
	c.router.ServeHTTP(w, req)
	return w
}

// tool calls a tool and returns its text, and whether it reported an error.
func (c *mcpClient) tool(name, code string) (string, bool) {
	c.t.Helper()
	w := c.post(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": name, "arguments": map[string]any{"code": code}},
	})
	require.Equal(c.t, http.StatusOK, w.Code, w.Body.String())
	var res struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	require.NoError(c.t, json.Unmarshal(w.Body.Bytes(), &res), w.Body.String())
	require.Len(c.t, res.Result.Content, 1, w.Body.String())
	return res.Result.Content[0].Text, res.Result.IsError
}

func TestMCPExecuteChangesItems(t *testing.T) {
	full, readOnly := newMCPClients(t)

	text, failed := full.tool("execute", `async () => {
		for (const name of ['apple', 'pear', 'plum']) await sickrock.CreateItem({ pageId: 'fruit', additionalFields: { name } })
		let { items } = await sickrock.ListItems({ tcName: 'fruit' })
		const id = (name) => items.find(i => i.additionalFields.name === name).id
		await sickrock.EditItem({ pageId: 'fruit', id: id('pear'), additionalFields: { name: 'quince' } })
		await sickrock.DeleteItem({ pageId: 'fruit', id: id('plum') })
		items = (await sickrock.ListItems({ tcName: 'fruit' })).items
		console.log('done')
		return items.map(i => i.additionalFields.name).sort()
	}`)
	require.False(t, failed, text)
	assert.JSONEq(t, `{"result":["apple","quince"],"logs":["done"]}`, text)

	text, failed = full.tool("execute", `async () => {
		await sickrock.CreateItem({ pageId: 'fruit', additionalFields: { name: 'fig' } })
		await sickrock.GetItem({ pageId: 'nope', id: '1' })
	}`)
	assert.True(t, failed)
	assert.Contains(t, text, "Changes already made, and not undone: CreateItem x1")

	text, failed = readOnly.tool("execute", `async () => (await sickrock.ListItems({ tcName: 'fruit' })).items.length`)
	require.False(t, failed, text)
	assert.JSONEq(t, `{"result":3}`, text)
	text, failed = readOnly.tool("execute", `() => sickrock.DeleteItem({ pageId: 'fruit', id: '1' })`)
	assert.True(t, failed)
	assert.Contains(t, text, "read-only API key")
}

func TestMCPExecuteCannotReachCredentials(t *testing.T) {
	full, _ := newMCPClients(t)
	for _, code := range []string{
		`() => sickrock.ListItems({ tcName: 'innocent' })`,
		`() => sickrock.CreateTableConfiguration({ name: 'x', database: 'main', table: 'user_accounts' })`,
		`() => sickrock.CreateItem({ pageId: 'table_configurations', additionalFields: { name: 'x', db: 'main', table: 'api_keys' } })`,
		`() => sickrock.CreateItem({ pageId: 'table_rss_calendar_feeds', additionalFields: { url: 'http://169.254.169.254/' } })`,
		`() => sickrock.GetAPIKeys()`,
	} {
		text, failed := full.tool("execute", code)
		assert.True(t, failed, code)
		assert.Contains(t, text, "may not", code)
		assert.NotContains(t, text, "sk_", code)
	}
}

func TestMCPSearchAndToolList(t *testing.T) {
	full, readOnly := newMCPClients(t)
	w := full.post(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	var list struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	names := []string{}
	for _, tool := range list.Result.Tools {
		names = append(names, tool.Name)
	}
	assert.ElementsMatch(t, []string{"search", "execute"}, names)

	const query = `() => [spec.ListItems.allowed, spec.DeleteItem.allowed, 'CreateAPIKey' in spec, typeof sickrock]`
	text, failed := full.tool("search", query)
	require.False(t, failed, text)
	assert.JSONEq(t, `{"result":[true,true,false,"undefined"]}`, text)
	text, failed = readOnly.tool("search", query)
	require.False(t, failed, text)
	assert.JSONEq(t, `{"result":[true,false,false,"undefined"]}`, text)
}

func TestMCPNeedsAnAPIKeyAndIsRateLimited(t *testing.T) {
	full, _ := newMCPClients(t)
	stranger := &mcpClient{t: t, router: full.router, key: "sk_wrong", session: full.session}
	assert.Equal(t, http.StatusUnauthorized, stranger.post(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}).Code)

	for range 30 {
		text, failed := full.tool("search", `() => 1`)
		require.False(t, failed, text)
	}
	text, failed := full.tool("execute", `() => 1`)
	assert.True(t, failed)
	assert.Contains(t, text, "rate limit")
}
