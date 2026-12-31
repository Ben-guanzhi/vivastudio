package main

// engines.go — engine availability. SQLite is the one built-in driver; every
// other engine rides the kernel's process-plugin protocol, declared through
// the environment:
//
//	VIVASTUDIO_PLUGIN_<TYPE>=/path/to/plugin[;arg;arg]
//
// The type is upper-cased in the name (VIVASTUDIO_PLUGIN_POSTGRESQL), lower
// case inside ("postgresql"). The plugin speaks dbcore/plugindriver's
// connection-oriented protocol: one process serves all connections of one
// engine, and the banner's Kind must agree with the registered type. The
// dialog advertises exactly the engines this file lists, so an engine without
// a plugin is a clear error at connect time, not a mystery.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/Ben-guanzhi/dbcore/plugindriver"
)

// builtInKind is the one SQL engine linked into the binary. Redis is the
// second built-in engine: a KV engine with its own browser pane, linked
// in-process the same way (no plugin involved).
const (
	builtInKind   = "sqlite"
	builtInKVKind = "redis"
)

func isBuiltInKind(kind string) bool {
	return kind == builtInKind || kind == builtInKVKind
}

// bundledPluginName is the generic SQL plugin shipped beside the host. The
// host auto-registers it for every external engine, passing the engine as argv
// so one binary serves them all. This is why selecting MySQL/PostgreSQL in the
// dialog just works without hand-setting an environment variable; an explicit
// VIVASTUDIO_PLUGIN_<TYPE> still wins (a user can supply a richer plugin).
const bundledPluginName = "vivastudio-sqlplugin.exe"

// externalEngines are the engines a plugin can provide, in dialog order. The
// label is what the dialog shows; the value is the env suffix (lower case).
// MariaDB rides the kernel's MySQL wire driver (the protocol is compatible;
// the kernel's driver explicitly supports MariaDB).
var externalEngines = []struct {
	Env   string
	Label string
}{
	{"postgresql", "PostgreSQL"},
	{"mysql", "MySQL"},
	{"mariadb", "MariaDB"},
	{"mssql", "SQL Server"},
	{"oracle", "Oracle"},
	{"dm", "达梦 DM8"},
	{"mongo", "MongoDB"},
	{"clickhouse", "ClickHouse"},
	{"trino", "Trino"},
	{"duckdb", "DuckDB"},
}

// dbcoreKind maps the host's engine spelling onto the kernel's enum. It is
// the same mapping the bundled plugin uses; keeping it here (and in the
// plugin) makes the two independently testable across the process boundary.
func dbcoreKind(engine string) (dbcore.DatabaseKind, bool) {
	switch strings.ToLower(engine) {
	case "postgresql", "postgres":
		return dbcore.KindPostgres, true
	case "mysql", "mariadb":
		return dbcore.KindMySQL, true
	case "mssql":
		return dbcore.KindMSSQL, true
	case "oracle":
		return dbcore.KindOracle, true
	case "dm":
		return dbcore.KindDM, true
	case "duckdb":
		return dbcore.DatabaseKind("duckdb"), true
	case "trino":
		return dbcore.DatabaseKind("trino"), true
	case "clickhouse":
		return dbcore.DatabaseKind("clickhouse"), true
	case "mongo", "mongodb":
		// The kind is the engine's own spelling. dbcore's KindMongo constant
		// arrives with the driver release; the literal keeps this client
		// buildable against the published kernel meanwhile.
		return dbcore.DatabaseKind("mongo"), true
	case "sqlite":
		return dbcore.KindSQLite, true
	case "redis":
		return dbcore.KindRedis, true
	}
	return "", false
}

// engineEnvKey is the environment variable name for one engine.
func engineEnvKey(kind string) string {
	return "VIVASTUDIO_PLUGIN_" + strings.ToUpper(kind)
}

// kernelKind resolves the name a profile carries to the kernel's kind, so the
// per-engine SQL generators switch on ONE spelling. A profile's Kind is what
// the user or the dialog wrote — "postgresql" and "postgres" are the same
// engine, and "mariadb" speaks the MySQL protocol. Without this, a generator
// that lists case "mysql" silently misses every MariaDB connection and falls
// into the standard-SQL branch, emitting a statement the server rejects.
//
// An unknown name comes back lower-cased and trimmed: the generators' default
// branch then applies, which is what it always did.
func kernelKind(engine string) string {
	if kind, ok := dbcoreKind(engine); ok {
		return string(kind)
	}
	return strings.ToLower(strings.TrimSpace(engine))
}

// pluginSpec describes how to launch one engine's plugin process.
type pluginSpec struct {
	Path string
	Kind string
	Args []string
}

