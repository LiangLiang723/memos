//go:build !windows && !linux && !darwin && !freebsd

package v1

func dataVolumeSpace(string) (uint64, uint64, bool) { return 0, 0, false }
