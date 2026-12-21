package edge

import (
	"unsafe"

	"github.com/jchv/go-webview2/internal/w32"
	"golang.org/x/sys/windows"
)

// ICoreWebView2NavigationStartingEventArgs vtable order matches WebView2.h (1.0.1518.46):
// get_Uri, get_IsUserInitiated, get_IsRedirected, get_RequestHeaders, get_Cancel, put_Cancel, get_NavigationId.
type _ICoreWebView2NavigationStartingEventArgsVtbl struct {
	_IUnknownVtbl
	GetUri             ComProc
	GetIsUserInitiated ComProc
	GetIsRedirected    ComProc
	GetRequestHeaders  ComProc
	GetCancel          ComProc
	PutCancel          ComProc
	GetNavigationId    ComProc
}

type ICoreWebView2NavigationStartingEventArgs struct {
	vtbl *_ICoreWebView2NavigationStartingEventArgsVtbl
}

func (i *ICoreWebView2NavigationStartingEventArgs) AddRef() uintptr {
	r, _, _ := i.vtbl.AddRef.Call()
	return r
}

// GetUri returns the navigation target URI. The COM-allocated string is freed before returning.
func (i *ICoreWebView2NavigationStartingEventArgs) GetUri() (string, error) {
	var uri *uint16
	_, _, err := i.vtbl.GetUri.Call(
		uintptr(unsafe.Pointer(i)),
		uintptr(unsafe.Pointer(&uri)),
	)
	if err != nil {
		return "", err
	}
	if uri == nil {
		return "", nil
	}
	s := w32.Utf16PtrToString(uri)
	windows.CoTaskMemFree(unsafe.Pointer(uri))
	return s, nil
}

// PutCancel sets Cancel; true cancels the navigation and keeps the current document.
func (i *ICoreWebView2NavigationStartingEventArgs) PutCancel(cancel bool) error {
	var v uintptr
	if cancel {
		v = 1
	}
	_, _, err := i.vtbl.PutCancel.Call(uintptr(unsafe.Pointer(i)), v)
	return err
}
