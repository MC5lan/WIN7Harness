//go:build windows

// Package sandbox 给子进程设置可选的受限令牌。Win7 没有 AppContainer，
// 这里用 CreateRestrictedToken + Low IL 做进程级降权，供 tools / lsp / mcp 共用。
package sandbox

import (
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"
)

const (
	tokenAssignPrimary = 0x0001
	tokenDuplicate     = 0x0002
	tokenQuery         = 0x0008
	tokenAdjustDefault = 0x0080

	disableMaxPrivilege = 0x0001
	tokenIntegrityLevel = 25 // TOKEN_INFORMATION_CLASS.TokenIntegrityLevel
	seGroupIntegrity    = 0x20
)

var (
	advapi32Sandbox           = syscall.NewLazyDLL("advapi32.dll")
	procCreateRestrictedToken = advapi32Sandbox.NewProc("CreateRestrictedToken")
	procSetTokenInformation   = advapi32Sandbox.NewProc("SetTokenInformation")
	procConvertStringSidToSid = advapi32Sandbox.NewProc("ConvertStringSidToSidW")
	procLocalFree             = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

type tokenMandatoryLabel struct {
	Label syscall.SIDAndAttributes
}

// Normalize 把 off / restricted / low 之外的输入归一成空（不改变子进程）。
func Normalize(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "restricted":
		return "restricted"
	case "low":
		return "low"
	default:
		return ""
	}
}

// Apply 给 cmd 设置受限令牌，返回的 cleanup 必须在 Start 之后调用。
func Apply(cmd *exec.Cmd, mode string) (func(), error) {
	mode = Normalize(mode)
	if cmd == nil || mode == "" {
		return nil, nil
	}
	proc, err := syscall.GetCurrentProcess()
	if err != nil {
		return nil, err
	}
	var base syscall.Token
	if err := syscall.OpenProcessToken(proc, tokenAssignPrimary|tokenDuplicate|tokenQuery|tokenAdjustDefault, &base); err != nil {
		return nil, fmt.Errorf("OpenProcessToken: %w", err)
	}
	defer syscall.CloseHandle(syscall.Handle(base))

	var restricted syscall.Token
	r1, _, e1 := procCreateRestrictedToken.Call(
		uintptr(base),
		disableMaxPrivilege,
		0, 0, // SIDs to disable
		0, 0, // privileges to delete
		0, 0, // SIDs to restrict
		uintptr(unsafe.Pointer(&restricted)),
	)
	if r1 == 0 {
		return nil, fmt.Errorf("CreateRestrictedToken: %v", e1)
	}
	cleanup := func() {
		if restricted != 0 {
			_ = syscall.CloseHandle(syscall.Handle(restricted))
		}
	}

	if mode == "low" {
		sidText, _ := syscall.UTF16PtrFromString("S-1-16-4096")
		var sid *syscall.SID
		r2, _, e2 := procConvertStringSidToSid.Call(
			uintptr(unsafe.Pointer(sidText)),
			uintptr(unsafe.Pointer(&sid)),
		)
		if r2 == 0 {
			cleanup()
			return nil, fmt.Errorf("ConvertStringSidToSid(S-1-16-4096): %v", e2)
		}
		defer procLocalFree.Call(uintptr(unsafe.Pointer(sid)))

		label := tokenMandatoryLabel{Label: syscall.SIDAndAttributes{
			Sid: sid, Attributes: seGroupIntegrity,
		}}
		r3, _, e3 := procSetTokenInformation.Call(
			uintptr(restricted),
			tokenIntegrityLevel,
			uintptr(unsafe.Pointer(&label)),
			unsafe.Sizeof(label),
		)
		if r3 == 0 {
			cleanup()
			return nil, fmt.Errorf("SetTokenInformation(TokenIntegrityLevel): %v", e3)
		}
	}

	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Token = restricted
	return cleanup, nil
}
