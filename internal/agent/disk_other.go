//go:build !linux

package agent

import "errors"

// RootDisk exists so the package builds on development machines.
func RootDisk() (total, used int64, err error) {
	return 0, 0, errors.New("the agent supports only Linux")
}
