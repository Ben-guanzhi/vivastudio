package main

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestTranslationCoverage guards the i18n table: a Chinese string literal that
// is shown to the user but has no English entry is a coverage gap. This test
// scans the source files that own the UI chrome and reports unwrapped or
// untranslated literals. It intentionally focuses on files whose strings are
// user-visible; pure logic/protocol files are excluded.
//
// 2026-12-17：清单提取成 translationCoverageFiles()，让这个函数的读者一眼
// 能看全「门禁到底扫哪些文件」——它曾与另一条（后来删除的）门禁共用一份清单。
func TestTranslationCoverage(t *testing.T) {
	files := translationCoverageFiles()
	// Match a Go double-quoted literal, then keep the ones with CJK.
	literal := regexp.MustCompile(`"([^"\\]*(?:\\.[^"\\]*)*)"`)
	cjk := regexp.MustCompile(`[\x{4e00}-\x{9fff}]`)
	// A format string's % verbs are kept by tr, so a translated key is the
	// literal itself; verify every CJK literal is either a dictionary key or
	// appears immediately after tr( (already wrapped, key still required).
	missing := map[string]bool{}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read %s: %v", file, err)
		}
		// 2026-12-17：注释里出现的引号也会被上面的正则当成字面量（例如
		// comment.go 的注释里举了个测试夹具 `"订单表: it's tricky"`）。
		// 不剥注释就会把「文档举例」误判成「缺词条的界面文案」，逼着人把
		// 夹具样例塞进词典——那是假绿的反面。先按 Go 注释语法剥掉行注释与
		// 块注释，再扫字面量。
		for _, m := range literal.FindAllStringSubmatch(stripGoComments(string(data)), -1) {
			// Unquote so the key matches the runtime string (escapes like
			// backslashes must not be compared literally).
			decoded, err := strconv.Unquote(m[0])
			if err != nil {
				continue
			}
			s := decoded
			// 空字面量不是文案（正则会把 "" 也匹配进来）。
			if s == "" {
				continue
			}
			if !cjk.MatchString(s) {
				continue
			}
			if _, ok := translations[s]; !ok {
				missing[s] = true
			}
		}
	}
	if len(missing) == 0 {
		return
	}
	// Report a bounded sample so a regression is actionable.
	var sample []string
	for s := range missing {
		if len(sample) < 25 {
			sample = append(sample, s)
		}
	}
	t.Errorf("%d CJK literals lack a translation entry; sample: %s",
		len(missing), strings.Join(sample, " | "))
}

// translationCoverageFiles is the single source of truth for "which files the
// UI-text gates scan". Both TestTranslationCoverage (does every literal have an
// entry?) and TestUILiteralsAreWrappedInTr (is the entry actually used?) read
// this list; two copies would drift.
func translationCoverageFiles() []string {
	return []string{
		"layout.go", "page.go", "app.go",
		"designer_ui.go", "multiexport.go", "virtualfk_ui.go",
		"er_ui.go", "search_ui.go", "scripts_ui.go", "diff_ui.go",
		"plan_ui.go", "sqleditor.go", "params_ui.go", "prefs_ui.go",
		"sessions_ui.go", "transfer_ui.go", "kv_ui.go", "tree.go", "ddlgen.go", "findbar_ui.go", "monitor_ui.go",
		"isolation.go", "partition_ui.go", "buildinfo.go", "exportlimit.go", "gridpaste.go", "mockdata.go", "mock_ui.go", "grants_tab.go", "maintenance.go", "plan_cmp.go", "plan_diff.go", "vqb_ui.go", "ai.go", "ai_ui.go", "blob_ui.go", "blobhex.go", "create_table_ui.go", "erforce.go", "databases.go", "databases_ui.go", "plugincatalog.go", "plugindl.go", "plugindl_ui.go", "sslcert_test.go", "exportcolumns.go", "blobimage.go", "connectdiag.go", "vqbcanvas.go", "vqbcanvas_ui.go", "aiprovider.go", "exportqueue.go", "tasks_ui.go", "renametable.go", "renametable_ui.go", "driverparams.go", "driverparams_ui.go", "sqldiag.go", "semanticcomplete.go", "syncdb.go", "syncdb_ui.go", "gridbind.go", "sqlexport.go", "diagnostics.go",
		"plugintrust.go", "capabilities.go",
		// 2026-12-26：app.go 按域拆成 15 个文件（evolution-plan-2 C1）。这份清单是
		// 包含式的：新文件不登记，搬进去的文案就掉出门禁的视野，而测试照样是绿的——
		// 拆分当时实测过，未登记的 14 个带文案文件让这条检查「无感通过」。
		"app_effects.go", "app_model.go", "app_init.go", "app_adopt.go",
		"app_connect.go", "app_console.go", "app_run.go", "app_browse.go",
		"app_grid.go", "app_datatools.go", "app_kv.go", "app_sessions.go",
		"app_complete.go", "app_io.go", "app_prefs.go",
		// 市场专项：信任包与签名链的错误文案同样上屏（m.plugErr / toast），
		// 它们此前不在覆盖清单里——登记一条文案而不登记文件，下次改文案仍会漏。
		"plugincatalog_attestation.go", "plugincatalog_signature.go",
		// M12 第一批（2026-12-17）：这 19 个文件里的 CJK 字面量**已经全部**
		// 有词条（逐个核对过 missing=0），只是从未纳入门禁——等于没人保证
		// 它们将来不会被改坏。入清单是零风险的：同一条检查立刻生效，
		// 且当前就是绿的。
		"highlight.go", "sessions.go", "aiprivacy_ui.go", "aicompare_ui.go",
		"vqbdrag.go", "runpanel_ui.go", "aicommand.go", "aioptimize.go",
		"gridsource.go", "aiprivacy.go", "plan_cmp_effect.go", "aihistory.go",
		"editor_tools.go", "aicontext.go", "metacache.go", "errloc.go",
		"favorites.go", "history.go", "editorfont.go",
		// M12 第二批（2026-12-17）：索引/外键/CHECK/注释/建表/ER 导出/模板/
		// 连接存储等编辑器的文案，本轮补齐词条后入清单。
		"indexfk_ui.go", "batchedit_ui.go", "checkfk_ui.go", "comment_ui.go",
		"aicompare.go", "er_export.go", "joinhint.go", "user_templates.go",
		"checkfk.go", "virtualfk.go", "vqb.go", "sqoutline.go", "enumsrc.go",
		"airetry.go", "store.go", "engines.go", "indexfk.go", "createtable.go",
		// M12 第三批（2026-12-17）：快捷键名、SSH 错误、表设计器预览、注释编辑器。
		"shortcuts.go", "ssh.go", "designer.go", "comment.go",
		// M12 第四批（2026-12-17）：代理隧道与 VQB 反向解析的错误文案。
		"proxy.go", "vqbparse.go",
		// M12 第五批（2026-12-17）：导入格式解析错误 + 监控指标标签。
		// monitor.go 的指标标签正是上批「直接上屏不经 tr()」点名的例子。
		"importfmt.go", "monitor.go",
		// M12 第六批（2026-12-17）：连接层错误、CSV 导入、市场授权/结算面板。
		"db.go", "market30.go",
		// 2026-12-26：阶段 4 的会话模式提示全部走 tr() 后入清单。
		// aifix.go 的中文是发给 LLM 的 prompt 模板而非 UI 文案，不纳入字典门禁。
		"sessionscope.go", "sshknownhosts.go",
	}
}

