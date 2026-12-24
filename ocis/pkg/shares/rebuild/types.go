package rebuild

import (
	"fmt"
	"time"
)

// Mode selects what the tool does with received.json.
type Mode string

const (
	// ModeReset clears a stuck received.json, then writes all user shares.
	// The node must be processing, or the download of the node must fail,
	// for example because the blob is missing.
	ModeReset Mode = "reset"
	// ModeMissing needs a healthy received.json. It writes only the user
	// shares that are not in the file. Use it to continue a stopped run.
	ModeMissing Mode = "missing"
)

// The exit codes of the command.
const (
	// ExitGuard tells that a guard failed. Nothing changed.
	ExitGuard = 2
	// ExitPlan tells that the plan failed. Nothing changed.
	ExitPlan = 3
	// ExitWrite tells that a write or the verification failed after the
	// reset. Run again in ModeMissing.
	ExitWrite = 4
	// ExitReset tells that the reset in ModeReset failed. The command wrote
	// no share. The node can still be stuck, so ModeMissing can refuse it.
	// Run again in ModeReset.
	ExitReset = 5
)

// Error is an error with the exit code for the command.
type Error struct {
	Code int
	Err  error
}

func (e *Error) Error() string { return e.Err.Error() }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

func fail(code int, format string, a ...any) *Error {
	return &Error{Code: code, Err: fmt.Errorf(format, a...)}
}

// Config holds the options of one run.
type Config struct {
	// UserID is the opaque ID of the user.
	UserID string
	Mode   Mode
	// DryRun builds and prints the plan. It does not write.
	DryRun bool
	// MinAge is the minimum age of a stuck node in ModeReset. It protects an
	// upload that is still running.
	MinAge time.Duration
	// AcceptGroupShares also accepts the group shares of the current groups
	// of the user. Without it, the plan only counts them. The run refuses
	// it when the auto-accept is off for the user.
	AcceptGroupShares bool
	// AutoAcceptDefault is the instance default of the auto-accept, the
	// value of FRONTEND_AUTO_ACCEPT_SHARES. The run uses it when the user
	// has no value for the setting `auto-accept-shares`.
	AutoAcceptDefault bool
	// Verbose prints a line for each space share file before the read.
	Verbose bool
}

// Result holds the counts of one run. It has no names.
type Result struct {
	Mode              Mode `json:"mode"`
	DryRun            bool `json:"dry_run"`
	AcceptGroupShares bool `json:"accept_group_shares"`
	// AutoAccept is the auto-accept setting of the user. When it is false,
	// the run writes the shares as pending.
	AutoAccept bool `json:"auto_accept"`
	Planned    int  `json:"planned"`
	// GroupShares is the number of group shares of the current groups of
	// the user that are not expired and not in received.json. With
	// AcceptGroupShares, Planned includes them.
	GroupShares int `json:"group_shares"`
	// Unreadable tells that received.json was not processing, but the file
	// is broken: the blob is missing, or the content does not decode.
	// ModeReset then resets the node.
	Unreadable bool `json:"unreadable"`
	Expired    int  `json:"expired"`
	Accepted   int  `json:"accepted"`
	Pending    int  `json:"pending"`
	Skipped    int  `json:"skipped"`
	Failed     int  `json:"failed"`
	// PendingNotFound has the IDs of the shares that the run wrote as
	// pending, because their resource is not found in an existing space.
	PendingNotFound []string `json:"pending_not_found,omitempty"`
	EtagBefore      string   `json:"etag_before"`
	EtagAfter       string   `json:"etag_after"`
}
