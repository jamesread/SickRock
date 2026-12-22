package codemode

import (
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

//go:embed quickjs/qjs-wasi.wasm
var quickJS []byte

//go:embed bootstrap.js
var bootstrapJS string

// RunLimits bound one script.
type RunLimits struct {
	Total       time.Duration // whole run, API calls included
	Compute     time.Duration // time in the script itself, API calls left out
	MemoryPages uint32        // WebAssembly memory, in 64 KiB pages
	CodeBytes   int           // size of the script
	ResultBytes int           // size of what it returns
	LogBytes    int           // console output kept; the rest is dropped
}

// DefaultRunLimits are used by the MCP server.
var DefaultRunLimits = RunLimits{
	Total: 30 * time.Second, Compute: 5 * time.Second, MemoryPages: 1024,
	CodeBytes: 64 << 10, ResultBytes: 100 << 10, LogBytes: 16 << 10,
}

// Sandbox runs scripts in QuickJS compiled to WebAssembly. Every script gets a new instance with its
// own memory, and no files, network, environment variables or processes: the WebAssembly module is
// given nothing but a clock, random numbers and its standard streams, which carry messages to the
// host (see bootstrap.js). The WebAssembly runtime is the security boundary, not the JavaScript.
type Sandbox struct {
	compiled func() (*engine, error)
	limits   RunLimits
}

type engine struct {
	runtime wazero.Runtime
	module  wazero.CompiledModule
}

// NewSandbox returns a sandbox. QuickJS is compiled when the first script runs.
func NewSandbox(limits RunLimits) *Sandbox {
	return &Sandbox{limits: limits, compiled: sync.OnceValues(func() (*engine, error) {
		return newEngine(context.Background(), limits.MemoryPages)
	})}
}

func newEngine(ctx context.Context, memoryPages uint32) (*engine, error) {
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().
		WithMemoryLimitPages(memoryPages).
		WithCloseOnContextDone(true))
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		return nil, fmt.Errorf("set up WASI: %w", err)
	}
	module, err := rt.CompileModule(ctx, quickJS)
	if err != nil {
		return nil, fmt.Errorf("compile QuickJS: %w", err)
	}
	return &engine{runtime: rt, module: module}, nil
}

// CallFunc makes an API call for a script.
type CallFunc func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error)

// Program is a script and what it can use: either the API (Call) or the API's description (Spec).
type Program struct {
	Call   CallFunc
	Code   string
	Denied []string        // methods in Spec the caller has no permission for
	Spec   json.RawMessage // from BuildSpec; when set, the script cannot call the API
}

// Outcome is what a script returned and logged.
type Outcome struct {
	Result json.RawMessage
	Logs   []string
}

var (
	errComputeTime = errors.New("the script used too much computing time")
	errTotalTime   = errors.New("the script took too long")
	errTooMuchData = errors.New("the script sent too much data at once; return less, for example only the fields you need")
	errNoResult    = errors.New("the script ended without a result: it ran out of memory, or waits for something that never happens")
	errInternal    = errors.New("the script could not be run")
)

// Run runs a script. The outcome holds its logs even when it fails. Errors are safe to show to the
// script's author.
func (s *Sandbox) Run(ctx context.Context, p Program) (Outcome, error) {
	if len(p.Code) > s.limits.CodeBytes {
		return Outcome{}, fmt.Errorf("the script is over %d bytes", s.limits.CodeBytes)
	}
	eng, err := s.compiled()
	if err != nil {
		log.WithError(err).Error("MCP sandbox is unavailable")
		return Outcome{}, errInternal
	}
	input, err := json.Marshal(struct {
		Code   string          `json:"code"`
		Spec   json.RawMessage `json:"spec,omitempty"`
		Denied []string        `json:"denied"`
	}{p.Code, p.Spec, append([]string{}, p.Denied...)})
	if err != nil {
		return Outcome{}, errInternal
	}
	ctx, cancelTotal := context.WithTimeoutCause(ctx, s.limits.Total, errTotalTime)
	defer cancelTotal()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	h := &host{ctx: ctx, cancel: cancel, call: p.Call, limits: s.limits, computeLeft: s.limits.Compute}
	h.replies.Write(append(input, '\n'))
	h.startClock()
	runErr := eng.run(ctx, h)
	h.stopClock()
	return h.outcome(runErr)
}

