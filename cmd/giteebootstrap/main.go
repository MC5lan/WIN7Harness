// Command giteebootstrap is a tiny Windows 7 compatible downloader for the
// Gitee mirror. Gitee limits release attachments to 100 MB, so the setup is
// published as two .001/.002 parts. This tool downloads the parts for the host
// architecture, verifies the merged SHA-256, and launches the normal installer.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Release workflow injects these values with -ldflags:
// -X main.releaseVersion=... -X main.shaAMD64=... -X main.sha386=...
var (
	releaseVersion string
	shaAMD64       string
	sha386         string
	baseURL        = "https://gitee.com/mc5lan/WIN7Harness/releases/download/v%s/"
)

// Parts are discovered at runtime: Gitee split size can change without
// rebuilding the bootstrap, as long as names stay .001/.002/...
const maxParts = 64

// Gitee currently chains through TrustAsia; older Win7 root stores may not
// include the anchor. Embed the chain so the downloader still verifies HTTPS
// hostnames, then verify the downloaded setup with SHA-256 as well.
//
//go:embed gitee-ca.pem
var giteeCA []byte

func main() {
	downloadOnly := flag.Bool("download-only", false, "只下载并校验，不启动安装程序")
	noPause := flag.Bool("no-pause", false, "结束时不等待回车（用于自动化）")
	dirFlag := flag.String("dir", "", "下载目录；默认使用系统临时目录")
	flag.Parse()

	setConsoleUTF8()
	if strings.TrimSpace(releaseVersion) == "" || strings.TrimSpace(shaAMD64) == "" || strings.TrimSpace(sha386) == "" {
		fail("引导器构建参数缺失；请使用 build-release / Release workflow 生成的版本", *noPause)
	}
	arch := detectArch()
	sha := shaAMD64
	if arch == "386" {
		sha = sha386
	}
	name := fmt.Sprintf("WIN7Harness-v%s-%s-Setup.exe", releaseVersion, arch)
	dir := strings.TrimSpace(*dirFlag)
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "WIN7Harness-v"+releaseVersion)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fail("创建下载目录失败："+err.Error(), *noPause)
	}
	final := filepath.Join(dir, name)
	base := fmt.Sprintf(baseURL, releaseVersion)

	fmt.Printf("WIN7 Harness v%s Gitee 引导安装器\n", releaseVersion)
	fmt.Printf("系统架构：%s\n", arch)
	fmt.Printf("下载目录：%s\n\n", dir)

	if ok, _ := fileMatches(final, sha); ok {
		fmt.Println("已找到校验通过的安装包，跳过下载。")
	} else {
		_ = os.Remove(final)
		parts, err := detectParts(base, name)
		if err != nil {
			fail("探测分片失败："+err.Error(), *noPause)
		}
		if err := downloadParts(base, name, dir, parts); err != nil {
			fail("下载失败："+err.Error(), *noPause)
		}
		if err := mergeAndVerify(dir, name, final, sha, parts); err != nil {
			fail("校验失败："+err.Error(), *noPause)
		}
	}
	fmt.Println("安装包已下载并通过 SHA-256 校验。")
	if *downloadOnly {
		fmt.Println(final)
		if !*noPause {
			pause()
		}
		return
	}

	fmt.Println("正在启动安装程序，请按向导完成安装……")
	cmd := exec.CommandContext(context.Background(), final)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		fail("启动安装程序失败："+err.Error(), *noPause)
	}
	fmt.Println("安装程序已启动。本窗口可以关闭。")
	if !*noPause {
		time.Sleep(2 * time.Second)
	}
}

func detectArch() string {
	return archFor(os.Getenv)
}

func archFor(getenv func(string) string) string {
	if strings.EqualFold(strings.TrimSpace(getenv("PROCESSOR_ARCHITEW6432")), "AMD64") ||
		strings.EqualFold(strings.TrimSpace(getenv("PROCESSOR_ARCHITECTURE")), "AMD64") {
		return "amd64"
	}
	return "386"
}

func setConsoleUTF8() {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	setCP := kernel32.NewProc("SetConsoleOutputCP")
	_, _, _ = setCP.Call(65001)
}

