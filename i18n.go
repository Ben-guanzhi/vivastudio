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
	"偏好设置":  {"en": "Preferences"},
	"外观":    {"en": "Appearance"},
	"深色主题":  {"en": "Dark theme"},
	"启动时显示 SQL 高亮视图": {"en": "Show the SQL highlight view on startup"},
	"每页行数":  {"en": "Rows per page"},
	"安全":    {"en": "Safety"},
	"写防护档位":  {"en": "Write guard level"},
	"维护":    {"en": "Maintenance"},
	"目录缓存":  {"en": "Catalog cache"},
	"清除并刷新":  {"en": "Clear & reload"},
	"目录缓存已清除": {"en": "Catalog cache cleared"},
	"无 WHERE 拒绝：不带 WHERE 的写语句直接拒绝执行。": {"en": "Refuse mode: write statements without a WHERE are rejected outright."},
	"会话":    {"en": "Sessions"},
	"连接后查看此数据库的活动会话。": {"en": "Connect to see this database's active sessions."},
	"没有其他活动会话。": {"en": "No other active sessions."},
	"共 %d 个其他会话": {"en": "%d other sessions"},
	"确认结束":  {"en": "Confirm Kill"},
	"结束":    {"en": "Kill"},
	"结束此会话":  {"en": "Kill this session"},
	"结束会话失败":  {"en": "Kill failed"},
	"会话已结束":  {"en": "Session killed"},
	"此引擎不支持结束会话": {"en": "This engine does not support killing sessions"},
	"此引擎不支持会话查看": {"en": "This engine does not support session listing"},
	"数据传输":  {"en": "Data Transfer"},
	"来源":    {"en": "Source"},
	"目标连接":  {"en": "Target connection"},
	"目标表":   {"en": "Target table"},
	"目标表不存在时自动创建（全 TEXT 列，按列名匹配）；整个传输在目标库的一个事务里完成，失败即整体回滚。": {"en": "A missing target table is created automatically (all-TEXT columns, matched by name); the whole transfer runs in one transaction on the target and rolls back on any failure."},
	"最多传输 %d 行": {"en": "Up to %d rows per transfer"},
	"正在传输…":  {"en": "Transferring…"},
	"开始传输":  {"en": "Start Transfer"},
	"传输完成":  {"en": "Transfer complete"},
	"数据传输失败":  {"en": "Transfer failed"},
	"没有可传输的表":  {"en": "No table to transfer"},
	"传输…":   {"en": "Transfer…"},
	"把这张表的数据传输到另一连接的表": {"en": "Copy this table's data to a table on another connection"},
	"没有可写入的数据行":  {"en": "No rows to write"},
	"（已建表）":  {"en": " (table created)"},
	"%d 行 → %s.%s": {"en": "%d rows → %s.%s"},
	"先在数据页签打开一张表": {"en": "Open a table on the Data tab first"},
	"选择目标连接":  {"en": "Choose a target connection"},
	"结构对比":  {"en": "Schema Compare"},
	"数据对比":  {"en": "Data Compare"},
	"右（缓存）":  {"en": "Right (cached)"},
	"右":    {"en": "Right"},
	"表名":    {"en": "table"},
	"按键列（主键；无主键退化为整行）逐行比对，两侧各取前 5000 行。": {"en": "Rows are compared by key columns (primary key; falls back to whole rows), 5000 rows per side."},
	"选好右侧连接后点“对比”。": {"en": "Pick the right connection and press Compare."},
	"左 %d 行 / 右 %d 行 · 仅左 %d · 仅右 %d · 变更 %d · 相同 %d": {"en": "left %d / right %d rows · only-left %d · only-right %d · changed %d · same %d"},
	"（差异已截断）":  {"en": " (diffs truncated)"},
	"两端数据一致。":  {"en": "Both sides match."},
	"值不同":   {"en": "changed"},
	"键列缺失：":  {"en": "Missing key columns: "},
	"键":    {"en": "Keys"},
	"变更列":   {"en": "Changed columns"},
	"左侧行":   {"en": "Left row"},
	"右侧行":   {"en": "Right row"},
	"左：%w":  {"en": "left: %w"},
	"右：%w":  {"en": "right: %w"},
	"选择对比目标连接": {"en": "Choose the connection to compare against"},
	"先选择要对比的表":  {"en": "Choose a table to compare first"},
	"会话视图":  {"en": "Sessions"},
	"锁视图":   {"en": "Locks"},
	"锁监视":   {"en": "Lock Monitor"},
	"没有待处理的锁或阻塞。": {"en": "No pending locks or blocking."},
	"共 %d 条锁记录 · %d 条等待": {"en": "%d lock entries · %d waiting"},
	"等待中":   {"en": "waiting"},
	"已授予":   {"en": "granted"},
	"结束持锁会话会释放其锁并中断该连接的工作；确认前请核对 ID。": {"en": "Killing a lock-holding session releases its locks and interrupts its work; check the ID first."},
	"此引擎不支持锁监视": {"en": "This engine does not support lock monitoring"},
	"编辑单元格…":  {"en": "Edit cell…"},
	"查看单元格全文…":  {"en": "View cell full text…"},
	"复制单元格…":  {"en": "Copy cell…"},
	"在过滤器中使用…":  {"en": "Use in filter…"},
	"批量编辑…":  {"en": "Batch edit…"},
	"选择一个列":  {"en": "Choose a column"},
	"批量编辑":  {"en": "Batch Edit"},
	"对选中的 %d 行，把一列统一改成新值。": {"en": "Set one column to a new value on the %d selected rows."},
	"目标列":   {"en": "Target column"},
	"新值":    {"en": "New value"},
	"每行生成一条按主键定位的 UPDATE；␀ 写作 NULL，数字列写裸数字。成功后自动刷新当前页。": {"en": "Each row gets one PK-keyed UPDATE; ␀ writes NULL, numeric columns take a bare number. The page refreshes on success."},
	"正在执行…":  {"en": "Running…"},
	"批量编辑失败":  {"en": "Batch edit failed"},
	"批量编辑完成":  {"en": "Batch edit complete"},
	"%d 条 UPDATE":  {"en": "%d UPDATE statements"},
	"批量编辑需要表有主键，且浏览列包含主键列": {"en": "Batch edit needs a primary key present in the browsed columns"},
	"浏览列不包含主键列 %s":  {"en": "The browsed columns do not include primary key %s"},
	"先选择目标列":  {"en": "Choose a target column first"},
	"单元格全文":  {"en": "Cell Full Text"},
	"%d 字符":  {"en": "%d characters"},
	"复制全文":  {"en": "Copy all"},
	"已复制全文":  {"en": "Full text copied"},
	"先选中要编辑的行":  {"en": "Select the rows to edit first"},
	"先在网格里选中要编辑的行":  {"en": "Select rows in the grid first"},
	"引擎与插件":  {"en": "Engines & Plugins"},
	"内置引擎，无需插件。":  {"en": "Built-in engine; no plugin needed."},
	"插件已注册：":  {"en": "Plugin registered: "},
	"未注册插件：选它将无法连接。":  {"en": "No plugin registered: connecting will fail."},
	"插件路径":  {"en": "Plugin path"},
	"保存该引擎的插件路径":  {"en": "Save this engine's plugin path"},
	"插件路径已保存":  {"en": "Plugin path saved"},
	"优先级：环境变量 VIVASTUDIO_PLUGIN_<TYPE> > 这里的设置 > 内置插件自动注册。": {"en": "Precedence: the VIVASTUDIO_PLUGIN_<TYPE> environment variable, then this setting, then the bundled plugin."},
	"键空间":  {"en": "Keyspace"},
	"模式":    {"en": "Pattern"},
	"SCAN":  {"en": "SCAN"},
	"本页 %d 个键":  {"en": "%d keys on this page"},
	"没有匹配的键。":  {"en": "No matching keys."},
	"点击一个键查看它的值。":  {"en": "Click a key to view its value."},
	"重命名":   {"en": "Rename"},
	"TTL":   {"en": "TTL"},
	"确认删除":  {"en": "Confirm Delete"},
	"删除选中的键（两段确认）":  {"en": "Delete the selected key (two-step confirm)"},
	"string": {"en": "string"},
	"（已截断，完整大小 %d）":  {"en": " (truncated, full size %d)"},
	" · %d 项":  {"en": " · %d items"},
	" · %d 字段":  {"en": " · %d fields"},
	" · %d 条":  {"en": " · %d entries"},
	"hash":  {"en": "hash"},
	"stream":  {"en": "stream"},
	"键不存在（可能已过期或被删除）。":  {"en": "The key does not exist (expired or deleted)."},
	"成员":    {"en": "Member"},
	"分数":    {"en": "Score"},
	"字段":    {"en": "Field"},
	"值":    {"en": "Value"},
	"字符串":   {"en": "string"},
	"列表":    {"en": "list"},
	"集合":    {"en": "set"},
	"有序集合":  {"en": "zset"},
	"哈希":    {"en": "hash"},
	"流":    {"en": "stream"},
	"无":    {"en": "none"},
	"重命名键":  {"en": "Rename Key"},
	"原键名：":  {"en": "Original key: "},
	"新键名":   {"en": "new name"},
	"TTL 必须是整数秒":  {"en": "TTL must be an integer number of seconds"},
	"设置 TTL":  {"en": "Set TTL"},
	"键：":    {"en": "Key: "},
	"TTL（秒）":  {"en": "TTL (seconds)"},
	"秒":    {"en": "seconds"},
	"0 或负数 = 持久化（移除过期时间）。":  {"en": "0 or negative = persist (remove expiry)."},
	"键已删除":  {"en": "Key deleted"},
	"键已重命名":  {"en": "Key renamed"},
	"TTL 已更新":  {"en": "TTL updated"},
	"键操作失败":  {"en": "Key operation failed"},
	"此驱动不支持键管理":  {"en": "This driver does not support key administration"},
	"编辑值":    {"en": "Edit Value"},
	"元素写入失败":  {"en": "Element write failed"},
	"元素已更新":  {"en": "Element updated"},
	"元素删除失败":  {"en": "Element delete failed"},
	"元素已删除":  {"en": "Element deleted"},
	"添加失败":   {"en": "Add failed"},
	"已添加":    {"en": "Added"},
	"按索引覆盖此项":  {"en": "Overwrite this item by index"},
	"编辑分数":   {"en": "Edit Score"},
	"编辑字段值":  {"en": "Edit Field Value"},
	"＋ 成员":   {"en": "＋ Member"},
	"＋ 字段":   {"en": "＋ Field"},
	"＋ 添加":   {"en": "＋ Add"},
	"删除此元素（两段确认）":  {"en": "Delete this element (two-step confirm)"},
	"编辑元素":   {"en": "Edit Element"},
	"添加元素":   {"en": "Add Element"},
	"字段名":    {"en": "Field Name"},
	"ID":    {"en": "ID"},
	"字段用 name=value 描述，逗号分隔；解析失败的项会被跳过。":  {"en": "Fields are described as name=value, comma-separated; unparsable pairs are skipped."},
	"标识：":   {"en": "Identity: "},
	"值不能为空":  {"en": "Value cannot be empty"},
	"命令控制台":  {"en": "Command Console"},
	"清空历史":   {"en": "Clear History"},
	"命令":    {"en": "Command"},
	"执行":    {"en": "Execute"},
	"命令为空":   {"en": "The command is empty"},
	"%s 当前连接没有 KV 能力":  {"en": "%s: this connection has no KV capability"},
	"KV 引擎没有关系目录；键空间请在「键」页浏览。":  {"en": "A KV engine has no relational catalog; browse the keyspace on the Keys tab."},
	"结束会话会中断该连接正在执行的工作；确认前请核对 ID 与语句。": {"en": "Killing a session interrupts whatever it is running; check the ID and statement before confirming."},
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
