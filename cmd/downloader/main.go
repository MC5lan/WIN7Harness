//go:build windows

// Command downloader 是 WIN7 Harness 的小分发包：自动识别系统架构，
// 从多镜像站（github.akams.cn 列表）下载对应架构安装包，校验 SHA-256 后启动安装程序。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
)

// Release workflow 注入：
//
//	-X main.releaseVersion=v1.1.0 -X main.shaAMD64=... -X main.sha386=...
var (
	releaseVersion string
	shaAMD64       string
	sha386         string
)

func main() {
	downloadOnly := flag.Bool("download-only", false, "只下载并校验安装包，不显示界面也不启动安装程序")
	dirFlag := flag.String("dir", "", "下载目录；默认使用系统临时目录")
	archFlag := flag.String("arch", "", "覆盖架构检测：amd64 / 386（调试用）")
	baseFlag := flag.String("base-url", "", "覆盖 Release 下载目录地址（测试/内网镜像用）")
	flag.Parse()

	version := strings.TrimSpace(releaseVersion)
	if version == "" {
		fmt.Fprintln(os.Stderr, "错误：下载器构建参数缺失（releaseVersion）；请使用 Release workflow / build-release 生成的版本")
		os.Exit(1)
	}
	arch := strings.TrimSpace(*archFlag)
	if arch == "" {
		arch = archFor(os.Getenv)
	}
	if arch != "amd64" && arch != "386" {
		fmt.Fprintf(os.Stderr, "错误：不支持的架构 %q\n", arch)
		os.Exit(1)
	}
	sha := strings.TrimSpace(shaAMD64)
	if arch == "386" {
		sha = strings.TrimSpace(sha386)
	}

	opt := DownloadOptions{
		Version:      version,
		Arch:         arch,
		SHA:          sha,
		Dir:          *dirFlag,
		BaseOverride: *baseFlag,
	}
	if *downloadOnly {
		opt.Progress = func(p Progress) {
			switch p.Phase {
			case "downloading":
				if p.Total > 0 {
					fmt.Fprintf(os.Stderr, "\r下载 %s%%  %s / %s  %s/s   ", fmt.Sprintf("%5.1f", float64(p.Done)*100/float64(p.Total)), humanBytes(p.Done), humanBytes(p.Total), humanBytes(p.Speed))
				} else {
					fmt.Fprintf(os.Stderr, "\r已下载 %s  %s/s   ", humanBytes(p.Done), humanBytes(p.Speed))
				}
			case "connecting":
				if p.Source != "" {
					fmt.Fprintf(os.Stderr, "\n%s（%s）\n", p.Detail, p.Source)
				}
			case "verifying":
				fmt.Fprintln(os.Stderr, "\n正在校验 SHA-256…")
			}
		}
		path, err := downloadInstaller(context.Background(), opt)
		if err != nil {
			fmt.Fprintln(os.Stderr, "\n错误："+err.Error())
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr)
		fmt.Println(path)
		return
	}

	app, err := newApp(opt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "错误："+err.Error())
		os.Exit(1)
	}
	os.Exit(app.run())
}
