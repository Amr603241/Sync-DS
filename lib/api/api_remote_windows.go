// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package api

import (
	"errors"
	"math"
	"os/exec"
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetTickCount64       = kernel32.NewProc("GetTickCount64")
	procGetDiskFreeSpaceExW  = kernel32.NewProc("GetDiskFreeSpaceExW")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

func readSystemHardwareStats() (memTotalMB, memUsedMB, uptimeSec uint64, disks []DiskTelemetry) {
	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	if r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms))); r1 != 0 {
		memTotalMB = ms.TotalPhys / (1024 * 1024)
		usedBytes := ms.TotalPhys - ms.AvailPhys
		memUsedMB = usedBytes / (1024 * 1024)
	}
	if r1, _, _ := procGetTickCount64.Call(); r1 != 0 {
		uptimeSec = uint64(r1) / 1000
	}

	for _, drive := range []string{`C:\`, `D:\`, `E:\`} {
		ptr, err := syscall.UTF16PtrFromString(drive)
		if err != nil {
			continue
		}
		var freeBytes, totalBytes, totalFree uint64
		r1, _, _ := procGetDiskFreeSpaceExW.Call(
			uintptr(unsafe.Pointer(ptr)),
			uintptr(unsafe.Pointer(&freeBytes)),
			uintptr(unsafe.Pointer(&totalBytes)),
			uintptr(unsafe.Pointer(&totalFree)),
		)
		if r1 == 0 || totalBytes == 0 {
			continue
		}
		totalGB := math.Round((float64(totalBytes)/1e9)*10) / 10
		freeGB := math.Round((float64(freeBytes)/1e9)*10) / 10
		usedPct := int(((totalBytes - freeBytes) * 100) / totalBytes)
		disks = append(disks, DiskTelemetry{
			Mount:   drive,
			TotalGB: totalGB,
			FreeGB:  freeGB,
			UsedPct: usedPct,
		})
	}
	return memTotalMB, memUsedMB, uptimeSec, disks
}

func executeHostPowerCommand(cmd string) error {
	switch cmd {
	case "lock":
		return exec.Command("rundll32.exe", "user32.dll,LockWorkStation").Start()
	case "sleep":
		return exec.Command("rundll32.exe", "powrprof.dll,SetSuspendState", "0,1,0").Start()
	case "restart":
		return exec.Command("shutdown.exe", "/r", "/t", "5").Start()
	case "shutdown":
		return exec.Command("shutdown.exe", "/s", "/t", "5").Start()
	default:
		return errors.New("unsupported power command")
	}
}
