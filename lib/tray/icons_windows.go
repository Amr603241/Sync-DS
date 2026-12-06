// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package tray

import (
	"encoding/binary"
	"fmt"
	"math"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32Icon                 = windows.NewLazySystemDLL("user32.dll")
	procCreateIconFromResource = user32Icon.NewProc("CreateIconFromResourceEx")
	procDestroyIcon            = user32Icon.NewProc("DestroyIcon")
)

type rgbaColor struct {
	R, G, B, A uint8
}

func paletteForState(state IconState) (ring rgbaColor, badge *rgbaColor) {
	switch state {
	case StateSyncing:
		return rgbaColor{2, 132, 199, 255}, &rgbaColor{56, 189, 248, 255}
	case StatePaused:
		return rgbaColor{100, 116, 139, 255}, &rgbaColor{217, 119, 6, 255}
	case StateConflictError:
		return rgbaColor{13, 148, 136, 255}, &rgbaColor{220, 38, 38, 255}
	case StateUpdateAvailable:
		return rgbaColor{13, 148, 136, 255}, &rgbaColor{124, 58, 237, 255}
	default: // StateIdle
		return rgbaColor{13, 148, 136, 255}, nil
	}
}

// buildStatusIconDIB renders a crisp 32x32 32-bit ARGB ICONIMAGE DIB in pure Go.
func buildStatusIconDIB(state IconState) []byte {
	const size = 32
	ringColor, badgeColor := paletteForState(state)

	// BITMAPINFOHEADER (40) + XOR pixels (32*32*4) + 1bpp AND mask (32*4)
	const headerSize = 40
	const xorSize = size * size * 4
	const andSize = size * (size / 8)
	buf := make([]byte, headerSize+xorSize+andSize)

	binary.LittleEndian.PutUint32(buf[0:4], headerSize)
	binary.LittleEndian.PutUint32(buf[4:8], size)
	binary.LittleEndian.PutUint32(buf[8:12], size*2) // XOR + AND height
	binary.LittleEndian.PutUint16(buf[12:14], 1)     // planes
	binary.LittleEndian.PutUint16(buf[14:16], 32)    // bpp
	binary.LittleEndian.PutUint32(buf[16:20], 0)     // BI_RGB
	binary.LittleEndian.PutUint32(buf[20:24], xorSize)

	const cx, cy = 15.5, 15.5
	white := rgbaColor{248, 250, 252, 255}

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx := float64(x) - cx
			dy := float64(y) - cy
			dist := math.Hypot(dx, dy)

			px := rgbaColor{}
			if dist <= 13.8 {
				px = ringColor
			} else if dist <= 14.8 {
				alpha := uint8(math.Max(0, math.Min(255, (14.8-dist)*255)))
				px = rgbaColor{ringColor.R, ringColor.G, ringColor.B, alpha}
			}

			// Draw stylized Sync DS dual nodes + connecting arc inside the emblem
			if dist >= 6.8 && dist <= 9.2 && (dx*dx+dy*dy > 0) {
				if (dy < -1.5 && dx > -7.5 && dx < 7.5) || (dy > 1.5 && dx > -7.5 && dx < 7.5) {
					px = white
				}
			}
			// Central Sync DS node dots (3 connected triangle vertices)
			for _, pt := range [][2]float64{{15.5, 9.5}, {10.5, 20.5}, {20.5, 20.5}} {
				if math.Hypot(float64(x)-pt[0], float64(y)-pt[1]) <= 2.3 {
					px = white
				}
			}

			// Optional top-right status badge (conflict / update / paused / syncing)
			if badgeColor != nil {
				bd := math.Hypot(float64(x)-24.5, float64(y)-7.5)
				if bd <= 4.3 {
					px = *badgeColor
				} else if bd <= 5.5 {
					px = rgbaColor{255, 255, 255, 255}
				}
			}

			// DIB rows are bottom-up, pixels are BGRA
			row := (size - 1 - y) * size * 4
			off := headerSize + row + x*4
			buf[off] = px.B
			buf[off+1] = px.G
			buf[off+2] = px.R
			buf[off+3] = px.A

			if px.A == 0 {
				andRow := (size - 1 - y) * (size / 8)
				buf[headerSize+xorSize+andRow+x/8] |= 1 << uint(7-(x%8))
			}
		}
	}
	return buf
}

func createStateHICON(state IconState) (windows.Handle, error) {
	dib := buildStatusIconDIB(state)
	r1, _, err := procCreateIconFromResource.Call(
		uintptr(unsafe.Pointer(&dib[0])),
		uintptr(len(dib)),
		1, // TRUE = icon
		0x00030000,
		32,
		32,
		0,
	)
	if r1 == 0 {
		return 0, fmt.Errorf("CreateIconFromResourceEx(%s): %w", state, err)
	}
	return windows.Handle(r1), nil
}

func destroyHICON(h windows.Handle) {
	if h != 0 {
		_, _, _ = procDestroyIcon.Call(uintptr(h))
	}
}
