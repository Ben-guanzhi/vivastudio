// Package main: VivaStudio — a native Go database client built on the Viva
// framework (GPU-drawn, no web view) and the dbcore kernel. Connection
// profiles, app settings, their persistence and the translation into
// dbcore.ConnSpec live here.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/app"
)

// secretService names the OS keyring entry namespace (Windows Credential
// Manager, macOS Keychain, Linux Secret Service). Passwords never touch the
// profile file on disk.
const secretService = "vivastudio"

// connProfile is one saved connection. Kind is an engine name: "sqlite"
// (built-in) or one the plugin registry provides ("postgresql", "mysql",
// "mssql", "oracle", "dm").
//
// Params is kept as sorted "key=value" pairs (a text form, not a map) so the
// profile stays comparable — an EffectState key contains a profile, and Go
// keys must be comparable. jsonPair unmarshals the JSON object form.
type connProfile struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	User     string `json:"user,omitempty"`
	Database string `json:"database,omitempty"`
	File     string `json:"file,omitempty"` // SQLite path; "" = in-memory
	SSLMode  string `json:"sslmode,omitempty"`
	// Isolation is the connection's transaction isolation level, in the
	// kernel's spelling ("" = the engine's default).
	Isolation string `json:"isolation,omitempty"`
	Params    string `json:"params,omitempty"` // sorted "k=v" pairs, comma-separated
	// SSLCert / SSLKey / SSLRoot are the TLS client-certificate chain and
	// the CA to verify the server against. They are PEM file paths that the
	// engine's driver reads directly (PostgreSQL sslcert/sslkey/sslrootcert;
	// MySQL builds a per-connection config). Empty = the engine default.
	SSLCert string `json:"sslCert,omitempty"`
	SSLKey  string `json:"sslKey,omitempty"`
	SSLRoot string `json:"sslRoot,omitempty"`
	// Color tags the connection: DBeaver's connection color, a narrow band
	// beside the navigator row and the editor so "which console am I typing
	// into" reads before any text does. Empty = no band. One of
	// connectionColors (index into the palette).
	Color string `json:"color,omitempty"`
	// Folder groups connections in the navigator (DBeaver's connection
	// folders): profiles with the same non-empty folder render under one
	// collapsible branch; "" keeps them at the top level.
	Folder string `json:"folder,omitempty"`

	// SSH tunnel (DBeaver's SSH section): when Enabled, the connection dials
	// the database THROUGH the bastion — the host opens a local forward and
	// the plugin (or driver) points at it. SSHPassword is not here: it rides
	// the OS secret store under "<name>:ssh", like the DB password.
	SSHEnabled bool   `json:"sshEnabled,omitempty"`
	SSHHost    string `json:"sshHost,omitempty"`
	SSHPort    int    `json:"sshPort,omitempty"` // 0 = 22
	SSHUser    string `json:"sshUser,omitempty"`
	// SSHAuth is "password", "key" or "agent"; "key" reads SSHKeyPath
	// (OpenSSH PEM), "agent" asks the platform SSH agent for a signature.
	SSHAuth    string `json:"sshAuth,omitempty"`
	SSHKeyPath string `json:"sshKeyPath,omitempty"`
	// SSHAgentSocket optionally names the agent socket. Empty uses the
	// platform default ($SSH_AUTH_SOCK, or the OpenSSH named pipe on
	// Windows); "tcp://host:port" addresses a forwarded agent.
	SSHAgentSocket string `json:"sshAgentSocket,omitempty"`
	// Proxy routes the database connection through a SOCKS5 or HTTP proxy:
	// the host opens a local TCP forward that CONNECTs through the proxy to
	// the database endpoint, and the plugin/driver points at the local end.
	// ProxyType is "socks5" or "http"; empty disables the proxy.
	ProxyType    string `json:"proxyType,omitempty"`
	ProxyEnabled bool   `json:"proxyEnabled,omitempty"`
	ProxyHost    string `json:"proxyHost,omitempty"`
	ProxyPort    int    `json:"proxyPort,omitempty"`
	// ProxyUser authenticates the proxy (basic auth for HTTP,
	// username/password for SOCKS5). Empty = no auth. The proxy password
	// never lands on the profile — it rides the secret store under
	// "<name>:proxy", like the database and SSH credentials.
	ProxyUser string `json:"proxyUser,omitempty"`
	// ReadOnly marks a connection the user declared read-only. Writes are
	// refused at the connection's execution entry points, so every path —
	// the editor, designers, import, transfer, maintenance — obeys it.
	ReadOnly bool `json:"readOnly,omitempty"`
}

