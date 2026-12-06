// Copyright (C) 2026 The Syncthing Authors.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this file,
// You can obtain one at https://mozilla.org/MPL/2.0/.

//go:build windows

package tray

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	shell32              = windows.NewLazySystemDLL("shell32.dll")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procFreeConsole      = kernel32.NewProc("FreeConsole")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procPostMessageW     = user32.NewProc("PostMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procRegisterWinMsg   = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procDestroyMenu      = user32.NewProc("DestroyMenu")
	procAppendMenuW      = user32.NewProc("AppendMenuW")
	procTrackPopupMenuEx = user32.NewProc("TrackPopupMenuEx")
	procSetForegroundWin = user32.NewProc("SetForegroundWindow")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
)

const (
	wmNull           = 0x0000
	wsExToolWindow   = 0x00000080
	wmDestroy        = 0x0002
	wmCommand        = 0x0111
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205
	wmContextMenu    = 0x007B
	wmApp            = 0x8000
	wmTrayCallback   = wmApp + 1
	wmRefreshTray    = wmApp + 2
	wmShutdownTray   = wmApp + 3

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo    = 0x00000001
	niifWarning = 0x00000002

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfGrayed    = 0x00000001
	tpmRightBtn = 0x0002
	tpmBottom   = 0x0020

	cmdOpenDashboard = 1001
	cmdServiceStart  = 1002
	cmdServiceStop   = 1003
	cmdServiceRest   = 1004
	cmdServiceRepair = 1005
	cmdTogglePause   = 1006
	cmdCopyInvite    = 1007
	cmdCheckUpdates  = 1008
	cmdExit          = 1009
)

type point struct {
	X, Y int32
}

type msg struct {
	HWnd    windows.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     windows.Handle
	HIcon         windows.Handle
	HCursor       windows.Handle
	HbrBackground windows.Handle
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       windows.Handle
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             windows.Handle
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            windows.Handle
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     windows.Handle
}

type trayRuntime struct {
	ctx        context.Context
	cancel     context.CancelFunc
	client     *Client
	opts       Options
	hwnd       windows.Handle
	taskbarMsg uint32
	icons      map[IconState]windows.Handle

	mu            sync.Mutex
	snap          Snapshot
	prevNotified  Snapshot
	hasFirstPoll  bool
	pendingNotice *NotificationEvent
}

var (
	activeTrayMu sync.Mutex
	activeTray   *trayRuntime
)

func runPlatformTray(ctx context.Context, opts Options) error {
	// Detach from any inherited console host so only the system tray icon exists.
	_, _, _ = procFreeConsole.Call()

	mutex, err := acquireTrayMutex()
	if err != nil {
		return err
	}
	defer windows.CloseHandle(mutex)

	baseURL, apiKey := ResolveConnectionConfig(opts)
	client := NewClient(baseURL, apiKey)

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	rt := &trayRuntime{
		ctx:    runCtx,
		cancel: cancel,
		client: client,
		opts:   opts,
		icons:  make(map[IconState]windows.Handle, 5),
	}

	for _, st := range []IconState{StateIdle, StateSyncing, StatePaused, StateConflictError, StateUpdateAvailable} {
		hIcon, iconErr := createStateHICON(st)
		if iconErr != nil {
			rt.destroyIcons()
			return iconErr
		}
		rt.icons[st] = hIcon
	}
	defer rt.destroyIcons()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	activeTrayMu.Lock()
	activeTray = rt
	activeTrayMu.Unlock()
	defer func() {
		activeTrayMu.Lock()
		activeTray = nil
		activeTrayMu.Unlock()
	}()

	hwnd, err := rt.createWindow()
	if err != nil {
		return err
	}
	rt.hwnd = hwnd

	tbStr, _ := windows.UTF16PtrFromString("TaskbarCreated")
	tbMsg, _, _ := procRegisterWinMsg.Call(uintptr(unsafe.Pointer(tbStr)))
	rt.taskbarMsg = uint32(tbMsg)

	rt.snap = client.FetchSnapshot(runCtx)
	rt.hasFirstPoll = true
	rt.prevNotified = rt.snap
	rt.addOrModifyIcon(nimAdd, nil)
	defer rt.deleteIcon()

	// Cancel tray loop cleanly when external ctx expires
	go func() {
		<-runCtx.Done()
		_, _, _ = procPostMessageW.Call(uintptr(rt.hwnd), wmShutdownTray, 0, 0)
	}()

	// Poll status cleanly every 3 seconds
	go rt.pollLoop()

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

func acquireTrayMutex() (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(`Local\SyncDSTraySingleton`)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateMutex(nil, false, name)
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return 0, ErrTrayAlreadyRunning
	}
	if err != nil {
		return 0, fmt.Errorf("create tray singleton mutex: %w", err)
	}
	return h, nil
}

