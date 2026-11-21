package main

// i18n.go — a small, dependency-free translation layer. The source language is
// Chinese (the strings the code was written with). A language code selects a
// dictionary; tr() looks up the Chinese source string and falls back to itself
// when no translation exists, so an incomplete dictionary never blanks a page.
//
// Scope: the frequently seen chrome — tab names, toolbar actions, dialog
// buttons and status words. Domain strings (SQL, engine names, error text from
// drivers) stay verbatim: translating those would be misleading.

// uiLang is the active language, set from settings at startup.
var uiLang = "zh"

// languages lists the selectable codes and their display names.
var languages = []struct{ Code, Label string }{
	{"zh", "中文"},
	{"en", "English"},
}

// catalog is source-text -> {lang -> translation}.
var translations = map[string]map[string]string{
	// tab strip
	"SQL":    {"en": "SQL"},
	"数据":     {"en": "Data"},
	"结构":     {"en": "Structure"},
	"ER 图":   {"en": "ER Diagram"},
	"计划":     {"en": "Plan"},
	"搜索":     {"en": "Search"},
	"脚本":     {"en": "Scripts"},
	"对比":     {"en": "Compare"},
	"历史":     {"en": "History"},
	"关于":     {"en": "About"},
	// toolbar / common actions
	"连接…":   {"en": "Connect…"},
	"断开":     {"en": "Disconnect"},
	"运行":     {"en": "Run"},
	"执行当前":  {"en": "Run Current"},
	"停止":     {"en": "Stop"},
	"计划按钮":  {"en": "Explain"},
	"补全":     {"en": "Complete"},
	"复制":     {"en": "Copy"},
	"导出":     {"en": "Export"},
	"格式化":   {"en": "Format"},
	"高亮":     {"en": "Highlight"},
	"隐藏高亮":  {"en": "Hide Highlight"},
	"自动提交":  {"en": "Auto Commit"},
	"手动提交":  {"en": "Manual Commit"},
	"提交":     {"en": "Commit"},
	"回滚":     {"en": "Rollback"},
	"取消":     {"en": "Cancel"},
	"关闭":     {"en": "Close"},
	"删除":     {"en": "Delete"},
	"刷新":     {"en": "Refresh"},
	"保存":     {"en": "Save"},
	"设计":     {"en": "Design"},
	"添加":     {"en": "Add"},
	"确定":     {"en": "OK"},
	"新建":     {"en": "New"},
	"另存":     {"en": "Save As"},
	"清缓存":   {"en": "Clear Cache"},
	"测试连接":  {"en": "Test Connection"},
	"保存并连接": {"en": "Save & Connect"},
	"选择文件…": {"en": "Choose File…"},
	"选择目录…": {"en": "Choose Folder…"},
	// navigator / panel titles
	"连接":   {"en": "Connections"},
	"对象":   {"en": "Objects"},
	"结果":   {"en": "Results"},
	"已连接":  {"en": "Connected"},
	"未连接":  {"en": "Not connected"},
	"读取目录…": {"en": "Loading catalog…"},
	"没有可导出的结果": {"en": "No result to export"},
	"导出完成": {"en": "Export complete"},
	"导入完成": {"en": "Import complete"},
	"连接失败": {"en": "Connection failed"},
	"目录读取失败": {"en": "Catalog load failed"},
	// data pane
	"上一页":   {"en": "Previous"},
	"下一页":   {"en": "Next"},
	"每页":    {"en": "Rows / page"},
	"过滤列":   {"en": "Filter column"},
	"应用":    {"en": "Apply"},
	"导入 CSV": {"en": "Import CSV"},
	"行":     {"en": "rows"},
	"已过滤":  {"en": "filtered"},
	// structure sub-tabs
	"属性":    {"en": "Properties"},
	"索引":    {"en": "Indexes"},
	"外键":    {"en": "Foreign Keys"},
	"触发器":   {"en": "Triggers"},
	// dialogs
	"确认执行":  {"en": "Confirm Execution"},
	"新连接":   {"en": "New Connection"},
	"编辑连接":  {"en": "Edit Connection"},
	"名称":    {"en": "Name"},
	"引擎":    {"en": "Engine"},
	"主机":    {"en": "Host"},
	"端口":    {"en": "Port"},
	"数据库":   {"en": "Database"},
	"用户":    {"en": "User"},
	"密码":    {"en": "Password"},
	"文件夹":   {"en": "Folder"},
	"语言":    {"en": "Language"},
	"主题":    {"en": "Theme"},
	"写防护":   {"en": "Guard"},
	"结果集":   {"en": "Results"},
	"改列名/类型/默认值，或加列；下方是实时 DDL 预览，确认后执行。": {"en": "Edit column names/types/defaults or add columns; the DDL preview below updates live and runs after confirmation."},
	"确认执行以上 DDL？此操作会修改数据库结构。": {"en": "Run the DDL above? This changes the database schema."},
	"正在执行 DDL…": {"en": "Running DDL…"},
	"执行 DDL":  {"en": "Run DDL"},
	"把以上 DDL 发送到当前连接": {"en": "Send the DDL above to the current connection"},
	"没有可执行的 DDL": {"en": "No executable DDL"},
	"DDL 已执行": {"en": "DDL executed"},
	"DDL 执行失败": {"en": "DDL failed"},
	"%d 条语句":  {"en": "%d statements"},
	"查询参数":  {"en": "Query Parameters"},
	"这条语句包含命名参数（:name），填写后执行；值按文本绑定，不会拼进 SQL。": {"en": "This statement uses named parameters (:name). Fill them in to run; values bind as text, never spliced into SQL."},
	"支持 :name 形式；@var / $var / ? 与 PostgreSQL 的 :: 保持原样。": {"en": "Only :name binds; @var / $var / ? and PostgreSQL's :: stay verbatim."},
	"参数值":   {"en": "value"},
	"没有识别到参数。": {"en": "No parameters detected."},
	"选择数据文件": {"en": "Choose a data file"},
	"数据文件":   {"en": "Data files"},
	"先选择数据文件": {"en": "Choose a data file first"},
	"导入数据":   {"en": "Import Data"},
	"支持 CSV / Excel(XLSX) / JSON / XML；按扩展名自动识别。": {"en": "Supports CSV / Excel (XLSX) / JSON / XML; detected by file extension."},
	"把 CSV / Excel / JSON / XML 文件导入一张表": {"en": "Import a CSV / Excel / JSON / XML file into a table"},
	"C:\\data\\app.db（空 = :memory:）": {"en": "C:\\data\\app.db (empty = :memory:)"},
}

// tr translates one source (Chinese) string into the active language, falling
// back to the source when the language is the source or no entry exists.
func tr(source string) string {
	if uiLang == "zh" || uiLang == "" {
		return source
	}
	if dict, ok := translations[source]; ok {
		if v, ok := dict[uiLang]; ok && v != "" {
			return v
		}
	}
	return source
}

// setLanguage validates and applies a language code, persisting via settings
// at the caller (so this function stays pure and testable).
func setLanguage(code string) bool {
	for _, l := range languages {
		if l.Code == code {
			uiLang = code
			return true
		}
	}
	return false
}

// languageLabel returns the display name for a code.
func languageLabel(code string) string {
	for _, l := range languages {
		if l.Code == code {
			return l.Label
		}
	}
	return code
}

// languageCodes returns the selectable codes (ui.Select needs a []string).
func languageCodes() []string {
	out := make([]string, 0, len(languages))
	for _, l := range languages {
		out = append(out, l.Code)
	}
	return out
}