// settings is the app-level state that survives a restart: the write guard
// level, the last window frame and whether to pre-connect. Passwords never
// land here.
type settings struct {
	GuardLevel int `json:"guardLevel"` // 0 off .. 3 refuse-no-where
	// LastConnect is the profile name the next launch pre-connects. Empty
	// means "start disconnected"; remembering is opt-in (a non-empty value).
	LastConnect string `json:"lastConnect,omitempty"`
	// DarkTheme is the appearance toggle: false = light (the default), true =
	// dark. Applied before the window paints on launch, flipped by the
	// toolbar's theme button.
	DarkTheme bool `json:"darkTheme,omitempty"`
	// EditorFont names the fixed-pitch family the SQL editor draws in. Empty
	// uses the framework default; a named family is registered with
	// gfx.MonoFamily and applied only to the editor, not the UI chrome.
	EditorFont string `json:"editorFont,omitempty"`
	// Density selects the UI's size tokens (font sizes and control padding):
	// "compact", "large", or empty for the framework's standard density.
	Density   string    `json:"density,omitempty"`
	Frame     frameRect `json:"frame,omitempty"`
	Maximized bool      `json:"maximized,omitempty"`

	// EditorSession is the SQL editor's last session: the console texts, the
	// active tab and how many consoles were open. Saved on window close and
	// restored before the first paint (DBeaver keeps the editor across runs).
	EditorSession editorSession `json:"editorSession,omitempty"`

	// PageSize is the data tab's rows per page (DBeaver's "rows per page").
	// Zero uses the default (200). Changing it reloads page 1.
	PageSize int `json:"pageSize,omitempty"`

	// SessionMode is the default SQL console session mode: "multi" opens an
	// independent server session per console (separate transactions), "single"
	// shares the connection container's primary session across consoles.
	SessionMode string `json:"sessionMode,omitempty"`

	// ExportRowLimit bounds how many rows one export writes. It is separate
	// from the grid's display cap: a file that silently inherits the grid's
	// 5000-row view limit has dropped rows the user asked for. Zero uses the
	// default (100000).
	ExportRowLimit int `json:"exportRowLimit,omitempty"`

	// Language is the UI language code ("zh" default, "en" available).
	// Empty means the default. Strings without a translation fall back to
	// the source (Chinese) text, so adding a language never blanks the UI.
	Language string `json:"language,omitempty"`

	// HighlightDefault shows the GPU-highlighted SQL view when the window
	// opens (the toolbar's 高亮 toggle still flips it per session).
	HighlightDefault bool `json:"highlightDefault,omitempty"`

	// PluginPaths maps an engine kind onto a user-declared plugin path (the
	// 偏好设置 dialog's 引擎与插件 section). Precedence: an environment
	// declaration wins, then this, then the bundled auto-registration.
	PluginPaths map[string]string `json:"pluginPaths,omitempty"`
	// PluginArgs maps an engine kind onto its plugin argv, JSON-encoded. Only
	// downloaded catalog entries carry args here; env-declared plugins parse
	// them from VIVASTUDIO_PLUGIN_*, and the bundled generic plugin always gets
	// [engine]. Zero-length means "no extra args".
	PluginArgs map[string]string `json:"pluginArgs,omitempty"`
	// PluginCatalogURL points at the JSON catalog the plugin manager reads.
	// Empty disables the catalog: no network request is made unless the user
	// names a source, which keeps a desktop client from phoning home.
	PluginCatalogURL string `json:"pluginCatalogUrl,omitempty"`
	// PluginTrustRoot points at an Ed25519 public-key allowlist: the trust
	// root. Empty means no signature math at all, and the plugin manager says
	// so in those words instead of implying a verified signature.
	PluginTrustRoot string `json:"pluginTrustRoot,omitempty"`
	// PluginRequireSignature closes the compatibility window: entries without
	// an attestation bundle are refused. Off by default so an existing
	// unsigned catalog keeps working — the window is the user's decision, not
	// a hardcoded true in the download path.
	PluginRequireSignature bool `json:"pluginRequireSignature,omitempty"`
	// Recursive-style per-action key overrides. An action absent from this
	// map uses its built-in chord (shortcutDefaults); a default is removed
	// rather than stored, so resetting is one map clear.
	Shortcuts map[string]shortcutChord `json:"shortcuts,omitempty"`
	// UserTemplates are the user's own SQL snippets, persisted across runs
	// and merged with the built-ins at startup.
	UserTemplates []sqlTemplate `json:"userTemplates,omitempty"`
	// AIProvider / AIURL / AIModel point the AI assistant at a service. The
	// default provider is the LOCAL ollama runtime (no key, no account); a
	// cloud provider needs an API key, which NEVER lands here — it rides the
	// OS secret store under "ai".
	AIProvider string `json:"aiProvider,omitempty"`
	AIURL      string `json:"aiUrl,omitempty"`
	AIModel    string `json:"aiModel,omitempty"`
	// AIConsent records which providers the user has confirmed for metadata
	// sharing. Booleans only — never keys or table names. Revocable by
	// clearing a provider's entry (DBeaver's mandatory first-use consent).
	AIConsent map[string]bool `json:"aiConsent,omitempty"`
	// AICompareModels are the extra models the user compares against the
	// configured one. Model names only: they ride the CURRENT provider's
	// endpoint and key, so a comparison costs no extra configuration.
	AICompareModels []string `json:"aiCompareModels,omitempty"`
	// Favorites are the navigator's bookmarked tables (DBeaver's Favorites):
	// a connection + schema + table triple, so the same table name on two
	// connections stays distinct.
	Favorites []favorite `json:"favorites,omitempty"`
}