func (e *engine) run(ctx context.Context, h *host) error {
	mod, err := e.runtime.InstantiateModule(ctx, e.module, wazero.NewModuleConfig().
		WithName(""). // no name, so instances can run side by side
		WithArgs("qjs", "--std", "-e", bootstrapJS).
		WithStdin(&h.replies).
		WithStdout(h).
		WithStderr(io.Discard).
		WithRandSource(rand.Reader).
		WithSysWalltime().
		WithSysNanotime())
	if mod != nil {
		_ = mod.Close(context.WithoutCancel(ctx))
	}
	return err
}

// message is a line from the script to the host. Only one of call, log and done is used.
type message struct {
	Log    *string         `json:"log"`
	Error  *string         `json:"error"`
	Call   string          `json:"call"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Done   bool            `json:"done"`
}

// host is the other end of a script's standard streams. The script is single-threaded and its writes
// call Write directly, so an API call runs inside Write and its reply is there to read afterwards.
type host struct {
	ctx         context.Context //nolint:containedctx // io.Writer has no context argument
	cancel      context.CancelCauseFunc
	call        CallFunc
	clock       *time.Timer
	clockStart  time.Time
	done        *message
	logs        []string
	replies     bytes.Buffer
	line        bytes.Buffer
	limits      RunLimits
	computeLeft time.Duration
	logBytes    int
}

// startClock and stopClock measure computing time. It is stopped during API calls.
func (h *host) startClock() {
	h.clockStart = time.Now()
	h.clock = time.AfterFunc(h.computeLeft, func() { h.cancel(errComputeTime) })
}

func (h *host) stopClock() {
	h.clock.Stop()
	h.computeLeft -= time.Since(h.clockStart)
}

func (h *host) Write(p []byte) (int, error) {
	if h.done != nil || h.ctx.Err() != nil {
		return 0, io.ErrClosedPipe
	}
	for part := range bytes.SplitAfterSeq(p, []byte{'\n'}) {
		if h.line.Len()+len(part) > h.maxLine() {
			h.cancel(errTooMuchData)
			return 0, errTooMuchData
		}
		h.line.Write(part)
		h.receiveCompleteLine()
	}
	return len(p), nil
}

func (h *host) receiveCompleteLine() {
	if line, complete := bytes.CutSuffix(h.line.Bytes(), []byte{'\n'}); complete {
		line = bytes.Clone(line)
		h.line.Reset()
		h.receive(line)
	}
}

// maxLine leaves room for the largest request and its envelope.
func (h *host) maxLine() int {
	return max(h.limits.ResultBytes, DefaultCallLimits.RequestBytes) + 1<<10
}

func (h *host) receive(line []byte) {
	var m message
	if err := json.Unmarshal(line, &m); err != nil {
		h.addLog(string(line)) // not from bootstrap.js: the script wrote to its output directly
		return
	}
	switch {
	case h.done != nil:
	case m.Done:
		h.done = &m
	case m.Log != nil:
		h.addLog(*m.Log)
	default:
		h.answer(m.Call, m.Params)
	}
}

func (h *host) addLog(s string) {
	left := h.limits.LogBytes - h.logBytes
	if left <= 0 {
		return
	}
	if len(s) >= left {
		s = strings.ToValidUTF8(s[:left], "") + "… (more output dropped)"
	}
	h.logBytes += len(s) + 1
	h.logs = append(h.logs, s)
}

func (h *host) answer(method string, params json.RawMessage) {
	h.stopClock()
	defer h.startClock()
	reply := map[string]any{}
	if result, err := h.makeCall(method, params); err != nil {
		reply["error"] = err.Error()
	} else {
		reply["result"] = result
	}
	line, err := json.Marshal(reply)
	if err != nil {
		line = []byte(`{"error":"the API sent an invalid reply"}`)
	}
	h.replies.Write(append(line, '\n'))
}

func (h *host) makeCall(method string, params json.RawMessage) (json.RawMessage, error) {
	if h.call == nil {
		return nil, errors.New("the API cannot be called here; use the execute tool")
	}
	return h.call(h.ctx, method, params)
}

func (h *host) outcome(runErr error) (Outcome, error) {
	out := Outcome{Logs: h.logs}
	if h.done == nil {
		return out, h.unfinished(runErr)
	}
	if h.done.Error != nil {
		return out, errors.New(*h.done.Error)
	}
	if len(h.done.Result) > h.limits.ResultBytes {
		return out, errTooMuchData
	}
	out.Result = h.done.Result
	return out, nil
}

// unfinished explains why a script ended without a result.
func (h *host) unfinished(runErr error) error {
	if cause := context.Cause(h.ctx); cause != nil {
		return cause
	}
	log.WithError(runErr).Debug("MCP script ended without a result")
	return errNoResult
}
