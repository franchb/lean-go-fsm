//go:build cgo

package workflow

import (
	"errors"
	"github.com/mattn/go-sqlite3"
)

func busy(err error) bool {
	var e sqlite3.Error
	return errors.As(err, &e) && (e.Code == sqlite3.ErrBusy || e.Code == sqlite3.ErrLocked)
}
