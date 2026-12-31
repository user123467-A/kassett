module kassett

go 1.27

require (
	github.com/jchv/go-webview2 v0.0.0
	rsc.io/qr v0.2.0
)

require (
	github.com/jchv/go-winloader v0.0.0 // indirect
	golang.org/x/sys v0.0.0 // indirect
)

replace (
	github.com/jchv/go-webview2 => ../dep/go-webview2
	github.com/jchv/go-winloader => ../dep/go-winloader
	golang.org/x/sys => ../dep/sys
	rsc.io/qr => ../dep/qr
)