func (rt *trayRuntime) destroyIcons() {
	for _, h := range rt.icons {
		destroyHICON(h)
	}
}

func (rt *trayRuntime) createWindow() (windows.Handle, error) {
	hInst, _, _ := procGetModuleHandleW.Call(0)
	clsName, _ := windows.UTF16PtrFromString("SyncDSTrayWindowClass")
	wndName, _ := windows.UTF16PtrFromString("Sync DS Tray")

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   windows.NewCallback(trayWndProc),
		HInstance:     windows.Handle(hInst),
		LpszClassName: clsName,
	}
	atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 && !errors.Is(err, windows.ERROR_CLASS_ALREADY_EXISTS) {
		return 0, fmt.Errorf("RegisterClassExW: %w", err)
	}

	hwnd, _, err := procCreateWindowExW.Call(
		wsExToolWindow,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(wndName)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return 0, fmt.Errorf("CreateWindowExW: %w", err)
	}
	return windows.Handle(hwnd), nil
}

func trayWndProc(hwnd windows.Handle, uMsg uint32, wParam, lParam uintptr) uintptr {
	activeTrayMu.Lock()
	rt := activeTray
	activeTrayMu.Unlock()

	if rt != nil && rt.taskbarMsg != 0 && uMsg == rt.taskbarMsg {
		rt.addOrModifyIcon(nimAdd, nil)
		return 0
	}

	switch uMsg {
	case wmTrayCallback:
		switch uint32(lParam) {
		case wmRButtonUp, wmContextMenu:
			if rt != nil {
				rt.showContextMenu()
			}
		case wmLButtonDblClk:
			if rt != nil {
				rt.openDashboard()
			}
		}
		return 0
	case wmRefreshTray:
		if rt != nil {
			rt.mu.Lock()
			notice := rt.pendingNotice
			rt.pendingNotice = nil
			rt.mu.Unlock()
			rt.addOrModifyIcon(nimModify, notice)
		}
		return 0
	case wmShutdownTray:
		_, _, _ = procDestroyWindow.Call(uintptr(hwnd))
		return 0
	case wmCommand:
		if rt != nil {
			rt.handleCommand(uint32(wParam & 0xffff))
		}
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(uMsg), wParam, lParam)
	return r
}

func (rt *trayRuntime) pollLoop() {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-rt.ctx.Done():
			return
		case <-ticker.C:
			rt.refreshNow()
		}
	}
}

func (rt *trayRuntime) refreshNow() {
	curr := rt.client.FetchSnapshot(rt.ctx)
	rt.mu.Lock()
	prev := rt.snap
	loc := rt.currentLocaleLocked(curr)
	var notice *NotificationEvent
	if rt.hasFirstPoll {
		notice = DetectNotification(rt.prevNotified, curr, loc)
		if notice != nil {
			rt.prevNotified = curr
		} else if prev.SyncingFolders == 0 && curr.SyncingFolders > 0 {
			rt.prevNotified = curr
		} else if curr.ConflictCount < rt.prevNotified.ConflictCount {
			rt.prevNotified.ConflictCount = curr.ConflictCount
		}
	}
	rt.snap = curr
	if notice != nil {
		rt.pendingNotice = notice
	}
	rt.mu.Unlock()

	if rt.hwnd != 0 {
		_, _, _ = procPostMessageW.Call(uintptr(rt.hwnd), wmRefreshTray, 0, 0)
	}
}

func (rt *trayRuntime) currentLocaleLocked(s Snapshot) Strings {
	lang := rt.opts.Lang
	if lang == "" {
		lang = s.Lang
	}
	if lang == "" {
		lang = "ar"
	}
	return GetStrings(lang)
}

