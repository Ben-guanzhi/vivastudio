package main

// driverparams.go — the driver-property editor's pure logic (the Go analogue
// of DBeaver's JDBC properties tab): named driver options a user can add to a
// connection without touching JSON.
//
// The storage format is the profile's existing Params string ("k=v" pairs,
// comma-separated) — this file only makes it editable, and documents the
// options the bundled drivers actually read.

import (
	"fmt"
	"sort"
	"strings"
)

// parseParamsText reads the profile's Params text into pairs, preserving
// order and tolerating malformed entries: a fragment without "=" is reported
// rather than dropped, because silently eating a user's setting is how a
// connection stops working for a reason nobody can see.
func parseParamsText(text string) ([]paramPair, error) {
	var out []paramPair
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil
	}
	for _, pair := range strings.Split(text, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, fmt.Errorf("参数 %q 缺少 '='", pair)
		}
		k = strings.TrimSpace(k)
		if k == "" {
			return nil, fmt.Errorf("参数 %q 缺少名字", pair)
		}
		out = append(out, paramPair{Key: k, Value: v})
	}
	return out, nil
}

// paramPair is one driver property.
type paramPair struct {
	Key   string
	Value string
}

// serializeParamsText renders pairs back into the profile's storage form. The
// value is used verbatim: an "=" inside a value survives (Cut only splits on
// the first), and a comma inside a value would break the format, so it is
// rejected rather than stored into a profile that cannot round-trip.
func serializeParamsText(pairs []paramPair) (string, error) {
	var parts []string
	for _, p := range pairs {
		k := strings.TrimSpace(p.Key)
		if k == "" {
			return "", fmt.Errorf("参数名不能为空")
		}
		if strings.Contains(p.Value, ",") {
			return "", fmt.Errorf("参数 %s 的值不能包含逗号（存储格式以逗号分隔）", k)
		}
		parts = append(parts, k+"="+p.Value)
	}
	return strings.Join(parts, ","), nil
}

// sortParams orders pairs by key for display. The storage order is the user's
// (it round-trips), but an editor that shows the same list in a different
// order every open looks broken.
func sortParams(pairs []paramPair) []paramPair {
	out := append([]paramPair(nil), pairs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// driverParamDoc is one documented property: what the option means and which
// engines read it. The editor shows these as hints; anything undocumented is
// still accepted, because the drivers grow options faster than this table.
type driverParamDoc struct {
	Key     string
	Engines string
	Note    string
}

// documentedParams is the short list worth naming in the UI. It is the
// options the bundled drivers genuinely read (from their own DSN builders in
// dbcore), not an exhaustive catalogue.
var documentedParams = []driverParamDoc{
	{Key: "connect_timeout", Engines: "PostgreSQL", Note: "连接超时（秒）"},
	{Key: "application_name", Engines: "PostgreSQL", Note: "服务器端显示的客户端名"},
	{Key: "search_path", Engines: "PostgreSQL", Note: "默认 schema 搜索路径"},
	{Key: "connectionAttributes", Engines: "MySQL", Note: "服务器端显示的客户端名"},
	{Key: "charset", Engines: "MySQL", Note: "连接字符集"},
	{Key: "collation", Engines: "MySQL", Note: "排序规则"},
	{Key: "readTimeout", Engines: "MySQL", Note: "读超时"},
	{Key: "writeTimeout", Engines: "MySQL", Note: "写超时"},
	{Key: "connection timeout", Engines: "SQL Server", Note: "连接超时（秒）"},
	{Key: "app name", Engines: "SQL Server", Note: "服务器端显示的客户端名"},
	{Key: "PROGRAM", Engines: "Oracle", Note: "服务器端显示的客户端名"},
	{Key: "schema", Engines: "Trino", Note: "连接的默认 schema"},
	{Key: "dial_timeout", Engines: "ClickHouse", Note: "连接超时"},
	{Key: "compress", Engines: "ClickHouse", Note: "块压缩"},
}

// paramDocOf returns the documentation for a key, or a note that says the
// driver decides — an undocumented option is not an invalid one.
func paramDocOf(key string) (driverParamDoc, bool) {
	for _, d := range documentedParams {
		if strings.EqualFold(d.Key, key) {
			return d, true
		}
	}
	return driverParamDoc{Note: tr("驱动自定义参数，由对应 Go 驱动解释。")}, false
}
