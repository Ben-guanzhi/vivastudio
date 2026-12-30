package main

// plugingate.go — the marketplace wire gate for downloaded plugin binaries.
//
// Status: active. Stage: added 2026-12-27 (docs/evolution-plan-2.md F1).
//
// A downloaded build must prove it speaks the wire contract before it takes
// the installed name in the registry. VivaStudio's plugins are connection-
// oriented (dbcore/plugindriver): one child process serves many connections,
// and an engine-selecting binary needs its catalog argv to banner the engine
// the entry claims. The earlier plugin-runtime/conformance.CheckPluginBinary
// assumed a stateless "execute" plugin and launched the binary with NO argv,
// so it rejected our own generic SQL plugin and never checked the engine kind.
//
// This gate checks exactly what the host needs: valid v1 banner, banner kind
// agreeing with the engine when the entry's argv names it, ping round-trip,
// and ERR_NOT_SUPPORTED for an unimplemented method. The child is always
// killed and reaped before the gate returns (zero orphan processes).

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

const pluginGateTimeout = 25 * time.Second

// checkDownloadedPlugin verifies one downloaded build against the v1 contract.
// It returns nil only when the binary banners, answers ping, refuses an
// unsupported method with ERR_NOT_SUPPORTED, and exits cleanly.
func checkDownloadedPlugin(ctx context.Context, path string, e catalogEntry) error {
	args := e.Args
	if len(args) == 0 {
		args = []string{e.Engine}
	}
	launchCtx, cancel := context.WithTimeout(ctx, pluginGateTimeout)
	defer cancel()

	proc, err := plugindriver.StartWithOpts(launchCtx, path, args, plugindriver.StartOpts{
		HideWindow:    runtime.GOOS == "windows",
		BannerTimeout: 20 * time.Second,
	})
	if err != nil {
		return fmt.Errorf("启动插件失败: %w", err)
	}
	// Always reap the child, even when a check fails early.
	closed := false
	defer func() {
		if !closed {
			_ = proc.Close()
		}
	}()

	if proc.Kind() == "" {
		return fmt.Errorf("插件 banner 未声明引擎 kind")
	}
	// The banner must name the engine the catalog entry claims. A generic
	// argv-driven binary passes because it banners the argv we launched it
	// with; a fixed-banner binary advertising another engine is rejected.
	if e.Engine != "" && !pluginKindMatches(string(proc.Kind()), e.Engine) {
		return fmt.Errorf("插件 banner 引擎 %q 与目录条目 %q 不一致", proc.Kind(), e.Engine)
	}

	callCtx, callCancel := context.WithTimeout(ctx, pluginGateTimeout)
	defer callCancel()
	if err := proc.Ping(callCtx); err != nil {
		return fmt.Errorf("ping 失败: %w", err)
	}
	// An unknown method must be refused with the wire's ERR_NOT_SUPPORTED
	// code, never silently answered as success.
	if _, err := proc.ListIndexes(callCtx, "", ""); !errors.Is(err, dbcore.ErrNotSupported) {
		return fmt.Errorf("listIndexes 应返回 ERR_NOT_SUPPORTED，实际: %v", err)
	}

	closed = true
	if err := proc.Close(); err != nil || !proc.Dead() {
		return fmt.Errorf("插件进程未能干净退出: %v", err)
	}
	return nil
}

// pluginKindMatches accepts the host's engine spelling and the kernel's
// canonical kind for aliases. It never equates two distinct engines.
func pluginKindMatches(bannerKind, engine string) bool {
	if strings.EqualFold(bannerKind, engine) {
		return true
	}
	aliases := [][2]string{
		{"postgres", "postgresql"},
		{"mongo", "mongodb"},
	}
	for _, pair := range aliases {
		if (strings.EqualFold(bannerKind, pair[0]) && strings.EqualFold(engine, pair[1])) ||
			(strings.EqualFold(bannerKind, pair[1]) && strings.EqualFold(engine, pair[0])) {
			return true
		}
	}
	return false
}