func (rt *trayRuntime) addOrModifyIcon(action uint32, notice *NotificationEvent) {
	rt.mu.Lock()
	s := rt.snap
	loc := rt.currentLocaleLocked(s)
	rt.mu.Unlock()

	state := ComputeIconState(s)
	hIcon := rt.icons[state]
	if hIcon == 0 {
		hIcon = rt.icons[StateIdle]
	}

	nid := notifyIconDataW{
		CbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		HWnd:             rt.hwnd,
		UID:              1,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: wmTrayCallback,
		HIcon:            hIcon,
	}
	copyUTF16Fixed(nid.SzTip[:], BuildTooltip(s, loc))

	if notice != nil {
		nid.UFlags |= nifInfo
		copyUTF16Fixed(nid.SzInfoTitle[:], notice.Title)
		copyUTF16Fixed(nid.SzInfo[:], notice.Body)
		if notice.IsWarning {
			nid.DwInfoFlags = niifWarning
		} else {
			nid.DwInfoFlags = niifInfo
		}
	}
	_, _, _ = procShellNotifyIconW.Call(uintptr(action), uintptr(unsafe.Pointer(&nid)))
}

func (rt *trayRuntime) deleteIcon() {
	nid := notifyIconDataW{
		CbSize: uint32(unsafe.Sizeof(notifyIconDataW{})),
		HWnd:   rt.hwnd,
		UID:    1,
	}
	_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

func (rt *trayRuntime) showNotification(title, body string, isWarning bool) {
	rt.addOrModifyIcon(nimModify, &NotificationEvent{Title: title, Body: body, IsWarning: isWarning})
}

func (rt *trayRuntime) showContextMenu() {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	rt.mu.Lock()
	s := rt.snap
	loc := rt.currentLocaleLocked(s)
	rt.mu.Unlock()

	stateLabel := loc.StateSynced
	switch ComputeIconState(s) {
	case StateSyncing:
		stateLabel = fmt.Sprintf("%s (%.0f%%)", loc.StateSyncing, s.CompletionPct)
	case StatePaused:
		if !s.APIReachable {
			stateLabel = loc.StateStopped
		} else {
			stateLabel = loc.StatePaused
		}
	case StateConflictError:
		stateLabel = fmt.Sprintf("%s (%d)", loc.StateConflicts, s.ConflictCount+s.FolderErrors)
	case StateUpdateAvailable:
		stateLabel = fmt.Sprintf("%s (%s)", loc.StateUpdate, s.LatestVersion)
	}
	header := fmt.Sprintf(loc.StatusHeaderFmt, stateLabel, s.ConnectedDevices, s.TotalDevices, FormatRate(s.InRateBps), FormatRate(s.OutRateBps))

	appendMenuItem(hMenu, mfString, cmdOpenDashboard, loc.OpenDashboard)
	appendMenuItem(hMenu, mfString|mfGrayed, 0, header)
	appendMenuItem(hMenu, mfSeparator, 0, "")

	if s.ServiceInstalled {
		if s.ServiceRunning {
			appendMenuItem(hMenu, mfString, cmdServiceStop, loc.ServiceStop)
			appendMenuItem(hMenu, mfString, cmdServiceRest, loc.ServiceRestart)
		} else {
			appendMenuItem(hMenu, mfString, cmdServiceStart, loc.ServiceStart)
			appendMenuItem(hMenu, mfString, cmdServiceRepair, loc.ServiceRepair)
		}
	} else {
		appendMenuItem(hMenu, mfString, cmdServiceRepair, loc.ServiceInstall)
	}

	if s.APIReachable {
		if s.PausedAll {
			appendMenuItem(hMenu, mfString, cmdTogglePause, loc.ResumeAll)
		} else {
			appendMenuItem(hMenu, mfString, cmdTogglePause, loc.PauseAll)
		}
		appendMenuItem(hMenu, mfString, cmdCopyInvite, loc.CopyInvite)
		appendMenuItem(hMenu, mfString, cmdCheckUpdates, loc.CheckUpdates)
	}

	appendMenuItem(hMenu, mfSeparator, 0, "")
	appendMenuItem(hMenu, mfString, cmdExit, loc.ExitTray)

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWin.Call(uintptr(rt.hwnd))
	_, _, _ = procTrackPopupMenuEx.Call(hMenu, tpmRightBtn|tpmBottom, uintptr(pt.X), uintptr(pt.Y), uintptr(rt.hwnd), 0)
	_, _, _ = procPostMessageW.Call(uintptr(rt.hwnd), wmNull, 0, 0)
}

func appendMenuItem(hMenu uintptr, flags uint32, id uintptr, label string) {
	var textPtr *uint16
	if flags&mfSeparator == 0 {
		textPtr, _ = windows.UTF16PtrFromString(label)
	}
	_, _, _ = procAppendMenuW.Call(hMenu, uintptr(flags), id, uintptr(unsafe.Pointer(textPtr)))
}

func (rt *trayRuntime) openDashboard() {
	verb, _ := windows.UTF16PtrFromString("open")
	urlPtr, _ := windows.UTF16PtrFromString(rt.client.BaseURL)
	_ = windows.ShellExecute(0, verb, urlPtr, nil, nil, windows.SW_SHOWNORMAL)
}

func (rt *trayRuntime) handleCommand(id uint32) {
	switch id {
	case cmdOpenDashboard:
		rt.openDashboard()
	case cmdExit:
		rt.cancel()
		_, _, _ = procDestroyWindow.Call(uintptr(rt.hwnd))
	case cmdServiceStart:
		rt.runAsyncAction(func(ctx context.Context, loc Strings) {
			if err := rt.client.ControlService(ctx, "start"); err != nil {
				rt.showNotification(loc.NotifErrorTitle, err.Error(), true)
				return
			}
			rt.refreshNow()
		})
	case cmdServiceStop:
		rt.runAsyncAction(func(ctx context.Context, loc Strings) {
			if err := rt.client.ControlService(ctx, "stop"); err != nil {
				rt.showNotification(loc.NotifErrorTitle, err.Error(), true)
				return
			}
			rt.refreshNow()
		})
	case cmdServiceRest:
		rt.runAsyncAction(func(ctx context.Context, loc Strings) {
			if err := rt.client.ControlService(ctx, "restart"); err != nil {
				rt.showNotification(loc.NotifErrorTitle, err.Error(), true)
				return
			}
			rt.refreshNow()
		})
	case cmdServiceRepair:
		rt.runAsyncAction(func(ctx context.Context, loc Strings) {
			if err := rt.client.ControlService(ctx, "repair"); err != nil {
				rt.showNotification(loc.NotifErrorTitle, err.Error(), true)
				return
			}
			rt.refreshNow()
		})
	case cmdTogglePause:
		rt.mu.Lock()
		nextPause := !rt.snap.PausedAll
		rt.mu.Unlock()
		rt.runAsyncAction(func(ctx context.Context, loc Strings) {
			if err := rt.client.TogglePauseAll(ctx, nextPause); err != nil {
				rt.showNotification(loc.NotifErrorTitle, err.Error(), true)
				return
			}
			rt.refreshNow()
		})
	case cmdCopyInvite:
		rt.runAsyncAction(func(ctx context.Context, loc Strings) {
			tok, err := rt.client.CreateInviteToken(ctx)
			if err != nil {
				rt.showNotification(loc.NotifErrorTitle, err.Error(), true)
				return
			}
			if err := CopyTextToClipboard(tok); err != nil {
				rt.showNotification(loc.NotifErrorTitle, err.Error(), true)
				return
			}
			rt.showNotification(loc.NotifInviteTitle, loc.NotifInviteCopied, false)
		})
	case cmdCheckUpdates:
		rt.runAsyncAction(func(ctx context.Context, loc Strings) {
			snap, err := rt.client.CheckUpdates(ctx)
			if err != nil {
				rt.showNotification(loc.NotifErrorTitle, err.Error(), true)
				return
			}
			if snap.NewerAvailable && snap.LatestVersion != "" {
				rt.showNotification(loc.NotifUpdateTitle, fmt.Sprintf(loc.NotifUpdateBody, snap.LatestVersion), false)
			} else {
				rt.showNotification("Sync DS", loc.NotifNoUpdates, false)
			}
			rt.refreshNow()
		})
	}
}

func (rt *trayRuntime) runAsyncAction(fn func(ctx context.Context, loc Strings)) {
	rt.mu.Lock()
	loc := rt.currentLocaleLocked(rt.snap)
	rt.mu.Unlock()

	go func() {
		actCtx, cancel := context.WithTimeout(rt.ctx, 45*time.Second)
		defer cancel()
		fn(actCtx, loc)
	}()
}

func copyUTF16Fixed(dst []uint16, src string) {
	if len(dst) == 0 {
		return
	}
	u16 := utf16.Encode([]rune(src))
	if len(u16) >= len(dst) {
		u16 = u16[:len(dst)-1]
	}
	copy(dst, u16)
	dst[len(u16)] = 0
}
