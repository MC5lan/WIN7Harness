package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 便于测试覆盖；正式构建固定使用默认值。
// 镜像域名来自 github.akams.cn 的可用代理列表，按顺序尝试后回退 GitHub 直连。
var (
	defaultMirrorPrefixes = []string{
		"https://github.tbap.top/",
		"https://gh.dpik.top/",
		"https://github-proxy.memory-echoes.cn/",
		"https://gh-proxy.com/",
	}
	githubBase  = "https://github.com"
	releaseRepo = "MC5lan/WIN7Harness"
)

// archFor 按 Windows 环境变量识别宿主架构：WOW64 下 386 进程也能识别出 x64。
func archFor(getenv func(string) string) string {
	if strings.EqualFold(strings.TrimSpace(getenv("PROCESSOR_ARCHITEW6432")), "AMD64") ||
		strings.EqualFold(strings.TrimSpace(getenv("PROCESSOR_ARCHITECTURE")), "AMD64") {
		return "amd64"
	}
	return "386"
}

func archLabel(arch string) string {
	if arch == "amd64" {
		return "64 位系统 · amd64"
	}
	return "32 位系统 · 386"
}

func assetName(version, arch string) string {
	return fmt.Sprintf("WIN7Harness-v%s-%s-Setup.exe", version, arch)
}

type downloadSource struct {
	URL    string
	Label  string
	mirror bool
}

// downloadCandidates 返回按优先级排序的下载地址：镜像站优先，GitHub 直连兜底。
func downloadCandidates(version, arch, baseOverride string) []downloadSource {
	asset := assetName(version, arch)
	if b := strings.TrimRight(strings.TrimSpace(baseOverride), "/"); b != "" {
		return []downloadSource{{URL: b + "/" + asset, Label: "自定义源"}}
	}
	gh := fmt.Sprintf("%s/%s/releases/download/v%s", strings.TrimRight(githubBase, "/"), releaseRepo, version)
	sources := make([]downloadSource, 0, len(defaultMirrorPrefixes)+1)
	for _, prefix := range defaultMirrorPrefixes {
		host := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(prefix, "https://"), "http://"), "/")
		sources = append(sources, downloadSource{URL: prefix + gh + "/" + asset, Label: "镜像站 " + host, mirror: true})
	}
	return append(sources, downloadSource{URL: gh + "/" + asset, Label: "GitHub 直连"})
}

// Progress 下载阶段进度快照（由调用方序列化/绘制）。
type Progress struct {
	Phase  string // connecting / downloading / verifying / ready
	Source string
	Done   int64
	Total  int64
	Speed  int64
	Detail string
}

type DownloadOptions struct {
	Version      string
	Arch         string
	SHA          string
	Dir          string
	BaseOverride string
	Progress     func(Progress)
}

func reportProgress(fn func(Progress), p Progress) {
	if fn != nil {
		fn(p)
	}
}

func fileMatches(path, wantSHA string) (bool, error) {
	want := strings.ToLower(strings.TrimSpace(wantSHA))
	if want == "" {
		return false, errors.New("缺少 SHA256 校验值")
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), want), nil
}

func newDownloadClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Minute,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   30 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			TLSHandshakeTimeout:   20 * time.Second,
			ResponseHeaderTimeout: 45 * time.Second,
			IdleConnTimeout:       60 * time.Second,
			ForceAttemptHTTP2:     false,
		},
	}
}

func humanBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n/div >= unit && exp < 3 {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}

func resolveDir(opt DownloadOptions) string {
	if dir := strings.TrimSpace(opt.Dir); dir != "" {
		return dir
	}
	return filepath.Join(os.TempDir(), "WIN7Harness-Downloader-v"+strings.TrimSpace(opt.Version))
}

