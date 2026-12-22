package codemode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
)

// CallLimits bound what one script may do through the API.
type CallLimits struct {
	Calls         int // API calls
	Writes        int // API calls that change something
	RequestBytes  int // size of one request
	ResponseBytes int // size of one response
	TotalBytes    int // size of all responses together
}

// DefaultCallLimits are the limits of one script.
var DefaultCallLimits = CallLimits{
	Calls: 200, Writes: 100, RequestBytes: 256 << 10, ResponseBytes: 4 << 20, TotalBytes: 16 << 20,
}

// Bridge carries scripts' API calls to the SickRock API, in process. It is the only way out of a
// script: it reaches no other host, and nothing on this one but the methods in allowedMethods.
type Bridge struct {
	api    http.Handler
	tables TableLookup
	limits CallLimits
}

// NewBridge returns a bridge to api: the Connect handler wrapped in its authentication, serving
// paths such as /sickrock.SickRock/ListItems. tables finds the table behind a table configuration.
func NewBridge(api http.Handler, tables TableLookup, limits CallLimits) *Bridge {
	return &Bridge{api: api, tables: tables, limits: limits}
}

// Session makes the API calls of one script, as the user who submitted it.
type Session struct {
	bridge        *Bridge
	authorization string
	writes        []string
	calls         int
	bytes         int
	mu            sync.Mutex
}

// NewSession starts a script's session. authorization is the Authorization header the script was
// submitted with. The API checks it on every call, and scripts never see it.
func (b *Bridge) NewSession(authorization string) *Session {
	return &Session{bridge: b, authorization: authorization}
}

// Calls returns how many API calls the script has made, and the methods of its successful writes
// in order. A script that fails half-way has still made those changes.
func (s *Session) Calls() (calls int, writes []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls, append([]string(nil), s.writes...)
}

// Call runs one API method. params and the result are the method's request and response as JSON.
// Errors are safe to show to the script.
func (s *Session) Call(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.admit(ctx, method, params); err != nil {
		return nil, err
	}
	body, err := s.checkedBody(ctx, method, params)
	if err != nil {
		return nil, err
	}
	res := s.send(ctx, method, body)
	s.bytes += res.body.Len()
	if err := s.checkResponse(ctx, method, res); err != nil {
		return nil, err
	}
	return res.body.Bytes(), nil
}

// admit counts a call and refuses it when the method or the script's limits do not allow it.
func (s *Session) admit(ctx context.Context, method string, params json.RawMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := checkMethod(method); err != nil {
		return err
	}
	if err := s.checkLimits(method, params); err != nil {
		return err
	}
	s.calls++
	return nil
}

func (s *Session) checkLimits(method string, params json.RawMessage) error {
	limits := s.bridge.limits
	if len(params) > limits.RequestBytes {
		return fmt.Errorf("%s: the request is over %d bytes", method, limits.RequestBytes)
	}
	if s.calls >= limits.Calls {
		return fmt.Errorf("this script has made its limit of %d API calls", limits.Calls)
	}
	if isWrite(method) && len(s.writes) >= limits.Writes {
		return fmt.Errorf("this script has made its limit of %d changes", limits.Writes)
	}
	return nil
}

func checkMethod(method string) error {
	if allowedMethods[method] {
		return nil
	}
	if reason, ok := refusedMethods[method]; ok {
		return fmt.Errorf("scripts may not call %s: %s", method, reason)
	}
	return fmt.Errorf("there is no API method %q; use the search tool to find one", method)
}

// checkedBody checks the tables a request names and returns the request to send. It is encoded
// again from what was checked, so the API cannot read it differently.
func (s *Session) checkedBody(ctx context.Context, method string, params json.RawMessage) ([]byte, error) {
	fields := map[string]any{}
	if len(params) > 0 {
		dec := json.NewDecoder(bytes.NewReader(params))
		dec.UseNumber()
		if err := dec.Decode(&fields); err != nil {
			return nil, fmt.Errorf("%s: the request must be an object", method)
		}
	}
	if fields == nil {
		fields = map[string]any{}
	}
	if err := checkTables(ctx, s.bridge.tables, method, fields); err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}

func (s *Session) send(ctx context.Context, method string, body []byte) *cappedResponse {
	limits := s.bridge.limits
	res := &cappedResponse{header: http.Header{}, max: min(limits.ResponseBytes, limits.TotalBytes-s.bytes)}
	// The method is on the allowlist, so the path is always valid.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, procedure(method), bytes.NewReader(body))
	if err != nil {
		res.WriteHeader(http.StatusInternalServerError)
		return res
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	if s.authorization != "" {
		req.Header.Set("Authorization", s.authorization)
	}
	s.bridge.api.ServeHTTP(res, req)
	return res
}

func (s *Session) checkResponse(ctx context.Context, method string, res *cappedResponse) error {
	if res.succeeded() && isWrite(method) {
		s.writes = append(s.writes, method)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return responseError(method, res)
}

func responseError(method string, res *cappedResponse) error {
	if res.overflow {
		return fmt.Errorf("%s: the response is too large; ask for less, or filter with where", method)
	}
	if !res.succeeded() {
		return fmt.Errorf("%s: %s", method, connectErrorMessage(res))
	}
	return nil
}

// connectErrorMessage reads the code and message of a Connect error response.
func connectErrorMessage(res *cappedResponse) string {
	var e struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(res.body.Bytes(), &e) != nil || e.Code == "" {
		return fmt.Sprintf("failed with status %d", res.status)
	}
	return e.Code + ": " + e.Message
}

var errResponseTooLarge = errors.New("response too large")

// cappedResponse is an in-memory http.ResponseWriter that refuses to hold more than max bytes.
type cappedResponse struct {
	header   http.Header
	body     bytes.Buffer
	max      int
	status   int
	overflow bool
}

func (r *cappedResponse) Header() http.Header { return r.header }

func (r *cappedResponse) succeeded() bool { return r.status == http.StatusOK || r.status == 0 }

func (r *cappedResponse) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
}

func (r *cappedResponse) Write(p []byte) (int, error) {
	r.WriteHeader(http.StatusOK)
	if r.overflow || r.body.Len()+len(p) > r.max {
		r.overflow = true
		return 0, errResponseTooLarge
	}
	return r.body.Write(p)
}