func detectParts(base, name string) (int, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	pool.AppendCertsFromPEM(giteeCA)
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool},
		TLSHandshakeTimeout:   60 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ForceAttemptHTTP2:     false,
	}
	client := &http.Client{Transport: tr, Timeout: 2 * time.Minute}
	for i := 1; i <= maxParts; i++ {
		partName := fmt.Sprintf("%s.%03d", name, i)
		req, err := http.NewRequest(http.MethodHead, base+partName, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("User-Agent", "WIN7Harness-Setup/"+releaseVersion)
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusOK:
			continue
		case http.StatusNotFound:
			if i == 1 {
				return 0, fmt.Errorf("没有找到分片 %s", partName)
			}
			return i - 1, nil
		default:
			return 0, fmt.Errorf("HTTP %s", resp.Status)
		}
	}
	return 0, fmt.Errorf("分片数量超过 %d", maxParts)
}

func downloadParts(base, name, dir string, parts int) error {
	for i := 1; i <= parts; i++ {
		partName := fmt.Sprintf("%s.%03d", name, i)
		url := base + partName
		dst := filepath.Join(dir, partName+".download")
		fmt.Printf("下载 %d/%d：%s\n", i, parts, partName)
		if err := download(url, dst); err != nil {
			_ = os.Remove(dst)
			return err
		}
		if err := os.Rename(dst, filepath.Join(dir, partName)); err != nil {
			return err
		}
	}
	return nil
}

func download(url, dst string) error {
	var last error
	for attempt := 1; attempt <= 3; attempt++ {
		err := downloadOnce(url, dst)
		if err == nil {
			return nil
		}
		last = err
		_ = os.Remove(dst)
		fmt.Printf("\n第 %d 次下载失败：%v\n", attempt, err)
		if attempt < 3 {
			time.Sleep(time.Duration(attempt) * 2 * time.Second)
		}
	}
	return last
}

func downloadOnce(url, dst string) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "WIN7Harness-Setup/"+releaseVersion)
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	pool.AppendCertsFromPEM(giteeCA)
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool},
		TLSHandshakeTimeout:   60 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ForceAttemptHTTP2:     false,
	}
	client := &http.Client{Transport: tr, Timeout: 30 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %s", resp.Status)
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()

	start := time.Now()
	lastPrint := time.Time{}
	var done int64
	total := resp.ContentLength
	buf := make([]byte, 256*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			if time.Since(lastPrint) > 250*time.Millisecond {
				lastPrint = time.Now()
				printProgress(done, total, start)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if total > 0 && done != total {
		return fmt.Errorf("下载不完整：%d/%d 字节", done, total)
	}
	fmt.Printf("\r完成：%s / %s（%.1f 秒）\n", human(done), human(total), time.Since(start).Seconds())
	return nil
}

func printProgress(done, total int64, start time.Time) {
	if total <= 0 {
		fmt.Printf("\r已下载 %s", human(done))
		return
	}
	pct := float64(done) * 100 / float64(total)
	width := 24
	filled := int(float64(width) * pct / 100)
	if filled > width {
		filled = width
	}
	bar := strings.Repeat("=", filled) + strings.Repeat("-", width-filled)
	speed := float64(done) / time.Since(start).Seconds()
	fmt.Printf("\r[%s] %5.1f%%  %s / %s  %s/s", bar, pct, human(done), human(total), human(int64(speed)))
}

func mergeAndVerify(dir, name, final, wantSHA string, parts int) error {
	tmp := final + ".verify"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	for i := 1; i <= parts; i++ {
		part := filepath.Join(dir, fmt.Sprintf("%s.%03d", name, i))
		in, err := os.Open(part)
		if err != nil {
			out.Close()
			_ = os.Remove(tmp)
			return err
		}
		if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
			in.Close()
			out.Close()
			_ = os.Remove(tmp)
			return err
		}
		in.Close()
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, wantSHA) {
		_ = os.Remove(tmp)
		return fmt.Errorf("SHA-256 不一致，文件可能未下载完整")
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func fileMatches(path, wantSHA string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), wantSHA), nil
}

func human(n int64) string {
	if n <= 0 {
		return "0 B"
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

func fail(msg string, noPause bool) {
	fmt.Println()
	fmt.Println("错误：" + msg)
	fmt.Println("请检查网络后重试；如果 Gitee 限制下载，可使用 GitHub 完整安装包。")
	if !noPause {
		pause()
	}
	os.Exit(1)
}

func pause() {
	fmt.Print("\n按回车键退出……")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
}