// pluginRegistry maps an engine kind onto its declared plugin. Read from the
// environment once at startup; every connection of one engine shares one
// process, reference-counted by pluginHosts.
type pluginRegistry struct {
	mu    sync.RWMutex
	specs map[string]pluginSpec
}

var plugins = &pluginRegistry{specs: map[string]pluginSpec{}}

// loadPlugins reads VIVASTUDIO_PLUGIN_* declarations. A missing binary or a
// duplicate declaration is collected and reported in the dialog rather than
// silently dropped: the user must be able to tell "no plugin declared" from
// "the declared one is broken".
func (r *pluginRegistry) load() []string {
	return r.loadWith(nil)
}

// loadWith is load plus the settings' per-engine plugin paths, whose
// precedence sits between an explicit environment declaration and the bundled
// auto-registration: env wins, then the 偏好设置 dialog's path, then bundled.
func (r *pluginRegistry) loadWith(custom map[string]string) []string {
	return r.loadWithArgs(custom, nil)
}

// loadWithArgs is loadWith plus per-engine argv. `customArgs` values are
// JSON-encoded []string; a missing or undecodable entry means "no extra args".
func (r *pluginRegistry) loadWithArgs(custom map[string]string, customArgs map[string]string) []string {
	var errs []string
	declared := map[string]string{}
	r.mu.Lock()
	defer r.mu.Unlock()
	// A reload rebuilds the registry from scratch: env, settings and bundled
	// are all re-derived, so a removed path or a removed env var is gone.
	r.specs = map[string]pluginSpec{}
	for _, kv := range os.Environ() {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || !strings.HasPrefix(name, "VIVASTUDIO_PLUGIN_") || value == "" {
			continue
		}
		typ := strings.ToLower(strings.TrimPrefix(name, "VIVASTUDIO_PLUGIN_"))
		// "path[;arg;arg]": arguments after the first semicolon reach the
		// executable, so one binary can serve several engines by its argv.
		parts := strings.Split(value, ";")
		path := strings.TrimSpace(parts[0])
		var args []string
		for _, a := range parts[1:] {
			if a = strings.TrimSpace(a); a != "" {
				args = append(args, a)
			}
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		if _, err := os.Stat(path); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", typ, err))
			continue
		}
		if first, dup := declared[typ]; dup {
			errs = append(errs, fmt.Sprintf("%s 声明了两次：%q 与 %q", typ, first, path))
			continue
		}
		declared[typ] = path
		r.specs[typ] = pluginSpec{Path: path, Kind: typ, Args: args}
	}

	// The settings' per-engine paths (the 引擎与插件 section of 偏好设置):
	// an env declaration wins, this comes next.
	for _, e := range externalEngines {
		if _, ok := r.specs[e.Env]; ok {
			continue
		}
		path := strings.TrimSpace(custom[e.Env])
		if path == "" {
			continue
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		if _, err := os.Stat(path); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", e.Env, err))
			continue
		}
		declared[e.Env] = path
		r.specs[e.Env] = pluginSpec{Path: path, Kind: e.Env, Args: argsFor(e.Env, customArgs)}
	}

	// Auto-register the bundled generic SQL plugin for any external engine
	// with no explicit declaration. It lives beside the host executable (the
	// build puts it in build/), or on PATH in development. One binary, engine
	// selected by argv — so the dialog's non-SQLite engines actually connect.
	if path := bundledPluginPath(); path != "" {
		for _, e := range externalEngines {
			if _, ok := r.specs[e.Env]; ok {
				continue // an explicit declaration wins
			}
			r.specs[e.Env] = pluginSpec{Path: path, Kind: e.Env, Args: []string{e.Env}}
		}
	}
	return errs
}

// argsFor decodes one engine's JSON-encoded argv. Undecodable or absent means
// "no extra args" rather than failing a whole registry reload because one
// setting was hand-edited.
func argsFor(engine string, args map[string]string) []string {
	if args == nil {
		return nil
	}
	raw, ok := args[engine]
	if !ok || raw == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

// bundledPluginPath finds the generic SQL plugin next to the host executable,
// then on PATH. An absent plugin is not an error here: the dialog still works
// for SQLite, and pluginFor() tells the dialog which engines are unavailable.
func bundledPluginPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	// Check beside the executable, then the build/ subdirectory (the viva
	// release layout puts both there), then the working directory (dev runs).
	dirs := []string{filepath.Dir(exe)}
	if b := filepath.Join(filepath.Dir(exe), "build"); b != filepath.Dir(exe) {
		dirs = append(dirs, b)
	}
	dirs = append(dirs, "build", ".")
	for _, dir := range dirs {
		candidate := filepath.Join(dir, bundledPluginName)
		if abs, err := filepath.Abs(candidate); err == nil {
			if info, err := os.Stat(abs); err == nil && !info.IsDir() {
				return abs
			}
		}
	}
	return ""
}

