package codemode

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// quickJSSHA256 is the digest GitHub lists for the release in quickjs/README.md.
const quickJSSHA256 = "2c218412cb8b17e46ee91bea7556ec38f5b9b6bd6312fddd3ceeed14aa71eaaa"

func TestQuickJSIsTheUpstreamRelease(t *testing.T) {
	sum := sha256.Sum256(quickJS)
	assert.Equal(t, quickJSSHA256, hex.EncodeToString(sum[:]))
}

// testLimits are short, so that the tests which reach them are quick.
var testLimits = RunLimits{
	Total: 20 * time.Second, Compute: 2 * time.Second, MemoryPages: 1024,
	CodeBytes: 64 << 10, ResultBytes: 10 << 10, LogBytes: 200,
}

var testSandbox = NewSandbox(testLimits)

func echo(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	if method == "Fail" {
		return nil, errors.New("Fail: permission_denied: no grant")
	}
	return json.Marshal(map[string]any{"method": method, "params": params})
}

func runScript(t *testing.T, code string) (Outcome, error) {
	t.Helper()
	return testSandbox.Run(t.Context(), Program{Code: code, Call: echo})
}

func TestScriptResults(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ code, want string }{
		"arrow function":     {`async () => { const r = await sickrock.ListItems({ tcName: 'é' }); return r }`, `{"method":"ListItems","params":{"tcName":"é"}}`},
		"plain statements":   {"const a = [1, 2]\nreturn a.at(-1)", `2`},
		"trailing comment":   {`() => 1 // one`, `1`},
		"no return value":    {`async () => {}`, `null`},
		"no parameters":      {`() => sickrock.GetNavigation()`, `{"method":"GetNavigation","params":{}}`},
		"parallel calls":     {`async () => (await Promise.all([1, 2, 3].map(i => sickrock.GetItem({ i })))).map(r => r.params.i)`, `[1,2,3]`},
		"errors are caught":  {`async () => { try { await sickrock.Fail() } catch (e) { return e.message } }`, `"Fail: permission_denied: no grant"`},
		"the clock is right": {`() => Date.now() > 1.7e12`, `true`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			out, err := runScript(t, c.code)
			require.NoError(t, err)
			assert.JSONEq(t, c.want, string(out.Result))
		})
	}
}

func TestScriptErrors(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ code, want string }{
		"syntax":             {`async () => { let let }`, "SyntaxError"},
		"thrown":             {`() => { throw new Error('boom') }`, "boom"},
		"thrown value":       {`() => { throw { a: 1 } }`, `thrown: {"a":1}`},
		"uncaught API error": {`() => sickrock.Fail()`, "no grant"},
		"not JSON":           {`() => 1n`, "BigInt"},
		"never settles":      {`() => new Promise(() => {})`, "without a result"},
		"stack overflow":     {`() => { const f = () => f(); f() }`, "call stack"},
		"large result":       {`() => 'x'.repeat(20000)`, "too much data"},
		"huge result":        {`() => 'x'.repeat(5e6)`, "too much data"},
		"large script":       {strings.Repeat(" ", 65<<10), "over 65536 bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := runScript(t, c.code)
			require.ErrorContains(t, err, c.want)
		})
	}
}

// TestRunawayScriptsAreStopped runs one after another: each uses a whole CPU or a lot of memory.
func TestRunawayScriptsAreStopped(t *testing.T) {
	for name, c := range map[string]struct{ code, want string }{
		"endless loop":        {`() => { for (;;); }`, errComputeTime.Error()},
		"endless promises":    {`async () => { for (;;) await null }`, errComputeTime.Error()},
		"slow regex":          {`() => /(a+)+$/.test('a'.repeat(40) + 'b')`, errComputeTime.Error()},
		"catches everything":  {`() => { for (;;) { try { for (;;); } catch {} } }`, errComputeTime.Error()},
		"memory":              {`() => { const a = []; for (;;) a.push(new Uint8Array(1e6).fill(1)) }`, "out of memory"},
		"endless output line": {`async () => { const s = await import('qjs:std'); for (;;) s.out.puts('x'.repeat(1e5)) }`, errTooMuchData.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			_, err := runScript(t, c.code)
			require.ErrorContains(t, err, c.want)
			assert.Less(t, time.Since(start), 10*time.Second)
		})
	}
}

