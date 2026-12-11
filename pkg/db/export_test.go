package db

import (
	"database/sql"
	"time"
)

// The external integration tests hold connections and control lease time.
func (s *Store) TestPool() *sql.DB                 { return s.pool }
func (s *Store) SetTestClock(now func() time.Time) { s.now = now }