// favorite is one bookmarked table.
type favorite struct {
	Conn   string `json:"conn"`
	Schema string `json:"schema,omitempty"`
	Table  string `json:"table"`
}

// editorSession is the serializable shape of the multi-console editor.
type editorSession struct {
	Texts  []string `json:"texts,omitempty"`
	Active int      `json:"active,omitempty"`
}

// frameRect is a gfx.Rect in a JSON-friendly shape (the store cannot import
// the UI package; four floats carry everything the config needs).
type frameRect struct {
	X, Y, W, H float32
}

// engineNames are the engines this client registers drivers for, in dialog
// order. Adding one is: list it here, import its driver package in main.go.
var engineNames = []string{"sqlite", "postgres", "mysql", "mssql"}

// engineLabel moves to engines.go (it names plugin engines too).

// specFor translates a profile (plus the password read on the window thread)
// into the kernel's connection spec. Pool bounds come from the kernel's
// bounded default: an empty PoolConfig means database/sql reads MaxOpen=0 as
// *no limit*, and a UI that opens connections per action would exhaust the
// server's connection allowance. (The built-in SQLite path is the only user.)
func specFor(p connProfile, password string) dbcore.ConnSpec {
	spec := dbcore.ConnSpec{
		Name:     p.Name,
		Kind:     dbcore.DatabaseKind(p.Kind),
		Host:     p.Host,
		Port:     p.Port,
		User:     p.User,
		Password: password,
		Database: p.Database,
		SSLMode:  p.SSLMode,
		Params:   p.paramsMap(),
	}
	spec.ClientCert = p.SSLCert
	spec.ClientKey = p.SSLKey
	spec.RootCert = p.SSLRoot
	if spec.Kind == dbcore.KindSQLite {
		spec.File = p.File
	}
	// Redis's driver reads Params["db"] for the logical database index and
	// ignores ConnSpec.Database (dbcore/redis/spec.go Options). Bridge the
	// dialog's Database box into "db" unless the user set db= explicitly.
	if spec.Kind == dbcore.KindRedis && strings.TrimSpace(spec.Database) != "" {
		if _, explicit := spec.Params["db"]; !explicit {
			if spec.Params == nil {
				spec.Params = map[string]string{}
			}
			spec.Params["db"] = strings.TrimSpace(spec.Database)
		}
	}
	return spec
}

// profileDir is where connections.json lives, per user. Tests override it.
var profileDirOverride string

// profileDirOnce caches the chosen directory: the first call probes the user
// config dir for writability and falls back beside the executable when the
// process token cannot write there (a locked-down AppData, a sandbox, a
// read-only roaming profile). This is the pattern dbstudio uses — a store
// that silently cannot save is worse than one stored in a second location.
var (
	profileDirOnce sync.Once
	profileDirVal  string
	profileDirErr  error
)