func TestScriptsReachNothingOutside(t *testing.T) {
	t.Setenv("SICKROCK_TEST_SECRET", "hunter2")
	out, err := runScript(t, `async () => {
		const std = await import('qjs:std'), os = await import('qjs:os')
		const attempt = (f) => { try { return f() } catch (e) { return null } }
		return {
			env: std.getenviron(),
			root: os.readdir('/')[0],
			here: os.readdir('.')[0],
			read: attempt(() => std.loadFile('/etc/hostname')),
			write: attempt(() => std.open('/tmp/x', 'w')),
			network: [typeof fetch, typeof XMLHttpRequest, typeof WebSocket, typeof std.urlGet, typeof os.connect, typeof os.Socket],
			processes: [typeof os.exec, typeof std.popen, typeof os.Worker],
		}
	}`)
	require.NoError(t, err)
	assert.JSONEq(t, `{"env":{},"root":[],"here":[],"read":null,"write":null,
		"network":["undefined","undefined","undefined","undefined","undefined","undefined"],
		"processes":["undefined","undefined","undefined"]}`, string(out.Result))
}

func TestScriptsDoNotShareState(t *testing.T) {
	t.Parallel()
	_, err := runScript(t, `() => { globalThis.leak = 1; Object.prototype.leak = 2; return 1 }`)
	require.NoError(t, err)
	out, err := runScript(t, `() => [typeof leak, typeof ({}).leak]`)
	require.NoError(t, err)
	assert.JSONEq(t, `["undefined","undefined"]`, string(out.Result))

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			o, runErr := testSandbox.Run(t.Context(), Program{Call: echo, Code: `async () => { let n = 0; for (let i = 0; i < 50; i++) n += (await sickrock.X({ i })).params.i; return n }`})
			assert.Equal(t, "1225 <nil>", fmt.Sprint(string(o.Result), " ", runErr))
		})
	}
	wg.Wait()
}

func TestAPITimeIsNotComputeTimeButIsLimited(t *testing.T) {
	t.Parallel()
	limits := testLimits
	limits.Compute, limits.Total = time.Second, 4*time.Second
	slow := func(ctx context.Context, _ string, _ json.RawMessage) (json.RawMessage, error) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(1500 * time.Millisecond):
			return json.RawMessage(`1`), nil
		}
	}
	box := &Sandbox{limits: limits, compiled: testSandbox.compiled}
	out, err := box.Run(t.Context(), Program{Code: `() => sickrock.X()`, Call: slow})
	require.NoError(t, err)
	assert.JSONEq(t, `1`, string(out.Result))

	_, err = box.Run(t.Context(), Program{Code: `async () => { for (;;) { try { await sickrock.X() } catch {} } }`, Call: slow})
	require.ErrorIs(t, err, errTotalTime)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = box.Run(ctx, Program{Code: `() => 1`, Call: slow})
	require.ErrorIs(t, err, context.Canceled, "a caller that went away stops its script")
}

func TestLogsAreKeptAndCapped(t *testing.T) {
	t.Parallel()
	out, err := runScript(t, `() => { console.log('a', { b: 1 }, undefined); console.error(new Error('bad')); throw new Error('x') }`)
	require.Error(t, err)
	assert.Equal(t, []string{`a {"b":1} undefined`, "Error: bad"}, out.Logs, "a failed script still has its logs")

	out, err = runScript(t, `() => { for (let i = 0; i < 1000; i++) console.log('é'.repeat(20)) }`)
	require.NoError(t, err)
	assert.Less(t, len(strings.Join(out.Logs, "")), testLimits.LogBytes+100)
	assert.Contains(t, out.Logs[len(out.Logs)-1], "more output dropped")
}

func TestSearchScriptsHaveTheSpecAndNoAPI(t *testing.T) {
	t.Parallel()
	p := Program{Spec: json.RawMessage(`{"A":{"write":true},"B":{"write":false}}`), Denied: []string{"A"}}
	p.Code = `() => [spec.A.allowed, spec.B.allowed, typeof sickrock]`
	out, err := testSandbox.Run(t.Context(), p)
	require.NoError(t, err)
	assert.JSONEq(t, `[false,true,"undefined"]`, string(out.Result))

	// Even a script that speaks the host's protocol itself gets no API.
	p.Code = `async () => { const s = await import('qjs:std'); s.out.puts('{"call":"ListItems"}\n'); s.out.flush(); return s.in.getline() }`
	out, err = testSandbox.Run(t.Context(), p)
	require.NoError(t, err)
	assert.Contains(t, string(out.Result), "cannot be called here")
}
