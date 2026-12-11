package db

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"

	"github.com/ncruces/go-sqlite3"
)

func FailureDescription(err error) string {
	var dbErr *sqlite3.Error
	if errors.As(err, &dbErr) {
		return fmt.Sprintf("database error %d", dbErr.ExtendedCode())
	}
	return fmt.Sprintf("operation failed (%T)", err)
}

func IsUnavailable(err error) bool {
	return errors.Is(err, sqlite3.BUSY) || errors.Is(err, sqlite3.LOCKED) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, context.DeadlineExceeded)
}
