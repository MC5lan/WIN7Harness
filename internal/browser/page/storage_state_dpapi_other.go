//go:build !windows

package page

import "fmt"

func storageStateDPAPISupported() bool { return false }

func sealStorageStateDPAPI([]byte) ([]byte, error) {
	return nil, fmt.Errorf("DPAPI 加密仅支持 Windows")
}

func openStorageStateDPAPI([]byte) ([]byte, error) {
	return nil, fmt.Errorf("DPAPI 解密仅支持 Windows")
}
