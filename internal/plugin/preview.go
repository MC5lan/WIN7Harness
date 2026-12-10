package plugin

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"win7harness/internal/core"
)

// InstallPreview 是安装/启用前的确认数据。本地 ZIP 与市场安装共用同一结构。
type InstallPreview struct {
	ID                string           `json:"id"`
	Name              string           `json:"name"`
	Version           string           `json:"version"`
	Author            string           `json:"author"`
	PubkeyFingerprint string           `json:"pubkey_fp,omitempty"`
	Verified          bool             `json:"verified"`
	Permissions       []PermissionInfo `json:"permissions"`
	PermissionSummary string           `json:"permission_summary"`
	Command           string           `json:"command"`
	Args              []string         `json:"args,omitempty"`
	Dependencies      []string         `json:"dependencies,omitempty"`
	DependencyIssues  []string         `json:"dependency_issues,omitempty"`
	Runtimes          []RuntimeStatus  `json:"runtimes,omitempty"`
	RuntimeIssues     []string         `json:"runtime_issues,omitempty"`
	Warning           string           `json:"warning"`
}

func previewFromManifest(m *Manifest, fp string, verified bool) *InstallPreview {
	deps := make([]string, 0, len(m.Dependencies))
	for _, d := range m.Dependencies {
		deps = append(deps, d.ID+" "+d.Version)
	}
	warning := SandboxWarning
	if verified {
		// 签名只覆盖 harness-plugin.json，不覆盖 MCP 服务代码与包内其他文件。
		// 本地安装没有索引固定的整包 SHA256，不能把“清单已签名”说成“整包已验证”。
		warning = "清单已签名，但整包未校验：签名只覆盖 harness-plugin.json，不覆盖插件代码或其他文件；" + warning
	} else {
		warning = "未验证来源：该插件没有可验证的作者签名。" + warning
	}
	args := make([]string, len(m.MCP.Args))
	copy(args, m.MCP.Args)
	return &InstallPreview{
		ID:                m.ID,
		Name:              m.Name,
		Version:           m.Version,
		Author:            m.Author,
		PubkeyFingerprint: fp,
		Verified:          verified,
		Permissions:       PermissionInfos(m.Permissions),
		PermissionSummary: PermissionSummary(m.Permissions),
		Command:           m.MCP.Command,
		Args:              args,
		Dependencies:      deps,
		Warning:           warning,
	}
}

// PreviewArchive 只读解析本地 ZIP，返回安装确认数据，不写任何文件。
// 有签名时先验签；验签失败直接返回错误，避免把被篡改的包展示给用户。
func PreviewArchive(zipPath string) (*InstallPreview, error) {
	p, _, err := previewArchive(zipPath)
	return p, err
}

// PreviewArchiveWithConfig 与 PreviewArchive 相同，并检查当前已安装插件是否满足依赖。
func PreviewArchiveWithConfig(zipPath string, cfg *core.Config) (*InstallPreview, error) {
	p, m, err := previewArchive(zipPath)
	if err != nil {
		return nil, err
	}
	if cfg != nil {
		p.DependencyIssues = CheckManifestDependencies(cfg, m)
	}
	return p, nil
}

func previewArchive(zipPath string) (*InstallPreview, *Manifest, error) {
	m, verified, fp, err := inspectPackage(zipPath)
	if err != nil {
		return nil, nil, err
	}
	pv := previewFromManifest(m, fp, verified)
	pv.Runtimes = NewRuntimeChecker().Check(m.Runtime, "")
	pv.RuntimeIssues = RuntimeIssues(pv.Runtimes)
	return pv, m, nil
}

// InspectPackage 只读解析并验签插件 ZIP，不执行运行时检测、不写文件。
func InspectPackage(zipPath string) (*Manifest, bool, string, error) {
	return inspectPackage(zipPath)
}

func inspectPackage(zipPath string) (*Manifest, bool, string, error) {
	zr, err := zip.OpenReader(strings.TrimSpace(zipPath))
	if err != nil {
		return nil, false, "", fmt.Errorf("读取插件包失败：%w", err)
	}
	defer zr.Close()

	data, err := readRootManifest(zr)
	if err != nil {
		return nil, false, "", err
	}
	m, err := ParseManifest(data)
	if err != nil {
		return nil, false, "", err
	}
	fp := ""
	verified := false
	sigData, err := readRootFile(zr, SignatureFile, MaxManifestBytes)
	if err != nil {
		return nil, false, "", err
	}
	if len(sigData) > 0 {
		sig, perr := ParseSignature(sigData)
		if perr != nil {
			return nil, false, "", fmt.Errorf("签名文件无效：%w", perr)
		}
		_, f, verr := VerifyManifestSignature(data, sig, "")
		if verr != nil {
			return nil, false, "", verr
		}
		fp = f
		verified = true
	}
	return m, verified, fp, nil
}

// PreviewInstalled 返回已安装插件的启用确认数据。
func PreviewInstalled(cfg *core.Config, id string) (*InstallPreview, error) {
	rec, ok := Find(cfg, id)
	if !ok {
		return nil, fmt.Errorf("插件 %s 未安装", id)
	}
	m, err := ManifestFor(rec)
	if err != nil {
		return nil, err
	}
	fp := rec.PubkeyFingerprint
	verified := rec.Verified
	// 配置可能来自旧版本；若磁盘上仍有签名文件，重新验一次以拿到指纹。
	if sigData, readErr := os.ReadFile(versionFilePath(rec, SignatureFile)); readErr == nil && len(sigData) > 0 {
		if sig, perr := ParseSignature(sigData); perr == nil {
			if manifestData, mErr := os.ReadFile(versionFilePath(rec, ManifestFile)); mErr == nil {
				if _, f, verr := VerifyManifestSignature(manifestData, sig, ""); verr == nil {
					fp = f
					verified = true
				}
			}
		}
	}
	pv := previewFromManifest(m, fp, verified)
	pv.DependencyIssues = CheckDependencies(cfg, id)
	pv.Runtimes = NewRuntimeChecker().Check(m.Runtime, VersionDir(id, rec.Version))
	pv.RuntimeIssues = RuntimeIssues(pv.Runtimes)
	return pv, nil
}

func versionFilePath(rec core.PluginConfig, name string) string {
	return filepath.Join(VersionDir(rec.ID, rec.Version), name)
}
