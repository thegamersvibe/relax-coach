//go:build windows

package upload

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func platformTokenCodec() tokenCodec {
	return tokenCodec{encrypted: true, seal: protectDeviceToken, open: unprotectDeviceToken}
}
func protectDeviceToken(data []byte) ([]byte, error)   { return cryptDeviceToken(data, true) }
func unprotectDeviceToken(data []byte) ([]byte, error) { return cryptDeviceToken(data, false) }
func cryptDeviceToken(data []byte, protect bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty protected token")
	}
	input := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var output windows.DataBlob
	var err error
	// No LOCAL_MACHINE flag: the credential belongs to this Windows user only.
	if protect {
		err = windows.CryptProtectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	} else {
		err = windows.CryptUnprotectData(&input, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &output)
	}
	if err != nil {
		return nil, errors.New("Windows credential protection failed")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	if output.Data == nil || output.Size == 0 || output.Size > uint32(limits.Response) {
		return nil, errors.New("invalid protected token")
	}
	return append([]byte(nil), unsafe.Slice(output.Data, int(output.Size))...), nil
}
