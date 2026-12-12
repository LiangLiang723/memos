package v1

import "golang.org/x/sys/windows"

func dataVolumeSpace(path string) (uint64, uint64, bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, false
	}
	var available, capacity uint64
	if windows.GetDiskFreeSpaceEx(p, &available, &capacity, nil) != nil {
		return 0, 0, false
	}
	return available, capacity, true
}