func profileDir() (string, error) {
	if profileDirOverride != "" {
		return profileDirOverride, nil
	}
	profileDirOnce.Do(func() {
		base, err := os.UserConfigDir()
		if err == nil && base != "" {
			candidate := filepath.Join(base, "vivastudio")
			if dirWritable(candidate) {
				profileDirVal = candidate
				return
			}
		}
		// Fallback beside the executable: a portable app keeps its state
		// where it lives, which is writable in the cases AppData is not.
		if exe, err := os.Executable(); err == nil {
			candidate := filepath.Join(filepath.Dir(exe), ".vivastudio")
			if dirWritable(candidate) {
				profileDirVal = candidate
				return
			}
		}
		profileDirErr = errors.New("找不到可写的配置目录")
	})
	return profileDirVal, profileDirErr
}

// dirWritable probes a directory by creating and removing a temp file. It
// creates the directory when absent so a fresh install is handled too.
func dirWritable(dir string) bool {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	probe := filepath.Join(dir, ".write-probe-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		return false
	}
	_ = os.Remove(probe)
	return true
}

func profilesPath() (string, error) {
	dir, err := profileDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "connections.json"), nil
}

// profilesLoadFailed records a corrupt config at load. Following dbstudio's
// rule, a broken file must never be silently overwritten: the next save would
// replace every connection with the one just added. The file is archived as
// .corrupt and the save reports the problem until the user fixes it.
var profilesLoadFailed bool

// loadProfiles reads the saved profiles. Missing file = no profiles; a broken
// file must not take the app down, nor be overwritten on the next save.
// A UTF-8 BOM (several Windows editors write one) is tolerated.
func loadProfiles() []connProfile {
	path, err := profilesPath()
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
	var out []connProfile
	if err := json.Unmarshal(data, &out); err != nil {
		profilesLoadFailed = true
		log.Printf("[store] connections.json 解析失败，保存将暂缓：%v", err)
		return nil
	}
	return out
}

// paramsMap parses the profile's Params text into the map the kernel spec
// takes. "k=v, k2=v2" → {"k":"v","k2":"v2"}.
func (p connProfile) paramsMap() map[string]string {
	if p.Params == "" {
		return nil
	}
	out := map[string]string{}
	for _, pair := range strings.Split(p.Params, ",") {
		kv := strings.SplitN(strings.TrimSpace(pair), "=", 2)
		if len(kv) == 2 {
			out[kv[0]] = kv[1]
		}
	}
	return out
}

// saveProfiles writes the connection list to connections.json, then pushes
// the given passwords into the OS secret store. Secret failures are
// non-fatal: the password then lives for the session only. sshPasswords
// mirrors the SSH bastion credentials under "<name>:ssh"; proxyPasswords
// mirrors the proxy's credentials under "<name>:proxy".
func saveProfiles(profiles []connProfile, passwords map[string]string, sshPasswords map[string]string, proxyPasswords map[string]string) []string {
	var warned []string
	// Following dbstudio: a config that failed to parse must never be
	// silently replaced by a fresh list (that would erase every connection).
	// Archive it once and block the save until the user acts.
	if profilesLoadFailed {
		if path, err := profilesPath(); err == nil {
			if raw, err := os.ReadFile(path); err == nil {
				_ = os.WriteFile(path+".corrupt", raw, 0o600)
			}
		}
		profilesLoadFailed = false // archived; do not repeat the copy
		return []string{"无法保存连接配置: connections.json 解析失败，副本已存为 .corrupt，请修复原文件或确认后重建"}
	}
	dir, err := profileDir()
	if err == nil {
		_ = os.MkdirAll(dir, 0o700)
		if data, err := json.MarshalIndent(profiles, "", "  "); err == nil {
			path := filepath.Join(dir, "connections.json")
			if err := atomicWrite(path, data); err != nil {
				log.Printf("[store] saveProfiles atomic failed: %v; trying direct write", err)
				// Fallback: a direct write reaches a file even where a
				// rename into the directory is blocked (locked/ACL). Losing
				// a profile silently is worse than a non-atomic write.
				if err := os.WriteFile(path, data, 0o600); err != nil {
					log.Printf("[store] saveProfiles direct failed: %v", err)
					warned = append(warned, "无法保存连接配置: "+err.Error())
				}
			}
		}
	}
	for name, pw := range passwords {
		if pw == "" {
			continue
		}
		if err := app.StoreSecret(secretService, name, []byte(pw)); err != nil {
			warned = append(warned, name)
		}
	}
	for name, pw := range sshPasswords {
		if pw == "" {
			continue
		}
		if err := app.StoreSecret(secretService, name+":ssh", []byte(pw)); err != nil {
			warned = append(warned, name+" (SSH)")
		}
	}
	for name, pw := range proxyPasswords {
		if pw == "" {
			continue
		}
		if err := app.StoreSecret(secretService, name+":proxy", []byte(pw)); err != nil {
			warned = append(warned, name+" (代理)")
		}
	}
	return warned
}

