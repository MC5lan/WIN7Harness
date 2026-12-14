module win7harness

go 1.20

require (
	github.com/alexbrainman/sspi v0.0.0-20250919150558-7d374ff0d59e
	github.com/jchv/go-webview2 v0.0.0-20260205173254-56598839c808
	github.com/tetratelabs/wazero v1.6.0
	github.com/xuri/excelize/v2 v2.9.0
	go.etcd.io/bbolt v1.3.8
	golang.org/x/image v0.18.0
	golang.org/x/net v0.35.0
	golang.org/x/sys v0.30.0
	golang.org/x/text v0.22.0
)

require (
	github.com/jchv/go-winloader v0.0.0-20250406163304-c1995be93bd1 // indirect
	github.com/mohae/deepcopy v0.0.0-20170929034955-c48cc78d4826 // indirect
	github.com/richardlehane/mscfb v1.0.4 // indirect
	github.com/richardlehane/msoleps v1.0.4 // indirect
	github.com/xuri/efp v0.0.0-20240408161823-9ad904a10d6d // indirect
	github.com/xuri/nfp v0.0.0-20240318013403-ab9948c2c4a7 // indirect
	golang.org/x/crypto v0.33.0 // indirect
)

replace github.com/jchv/go-webview2 => ./third_party/go-webview2
