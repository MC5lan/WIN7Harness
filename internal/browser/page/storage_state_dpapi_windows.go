//go:build windows

package page

import (
	"encoding/base64"
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

const storageStateDPAPICryptoFlag = 0x1

var (
	storageStateCrypt32            = syscall.NewLazyDLL("crypt32.dll")
	storageStateCryptProtectData   = storageStateCrypt32.NewProc("CryptProtectData")
	storageStateCryptUnprotectData = storageStateCrypt32.NewProc("CryptUnprotectData")
	storageStateLocalFree          = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
)

type storageStateDPAPIBlob struct {
	CbData uint32
	PbData *byte
}

func storageStateDPAPISupported() bool { return true }

func sealStorageStateDPAPI(plain []byte) ([]byte, error) {
	if len(plain) == 0 {
		return nil, fmt.Errorf("storageState 明文为空")
	}
	if err := storageStateCryptProtectData.Find(); err != nil {
		return nil, fmt.Errorf("当前系统没有 DPAPI：%v", err)
	}
	inBlob := storageStateDPAPIBlob{CbData: uint32(len(plain)), PbData: &plain[0]}
	var out storageStateDPAPIBlob
	r, _, err := storageStateCryptProtectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0,
		storageStateDPAPICryptoFlag,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, fmt.Errorf("DPAPI 加密失败：%v", err)
	}
	defer storageStateLocalFree.Call(uintptr(unsafe.Pointer(out.PbData)))
	blob := unsafe.Slice(out.PbData, out.CbData)
	return []byte(storageStateDPAPIPrefix + base64.StdEncoding.EncodeToString(blob)), nil
}

func openStorageStateDPAPI(data []byte) ([]byte, error) {
	text := strings.TrimSpace(string(data))
	if !strings.HasPrefix(text, storageStateDPAPIPrefix) {
		return nil, fmt.Errorf("缺少 DPAPI 密文前缀")
	}
	if err := storageStateCryptUnprotectData.Find(); err != nil {
		return nil, fmt.Errorf("当前系统没有 DPAPI：%v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(text, storageStateDPAPIPrefix))
	if err != nil || len(raw) == 0 {
		return nil, fmt.Errorf("DPAPI 密文不是合法 base64")
	}
	inBlob := storageStateDPAPIBlob{CbData: uint32(len(raw)), PbData: &raw[0]}
	var out storageStateDPAPIBlob
	r, _, derr := storageStateCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0,
		storageStateDPAPICryptoFlag,
		uintptr(unsafe.Pointer(&out)),
	)
	if r == 0 {
		return nil, fmt.Errorf("DPAPI 解密失败（文件可能来自其他 Windows 用户/机器）：%v", derr)
	}
	defer storageStateLocalFree.Call(uintptr(unsafe.Pointer(out.PbData)))
	return append([]byte(nil), unsafe.Slice(out.PbData, out.CbData)...), nil
}