// atomicWrite replaces a file atomically on every platform. On Windows
// os.Rename refuses to overwrite an existing target, so the destination must
// be removed first. Windows file writes can also hit a transient
// "Access is denied" while Defender scans a just-created file, so the write
// retries briefly before giving up — a profile must never be silently lost.
func atomicWrite(path string, data []byte) error {
	// A unique tmp name avoids two writers colliding on one fixed .tmp path
	// (e.g. a frame report saving settings while a profile is saved).
	tmp := fmt.Sprintf("%s.tmp.%d", path, time.Now().UnixNano())
	defer os.Remove(tmp)
	var writeErr error
	for attempt := 0; attempt < 8; attempt++ {
		writeErr = os.WriteFile(tmp, data, 0o600)
		if writeErr == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if writeErr != nil {
		return fmt.Errorf("write tmp: %w", writeErr)
	}
	if err := os.Rename(tmp, path); err == nil {
		return nil
	}
	// Windows: remove the destination, then retry the rename.
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove target: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename after remove: %w", err)
	}
	return nil
}

// deleteStoredSecret removes a profile's passwords best-effort.
func deleteStoredSecret(name string) {
	_ = app.DeleteSecret(secretService, name)
	_ = app.DeleteSecret(secretService, name+":ssh")
	_ = app.DeleteSecret(secretService, name+":proxy")
}

// loadStoredSecret reads a profile's password on the window thread (the app
// package's secret calls are synchronous and quick).
func loadStoredSecret(name string) string {
	b, err := app.LoadSecret(secretService, name)
	if err != nil {
		return ""
	}
	return string(b)
}

// loadStoredSSHSecret reads a profile's SSH password (the tunnel's bastion
// credential, stored under "<name>:ssh" so the two never collide).
func loadStoredSSHSecret(name string) string {
	b, err := app.LoadSecret(secretService, name+":ssh")
	if err != nil {
		return ""
	}
	return string(b)
}

// loadStoredProxySecret reads a profile's proxy password, stored under
// "<name>:proxy" so it never collides with the database or SSH secrets.
func loadStoredProxySecret(name string) string {
	b, err := app.LoadSecret(secretService, name+":proxy")
	if err != nil {
		return ""
	}
	return string(b)
}

// aiSecretName is where the AI provider's API key lives in the secret store.
// It is app-wide, not per profile: one cloud account serves every connection.
const aiSecretName = "ai-api-key"

// loadAIKey reads the AI provider's API key.
func loadAIKey() string {
	b, err := app.LoadSecret(secretService, aiSecretName)
	if err != nil {
		return ""
	}
	return string(b)
}

// saveAIKey stores (or clears) the AI provider's API key. An empty key
// removes it, so a user can revoke the credential from the settings dialog.
func saveAIKey(key string) error {
	if strings.TrimSpace(key) == "" {
		_ = app.DeleteSecret(secretService, aiSecretName)
		return nil
	}
	return app.StoreSecret(secretService, aiSecretName, []byte(key))
}

// staleTemp cleans the tmp file a crashed save could leave behind. Called
// once at startup; errors are irrelevant.
func staleTemp() {
	if path, err := profilesPath(); err == nil {
		_ = os.Remove(path + ".tmp")
	}
}

// settingsPath is where settings.json lives.
func settingsPath() (string, error) {
	dir, err := profileDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "settings.json"), nil
}

// loadSettings reads the app settings; missing or broken = defaults.
func loadSettings() settings {
	path, err := settingsPath()
	if err != nil {
		return settings{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return settings{}
	}
	data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
	var out settings
	if json.Unmarshal(data, &out) != nil {
		return settings{}
	}
	return out
}

// saveSettings writes the app settings atomically.
func saveSettings(s settings) {
	path, err := settingsPath()
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return
	}
	if err := atomicWrite(path, data); err != nil {
		log.Printf("[store] saveSettings failed: %v", err)
	}
}