// pluginFor reports the plugin registered for an engine kind.
func pluginFor(kind string) (pluginSpec, bool) {
	plugins.mu.RLock()
	defer plugins.mu.RUnlock()
	spec, ok := plugins.specs[kind]
	return spec, ok
}

// pluginHosts shares one plugin process across every connection of one
// (path, kind, args) key. Reference-counted: the last connection of an engine
// closes the child, so a demo SQLite tab does not keep a Postgres plugin warm.
type pluginHostRegistry struct {
	mu    sync.Mutex
	hosts map[string]*pluginHost
}

type pluginHost struct {
	driver *plugindriver.ConnDriver
	refs   int
}

var pluginHosts = &pluginHostRegistry{hosts: map[string]*pluginHost{}}

func hostKey(path string, args []string) string {
	return path + "\x00" + strings.Join(args, "\x00")
}

// acquireHost returns the shared process for one plugin, launching it on
// first use. The deadline bounds the banner wait so a wedged plugin cannot
// freeze the page that triggered it.
func (r *pluginHostRegistry) acquireHost(ctx context.Context, path string, args []string) (*plugindriver.ConnDriver, error) {
	key := hostKey(path, args)
	r.mu.Lock()
	defer r.mu.Unlock()
	if entry, ok := r.hosts[key]; ok {
		entry.refs++
		return entry.driver, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	launchCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	proc, err := plugindriver.StartWithOpts(launchCtx, path, args, plugindriver.StartOpts{
		Stderr:     pluginLog{},
		HideWindow: true,
	})
	if err != nil {
		return nil, err
	}
	driver := plugindriver.NewConnDriver(proc)
	r.hosts[key] = &pluginHost{driver: driver, refs: 1}
	return driver, nil
}

// releaseHost drops one reference; at zero the child goes.
func (r *pluginHostRegistry) releaseHost(path string, args []string) {
	key := hostKey(path, args)
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.hosts[key]
	if !ok {
		return
	}
	entry.refs--
	if entry.refs <= 0 {
		_ = entry.driver.Close()
		delete(r.hosts, key)
	}
}

// stopForKey closes every shared child launched for one (path, args) key,
// ignoring the reference count. Uninstall uses it after closing the model's
// connections so no leaked slot or forgotten reference can keep an orphan
// plugin process alive. Removing the map entry first makes any later
// releaseHost from a stale dbConn a harmless no-op.
func (r *pluginHostRegistry) stopForKey(path string, args []string) int {
	key := hostKey(path, args)
	r.mu.Lock()
	entry, ok := r.hosts[key]
	delete(r.hosts, key)
	r.mu.Unlock()
	if !ok {
		return 0
	}
	_ = entry.driver.Close()
	return 1
}

// pluginLog carries a plugin's stderr into the diagnostics the dialog can
// show; a plugin that fails to connect must be able to say why.
type pluginLog struct{}

func (pluginLog) Write(p []byte) (int, error) {
	pluginStderrMu.Lock()
	pluginStderr = append(pluginStderr, string(p))
	if len(pluginStderr) > 64 {
		pluginStderr = pluginStderr[len(pluginStderr)-64:]
	}
	pluginStderrMu.Unlock()
	return len(p), nil
}

var (
	pluginStderrMu sync.Mutex
	pluginStderr   []string
)

// engineChoices is what the dialog's engine selector offers: the built-in ones
// first, then every engine a plugin could provide. Engines whose plugin is
// declared show "(插件)" so the user can tell which engines will actually
// connect.
func engineChoices() []string {
	out := []string{builtInKind, builtInKVKind}
	for _, e := range externalEngines {
		out = append(out, e.Env)
	}
	return out
}

func engineLabel(kind string) string {
	switch kind {
	case builtInKind:
		return "SQLite"
	case builtInKVKind:
		return "Redis"
	case "postgresql":
		return "PostgreSQL"
	case "mysql":
		return "MySQL"
	case "mariadb":
		return "MariaDB"
	case "mssql":
		return "SQL Server"
	case "oracle":
		return "Oracle"
	case "dm":
		return "达梦 DM8"
	}
	return kind
}

// plugindriverConnectParams translates a profile plus password into the
// plugin protocol's connection params. The kernel's ConnSpec semantics carry
// over: SSLMode and extras ride Options so the plugin decides what they mean.
func plugindriverConnectParams(p connProfile, password string) plugindriver.ConnectParams {
	opts := map[string]string{}
	// An embedded engine's address is a file path. The plugin protocol has no
	// File field, so it rides Options and the plugin lifts it back into
	// ConnSpec.File (SQLite and DuckDB need it).
	if strings.TrimSpace(p.File) != "" {
		opts["file"] = p.File
	}
	if p.SSLMode != "" {
		opts["sslmode"] = p.SSLMode
	}
	if p.SSLCert != "" {
		opts["sslcert"] = p.SSLCert
	}
	if p.SSLKey != "" {
		opts["sslkey"] = p.SSLKey
	}
	if p.SSLRoot != "" {
		opts["sslrootcert"] = p.SSLRoot
	}
	for k, v := range p.paramsMap() {
		opts[k] = v
	}
	// 服务端侧执行归因：用户未显式设置时，默认填客户端标识，使会话页/
	// 服务器端进程列表能区分本客户端发起的连接。用户显式设置的值永远优先。
	switch kernelKind(p.Kind) {
	case "postgres":
		setDefaultOpt(opts, "vivastudio", "application_name")
	case "mysql":
		setDefaultOpt(opts, "program_name:vivastudio", "connectionAttributes")
	case "mssql":
		setDefaultOpt(opts, "vivastudio", "app name", "application name", "app")
	case "oracle":
		setDefaultOpt(opts, "vivastudio", "PROGRAM")
	}
	return plugindriver.ConnectParams{
		Name:     p.Name,
		Host:     p.Host,
		Port:     fmt.Sprintf("%d", p.Port),
		User:     p.User,
		Password: password,
		Database: p.Database,
		Options:  opts,
	}
}

// setDefaultOpt sets opts[defaultKey] unless any alias is already present
// (case-insensitively: the drivers parse keys in different cases).
func setDefaultOpt(opts map[string]string, value string, defaultKey string, aliases ...string) {
	for _, k := range append(aliases, defaultKey) {
		for present := range opts {
			if strings.EqualFold(present, k) {
				return
			}
		}
	}
	opts[defaultKey] = value
}

// decodeIntList parses the JSON-encoded mapping stored in importKey; an
// empty or malformed value means "name matching".
func decodeIntList(s string) []int {
	if s == "" {
		return nil
	}
	var out []int
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil
	}
	return out
}

