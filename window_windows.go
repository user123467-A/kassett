package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	webview "github.com/jchv/go-webview2"
)

var (
	user32       = syscall.NewLazyDLL("user32.dll")
	messageBox   = user32.NewProc("MessageBoxW")
	findWindow   = user32.NewProc("FindWindowW")
	showWindow   = user32.NewProc("ShowWindow")
	isIconic     = user32.NewProc("IsIconic")
	toForeground = user32.NewProc("SetForegroundWindow")
)

const title = "Kassett"

func utf16(s string) uintptr {
	p, _ := syscall.UTF16PtrFromString(s)
	return uintptr(unsafe.Pointer(p))
}

func box(text string) { messageBox.Call(0, utf16(text), utf16(title), 0x40) }

func fatal(text string) {
	box(text)
	os.Exit(1)
}

func focusExisting() {
	h, _, _ := findWindow.Call(0, utf16(title))
	if h == 0 {
		return
	}
	if min, _, _ := isIconic.Call(h); min != 0 {
		showWindow.Call(h, 9)
	}
	toForeground.Call(h)
}

func openFolder(p string) error { return exec.Command("explorer.exe", p).Start() }

func openWindow(url, data string) {
	w := webview.NewWithOptions(webview.WebViewOptions{
		AutoFocus: true, DataPath: filepath.Join(data, "window"),
		WindowOptions: webview.WindowOptions{Title: title, Width: 1240, Height: 800, IconId: 1, Center: true},
	})
	if w == nil { // no WebView2 on this computer: use the normal browser
		log.Println("no webview")
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
		box("Kassett opened in your browser instead of its own window. Press OK here when you want to close Kassett.")
		return
	}
	defer w.Destroy()
	w.SetSize(420, 560, webview.HintMin)
	w.Navigate(url)
	w.Run()
}
