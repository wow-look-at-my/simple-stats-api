//go:build !linux

// Background is a Linux feature.

package priority

import "errors"

var errUnsupported = errors.New("thread priority is only set on linux")

// Background is a Linux feature.
func Background() error { return errUnsupported }

// Raise is a Linux feature.
func Raise(int) error { return errUnsupported }
