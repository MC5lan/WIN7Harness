module win7harness

go 1.20

require (
	github.com/alexbrainman/sspi v0.0.0-20250919150558-7d374ff0d59e
	github.com/jchv/go-webview2 v0.0.0-20260205173254-56598839c808
	github.com/tetratelabs/wazero v1.6.0
	go.etcd.io/bbolt v1.3.8
	golang.org/x/image v0.13.0
	golang.org/x/net v0.17.0
	golang.org/x/text v0.13.0
)

require (
	github.com/jchv/go-winloader v0.0.0-20250406163304-c1995be93bd1 // indirect
	github.com/stretchr/testify v1.8.4 // indirect
	golang.org/x/sys v0.13.0 // indirect
)

replace github.com/jchv/go-webview2 => ./third_party/go-webview2
