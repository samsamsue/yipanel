//go:build !linux

package api

func scheduleSelfRestart(_ string) (bool, error) {
	return false, nil
}
