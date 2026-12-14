// Package schoolinfo holds the school role/home school data the identity backend collects while
// it searches for users, and the Collector that carries it on the request context between the
// backend and the graph service handler.
//
// It lives in its own leaf package, instead of directly in package identity or package svc, so
// that the graph service and the identity backend can share one type without either importing
// the other, and so the mockery-generated identity.Backend mock (package identity/mocks) can
// depend on it without importing package identity, which package identity's own test files also
// import and would otherwise create an import cycle.
package schoolinfo

import (
	"context"
	"sync"
)

// SchoolInfo holds a user's raw school-role directory attribute values together with their
// resolved home school.
type SchoolInfo struct {
	// UserClass holds the raw school-role attribute values for the user.
	UserClass []string
	// HomeSchool holds the resolved instance name of the user's home school, or the empty string
	// if it could not be determined.
	HomeSchool string
}

// Collector gathers SchoolInfo per user ID for a single request. The identity backend puts
// entries into it while it searches for users; the graph service handler reads them back once
// the search is done, instead of issuing a separate lookup. It is safe for concurrent use and
// safe to call Put more than once for the same user ID: each field of SchoolInfo (UserClass,
// HomeSchool) is merged independently, keeping any non-empty value already recorded instead of
// replacing it with an empty one. This way, a backend that is called more than once while
// handling a request (for example the $filter evaluator, which can call the backend several
// times) does not need to coordinate with its earlier calls, and a call that only has a partial
// SchoolInfo (for example an entry fetched without the role attribute) cannot erase what an
// earlier, more complete call already recorded.
type Collector struct {
	mu             sync.Mutex
	info           map[string]SchoolInfo
	withHomeSchool bool
}

// NewCollector returns an empty Collector. Set withHomeSchool to true when the request shows the
// home school. The identity backend resolves the home school only in this case.
func NewCollector(withHomeSchool bool) *Collector {
	return &Collector{info: make(map[string]SchoolInfo), withHomeSchool: withHomeSchool}
}

// WithHomeSchool reports whether the request shows the home school.
func (c *Collector) WithHomeSchool() bool {
	return c.withHomeSchool
}

// Put merges info into the value recorded for the given user ID: a field that already holds a
// non-empty value is only replaced by a non-empty value from info; an empty field takes info's
// value, filled or not. It does nothing if id is empty.
func (c *Collector) Put(id string, info SchoolInfo) {
	if id == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	existing := c.info[id]
	if len(info.UserClass) > 0 {
		existing.UserClass = info.UserClass
	}
	if info.HomeSchool != "" {
		existing.HomeSchool = info.HomeSchool
	}
	c.info[id] = existing
}

// Get returns the info recorded for the given user ID, and whether any was recorded.
func (c *Collector) Get(id string) (SchoolInfo, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	info, ok := c.info[id]
	return info, ok
}

type contextKey struct{}

// NewContext returns a copy of ctx carrying a new, empty Collector. The graph service handler
// calls this before it asks the identity backend for users, but only when the request will show
// a school-role or home-school attribute, so a search that never asks for them pays no extra
// cost and the identity backend's attribute list stays unchanged.
//
// Set withHomeSchool to true when the request shows the home school.
func NewContext(ctx context.Context, withHomeSchool bool) context.Context {
	return context.WithValue(ctx, contextKey{}, NewCollector(withHomeSchool))
}

// FromContext returns the Collector carried on ctx, and whether one was found. The identity
// backend uses this to decide whether to request the school-role attribute and record what it
// finds; the graph service handler uses it to read the results back.
func FromContext(ctx context.Context) (*Collector, bool) {
	c, ok := ctx.Value(contextKey{}).(*Collector)
	return c, ok
}
