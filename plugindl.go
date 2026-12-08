package main

// plugindl.go — fetching a plugin build from the catalog.
//
// The order matters and is the point of this file: download to a temporary
// name, verify its SHA-256, and only then rename it into place. A truncated
// or tampered download therefore never wears the final name, so the plugin
// registry can never pick it up.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Ben-guanzhi/plugin-runtime/conformance"
	"github.com/Ben-guanzhi/plugin-runtime/driver"
)

// pluginDownloadTimeout bounds one download. A plugin is a few tens of
// megabytes; a source that cannot deliver it in this window is stalled, not
// slow.
const pluginDownloadTimeout = 5 * time.Minute

// downloadPlugin fetches one catalog entry into dir and returns the final
// path. The file is verified against the catalog's SHA-256 before it is
// renamed, and a failed verify removes the temporary file.
func downloadPlugin(ctx context.Context, client *http.Client, e catalogEntry, dir string) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: pluginDownloadTimeout}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建插件目录：%w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.URL, nil)
	if err != nil {
		return "", fmt.Errorf("构造请求：%w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载 %s：%w", e.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载 %s：服务器返回 %s", e.URL, resp.Status)
	}

	final := filepath.Join(dir, pluginFileName(e))
	tmp, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return "", fmt.Errorf("创建临时文件：%w", err)
	}
	tmpName := tmp.Name()
	// Any failure past this point must leave no partial file behind.
	cleanup := func() { _ = os.Remove(tmpName) }

	if _, err := io.Copy(tmp, resp.Body); err != nil {
		_ = tmp.Close()
		cleanup()
		return "", fmt.Errorf("写入下载内容：%w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return "", fmt.Errorf("关闭临时文件：%w", err)
	}
	// Verify BEFORE the rename: the final name is what the registry trusts.
	if err := verifyFileHash(tmpName, e.SHA256); err != nil {
		cleanup()
		return "", err
	}
	// v4 #13 市场 2.5：签名验证在哈希之后、一致性检查之前。信任包声明了就按
	// fail-closed 校验（INVALID/UNVERIFIED 拒收，VERIFIED 核对 artifactDigest
	// 并 blend 注入的签名验证器）；没有信任包时仅兼容窗口放行。失败沿用同一
	// 清理路径，临时文件绝不改名落盘。
	if err := verifyAttestation(ctx, e.Attestation, e.SHA256, e.Engine, true); err != nil {
		cleanup()
		return "", err
	}
	// Windows refuses a rename over an existing file; replacing the target
	// is the intent (an upgrade).
	if err := os.Rename(tmpName, final); err != nil {
		_ = os.Remove(final)
		if err := os.Rename(tmpName, final); err != nil {
			cleanup()
			return "", fmt.Errorf("安装插件到 %s：%w", final, err)
		}
	}
	// Marketplace gate (§3.5): a downloaded plugin must answer the v1 wire
	// contract (valid banner, ping capability negotiation, ERR_NOT_SUPPORTED
	// for unknown methods) before it is offered to the registry. A plugin that
	// cannot speak v1 is removed — a hash only proves the bytes match the
	// catalog, not that the binary behaves.
	results, ok := conformance.CheckPluginBinary(ctx, final, driver.StartOpts{HideWindow: runtime.GOOS == "windows"})
	if !ok {
		_ = os.Remove(final)
		var failed []string
		for _, r := range results {
			if !r.OK {
				failed = append(failed, r.Name+": "+r.Err.Error())
			}
		}
		return "", fmt.Errorf("插件 %s 未通过协议 v1 一致性检查：%s", e.Engine, strings.Join(failed, "；"))
	}
	return final, nil
}

// fetchPluginCatalog downloads and parses the catalog document.
// T5.1：返回 (可下载的 plugin 条目, market 形状的全部组件含 extension)。
func fetchPluginCatalog(ctx context.Context, client *http.Client, url string) ([]catalogEntry, []catalogComponent, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("构造请求：%w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("读取插件目录 %s：%w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("读取插件目录 %s：服务器返回 %s", url, resp.Status)
	}
	// Cap the document: a catalog is a list, not a payload.
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, nil, fmt.Errorf("读取插件目录：%w", err)
	}
	return parsePluginCatalog(data)
}
