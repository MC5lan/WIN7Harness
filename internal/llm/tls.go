package llm

import (
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"fmt"
	"os"
	"strings"
)

// 内置公共根证书兜底（22 张，均取自 Mozilla CA 集合且当前有效）。
// Win7 已停止更新根证书，缺 KB4474419 或根证书过期时会报
// "x509: certificate signed by unknown authority"，此时用内置池 + 系统池合并校验。
// 合并顺序以内置池为先，避免 Win7 系统库里的旧同名根抢占链构建。
//
//go:embed ca_bundle.pem
var bundledRoots []byte

// TLSOptions TLS 相关设置。
type TLSOptions struct {
	// ExtraCAFile 用户提供的补充根证书（PEM）。企业代理/自签网关场景用。
	ExtraCAFile string
	// Insecure 跳过证书校验。仅排查问题用，默认关闭。
	Insecure bool
}

// NewTLSConfig 构建客户端 TLS 配置：内置兜底优先 + 系统根补充 + 用户补充证书。
func NewTLSConfig(opt TLSOptions) (*tls.Config, error) {
	if opt.Insecure {
		return &tls.Config{
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS12,
		}, nil
	}

	// 顺序很重要：先把内置 Mozilla 根放进去，再追加系统根。
	// Win7 的系统库可能含同名的旧 TrustAsia/DigiCert 交叉根；系统根优先时
	// 链构建可能先选中过期/不匹配的旧根，表现为 TLS 连接被关闭。
	// 内置根优先，系统根只作为补充（企业内网 CA 仍然保留）。
	pool := x509.NewCertPool()
	n := addPEM(pool, bundledRoots)
	n += addPEM(pool, systemCertsPEM())
	if n == 0 {
		// 极端兜底：内置/系统 PEM 都读不到时，仍尝试 SystemCertPool。
		if sys, err := x509.SystemCertPool(); err == nil && sys != nil {
			pool = sys
		}
	}

	if f := strings.TrimSpace(opt.ExtraCAFile); f != "" {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("读取补充根证书失败：%v", err)
		}
		if addPEM(pool, data) == 0 {
			return nil, fmt.Errorf("补充根证书文件中没有可用证书（需 PEM 格式）")
		}
	}

	return &tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS12,
	}, nil
}

// addPEM 把 PEM 里的证书加入池子，返回加入数量。
func addPEM(pool *x509.CertPool, pemData []byte) int {
	if pool == nil || len(pemData) == 0 {
		return 0
	}
	n := 0
	rest := pemData
	for {
		var block []byte
		block, rest = nextCertBlock(rest)
		if block == nil {
			break
		}
		if pool.AppendCertsFromPEM(block) {
			n++
		}
	}
	return n
}

// nextCertBlock 从数据里截出下一个 PEM 证书块，返回剩余部分。
func nextCertBlock(data []byte) (block, rest []byte) {
	const begin = "-----BEGIN CERTIFICATE-----"
	const end = "-----END CERTIFICATE-----"
	s := string(data)
	i := strings.Index(s, begin)
	if i < 0 {
		return nil, nil
	}
	s = s[i:]
	j := strings.Index(s, end)
	if j < 0 {
		return nil, nil
	}
	j += len(end)
	// 保留块尾换行，AppendCertsFromPEM 不介意，但更稳妥。
	if j < len(s) && s[j] == '\n' {
		j++
	}
	return []byte(s[:j]), []byte(s[j:])
}
