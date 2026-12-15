package apps

import "time"

var Build = build

// Scans returns how often the registry scanned the apps folder.
func (r *Registry) Scans() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.scans
}

// SetNow overrides the clock of the registry.
func (r *Registry) SetNow(now func() time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now
}