// stripGoComments 去掉 Go 源码里的行注释与块注释，保留字符串字面量原样。
// 只服务于上面的覆盖检查：它必须区分「注释里的引号」与「代码里的字面量」，
// 否则注释中举例的字符串会被误判成缺词条。
//
// 处理顺序按字符走：遇到 // 跳到行尾；遇到 /* 跳到 */；遇到 " 或 ` 进入
// 字符串并把内容原样复制（转义的双引号不会提前结束字符串）。
func stripGoComments(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	inLine, inBlock := false, false
	var quote byte // '"' or '`' while inside a literal; 0 otherwise
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case inLine:
			if c == '\n' {
				inLine = false
				b.WriteByte(c)
			}
		case inBlock:
			if c == '*' && i+1 < len(src) && src[i+1] == '/' {
				inBlock = false
				i++
			}
		case quote != 0:
			b.WriteByte(c)
			if quote != '`' && c == '\\' && i+1 < len(src) {
				// 转义序列整体复制，避免 \" 提前结束字符串。
				i++
				b.WriteByte(src[i])
				continue
			}
			if c == quote {
				quote = 0
			}
		default:
			switch {
			case c == '/' && i+1 < len(src) && src[i+1] == '/':
				inLine = true
				i++
			case c == '/' && i+1 < len(src) && src[i+1] == '*':
				inBlock = true
				i++
			case c == '"' || c == '`':
				quote = c
				b.WriteByte(c)
			default:
				b.WriteByte(c)
			}
		}
	}
	return b.String()
}

// TestStripGoComments 是上面那把「剥注释」手术的自测：它是覆盖门禁的
// 前置过滤器，错一点就会让真正的漏网文案躲过检查（假绿）或让注释里的
// 举例被当成文案（假红）。两个方向都要钉住。
func TestStripGoComments(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "行注释被剥掉，注释里的引号不参与扫描",
			in:   "x := tr(\"真文案\")\n// 举例 \"夹具样例\" 到这里\n",
			want: "x := tr(\"真文案\")\n\n",
		},
		{
			name: "块注释被剥掉",
			in:   "a := 1 /* \"不该出现\" */ b := 2\n",
			want: "a := 1  b := 2\n",
		},
		{
			name: "字符串里的 // 不是注释",
			in:   `u := "http://example.test/x" // 尾部注释`,
			want: `u := "http://example.test/x" `,
		},
		{
			name: "转义的双引号不会提前结束字符串",
			in:   `s := "a\"b" + tr("后续")`,
			want: `s := "a\"b" + tr("后续")`,
		},
		{
			name: "原始字符串（反引号）里的注释符号原样保留",
			in:   "q := `SELECT 1 -- 不是注释`",
			want: "q := `SELECT 1 -- 不是注释`",
		},
		{
			name: "行注释里的 /* 不会开启块注释",
			in:   "// 这里写 /* 只是文字\nvar a = 1\n",
			want: "\nvar a = 1\n",
		},
	}
	for _, tc := range cases {
		if got := stripGoComments(tc.in); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}
