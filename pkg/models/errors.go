package models

import "errors"

var (
	ErrConflict  = errors.New("identity or name already exists")
	ErrInput     = errors.New("invalid input")
	ErrAuth      = errors.New("invalid bearer credential")
	ErrForbidden = errors.New("insufficient permission")
	ErrMissing   = errors.New("resource not found")
	ErrLocked    = errors.New("active matching lease required or lease unavailable")
)

// Only these messages are written verbatim. Driver and OS errors may contain
// paths, bound values or other user-controlled text.
type ConfigError string

func (e ConfigError) Error() string { return string(e) }