// downloadInstaller 下载并校验当前架构安装包；已存在且校验通过的文件直接复用。
func downloadInstaller(ctx context.Context, opt DownloadOptions) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	opt.Version = strings.TrimSpace(opt.Version)
	opt.Arch = strings.TrimSpace(opt.Arch)
	opt.SHA = strings.TrimSpace(opt.SHA)
	if opt.Version == "" {
		return "", errors.New("缺少版本号：请使用 Release workflow 构建的下载器")
	}
	if opt.Arch != "amd64" && opt.Arch != "386" {
		return "", fmt.Errorf("不支持的架构：%q", opt.Arch)
	}
	if opt.SHA == "" {
		return "", errors.New("缺少 SHA256 校验值：请使用 Release workflow 构建的下载器")
	}
	dir := resolveDir(opt)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建下载目录失败：%w", err)
	}
	final := filepath.Join(dir, assetName(opt.Version, opt.Arch))
	if ok, _ := fileMatches(final, opt.SHA); ok {
		reportProgress(opt.Progress, Progress{Phase: "ready", Source: "本地已校验", Detail: "已找到校验通过的安装包，无需重复下载"})
		return final, nil
	}
	_ = os.Remove(final)
	tmp := final + ".download"

	var lastErr error
	cands := downloadCandidates(opt.Version, opt.Arch, opt.BaseOverride)
	for i, c := range cands {
		_ = os.Remove(tmp)
		if i > 0 {
			reportProgress(opt.Progress, Progress{Phase: "connecting", Source: c.Label, Detail: "切换下载源，正在连接…"})
		} else {
			reportProgress(opt.Progress, Progress{Phase: "connecting", Source: c.Label, Detail: "正在连接下载源…"})
		}
		if err := downloadOne(ctx, c, tmp, opt); err != nil {
			lastErr = err
			_ = os.Remove(tmp)
			continue
		}
		reportProgress(opt.Progress, Progress{Phase: "verifying", Source: c.Label, Detail: "正在校验 SHA-256 完整性…", Total: 1, Done: 1})
		ok, err := fileMatches(tmp, opt.SHA)
		if err != nil {
			lastErr = fmt.Errorf("校验安装包失败：%w", err)
			_ = os.Remove(tmp)
			continue
		}
		if !ok {
			lastErr = errors.New("SHA-256 校验失败：下载内容与发布清单不一致，已丢弃")
			_ = os.Remove(tmp)
			continue
		}
		if err := os.Rename(tmp, final); err != nil {
			_ = os.Remove(tmp)
			return "", fmt.Errorf("保存安装包失败：%w", err)
		}
		reportProgress(opt.Progress, Progress{Phase: "ready", Source: c.Label, Done: 1, Total: 1, Detail: final})
		return final, nil
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的下载地址")
	}
	return "", lastErr
}

func downloadOne(ctx context.Context, c downloadSource, dst string, opt DownloadOptions) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "WIN7Harness-Downloader/"+opt.Version)
	client := newDownloadClient()
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("连接 %s 失败：%w", c.Label, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s 返回 HTTP %d", c.Label, resp.StatusCode)
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("写入下载文件失败：%w", err)
	}
	closeWithErr := func() error {
		if err := f.Close(); err != nil {
			return fmt.Errorf("保存下载文件失败：%w", err)
		}
		return nil
	}

	total := resp.ContentLength
	start := time.Now()
	last := time.Time{}
	var done int64
	buf := make([]byte, 128*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				_ = f.Close()
				return fmt.Errorf("写入下载文件失败：%w", err)
			}
			done += int64(n)
			now := time.Now()
			if last.IsZero() || now.Sub(last) >= 120*time.Millisecond {
				last = now
				elapsed := now.Sub(start).Seconds()
				var speed int64
				if elapsed > 0 {
					speed = int64(float64(done) / elapsed)
				}
				reportProgress(opt.Progress, Progress{
					Phase: "downloading", Source: c.Label, Done: done, Total: total, Speed: speed,
				})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			return fmt.Errorf("下载中断：%w", readErr)
		}
	}
	if total > 0 && done != total {
		_ = f.Close()
		return fmt.Errorf("下载不完整：%s / %s", humanBytes(done), humanBytes(total))
	}
	if err := closeWithErr(); err != nil {
		return err
	}
	reportProgress(opt.Progress, Progress{Phase: "downloading", Source: c.Label, Done: done, Total: total, Speed: 0})
	return nil
}
