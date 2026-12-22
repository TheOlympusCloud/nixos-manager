//go:build !linux

package core

import (
	"errors"
	"io/fs"
	"time"
)

// fileID is only known on Linux; elsewhere the working tree is never cached.
func fileID(fs.FileInfo) (time.Time, uint64, bool) { return time.Time{}, 0, false }

// diskFree is only known on Linux; elsewhere nothing is refused for lack of space.
func diskFree(string) (uint64, uint64, error) { return 0, 0, errors.ErrUnsupported }