// enginePluginState is how an engine is wired, for the UI that reports it.
// The engine-kind test lives here (a dialect-owner file), so dialogs switch
// on a state enum instead of comparing engine names (docs/design-drafts.md C).
type enginePluginState int

const (
	enginePluginBuiltin enginePluginState = iota
	enginePluginReady
	enginePluginMissing
)

// enginePluginInfo is one engine's wiring status plus the facts the dialogs
// show for that state.
type enginePluginInfo struct {
	State  enginePluginState
	Path   string // registered plugin path when State == enginePluginReady
	EnvKey string // environment key to set when State == enginePluginMissing
}

// pluginStateFor reports how an engine is wired: built-in, a registered
// plugin, or a missing plugin.
func pluginStateFor(kind string) enginePluginInfo {
	if isBuiltInKind(kind) {
		return enginePluginInfo{State: enginePluginBuiltin}
	}
	if spec, ok := pluginFor(kind); ok {
		return enginePluginInfo{State: enginePluginReady, Path: spec.Path}
	}
	return enginePluginInfo{State: enginePluginMissing, EnvKey: engineEnvKey(kind)}
}

// dialEngine opens a connection through the built-in driver or the engine's
// plugin. The engine-kind dispatch lives in this owner file so the common
// connection layer stays engine-blind.
func dialEngine(ctx context.Context, p connProfile, password, sshPassword, proxyPassword string) (*dbConn, error) {
	if isBuiltInKind(p.Kind) {
		return openBuiltin(ctx, p, password)
	}
	spec, ok := pluginFor(p.Kind)
	if !ok {
		return nil, fmt.Errorf("%s 没有插件：设置 %s=/path/to/plugin[;arg] 后重启", engineLabel(p.Kind), engineEnvKey(p.Kind))
	}
	return openPlugin(ctx, p, password, sshPassword, proxyPassword, spec)
}

// portDefault returns the engine's default port as text ("" for none), for
// the dialog's placeholder. Aliased engine kinds (MariaDB → the kernel's MySQL
// kind) resolve through the host's mapping first.
func portDefault(kind string) string {
	if k, ok := dbcoreKind(kind); ok {
		if p := dbcore.DefaultPort(k); p > 0 {
			return strconv.Itoa(p)
		}
	}
	if p := dbcore.DefaultPort(dbcore.DatabaseKind(kind)); p > 0 {
		return strconv.Itoa(p)
	}
	return ""
}
