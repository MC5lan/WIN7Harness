package edge

import (
	"unsafe"

	"github.com/jchv/go-webview2/internal/w32"
	"golang.org/x/sys/windows"
)

// ICoreWebView2NewWindowRequestedEventArgs vtable order matches WebView2.h (1.0.1518.46):
// get_Uri, put_NewWindow, get_NewWindow, put_Handled, get_Handled, get_IsUserInitiated,
// GetDeferral, get_WindowFeatures.
type _ICoreWebView2NewWindowRequestedEventArgsVtbl struct {
	_IUnknownVtbl
	GetUri             ComProc
	PutNewWindow       ComProc
	GetNewWindow       ComProc
	PutHandled         ComProc
	GetHandled         ComProc
	GetIsUserInitiated ComProc
	GetDeferral        ComProc
	GetWindowFeatures  ComProc
}

type ICoreWebView2NewWindowRequestedEventArgs struct {
	vtbl *_ICoreWebView2NewWindowRequestedEventArgsVtbl
}

func (i *ICoreWebView2NewWindowRequestedEventArgs) AddRef() uintptr {
	r, _, _ := i.vtbl.AddRef.Call()
	return r
}

// GetUri returns the target URI of the requested new window.
func (i *ICoreWebView2NewWindowRequestedEventArgs) GetUri() (string, error) {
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

// PutHandled sets Handled; true prevents WebView2 from opening or creating a new window.
func (i *ICoreWebView2NewWindowRequestedEventArgs) PutHandled(handled bool) error {
	var v uintptr
	if handled {
		v = 1
	}
	_, _, err := i.vtbl.PutHandled.Call(uintptr(unsafe.Pointer(i)), v)
	return err
}
