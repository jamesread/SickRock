package codemode

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// AdmissionLimits bound how often and how many scripts run.
type AdmissionLimits struct {
	PerUser           int           // scripts a user may start in each Window
	Window            time.Duration // period of PerUser
	ConcurrentPerUser int           // scripts a user may have running
	Concurrent        int           // scripts running for everyone, which bounds memory use
}

// DefaultAdmissionLimits are used by the MCP server.
var DefaultAdmissionLimits = AdmissionLimits{PerUser: 30, Window: time.Minute, ConcurrentPerUser: 2, Concurrent: 4}

// ErrBusy is returned when too many scripts are running.
var ErrBusy = errors.New("too many scripts are running; try again when one has finished")

// Admission decides whether a script may start. It counts by user, not by API key, so more keys do
// not give more scripts. Counts are kept in memory.
type Admission struct {
	started map[int][]time.Time
	running map[int]int
	now     func() time.Time
	limits  AdmissionLimits
	total   int
	mu      sync.Mutex
}

// NewAdmission returns an Admission with the given limits.
func NewAdmission(limits AdmissionLimits) *Admission {
	return &Admission{limits: limits, now: time.Now, started: map[int][]time.Time{}, running: map[int]int{}}
}

// Start admits a script of userID, or says why not. Call release once the script has ended.
func (a *Admission) Start(userID int) (release func(), err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.total >= a.limits.Concurrent || a.running[userID] >= a.limits.ConcurrentPerUser {
		return nil, ErrBusy
	}
	now := a.now()
	recent := after(a.started[userID], now.Add(-a.limits.Window))
	a.started[userID] = recent
	if len(recent) >= a.limits.PerUser {
		wait := recent[0].Add(a.limits.Window).Sub(now).Round(time.Second)
		return nil, fmt.Errorf("rate limit: at most %d scripts per %s; try again in %s", a.limits.PerUser, a.limits.Window, max(wait, time.Second))
	}
	a.started[userID] = append(recent, now)
	a.running[userID]++
	a.total++
	return sync.OnceFunc(func() { a.end(userID) }), nil
}

func (a *Admission) end(userID int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.total--
	if a.running[userID]--; a.running[userID] == 0 {
		delete(a.running, userID)
	}
}

// after returns the times later than cutoff; times are in order.
func after(times []time.Time, cutoff time.Time) []time.Time {
	for i, t := range times {
		if t.After(cutoff) {
			return times[i:]
		}
	}
	return nil
}
