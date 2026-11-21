package main

import (
	"strings"
	"testing"
)

// hlText 返回 token 覆盖的原文片段。
func hlText(sql string, t sqlToken) string { return sql[t.Start:t.End] }

// hlKindAt 返回包含字节 offset 的 token 种类；找不到时返回 -1。
func hlKindAt(sql string, toks []sqlToken, offset int) int {
	for _, t := range toks {
		if offset >= t.Start && offset < t.End {
			return t.Kind
		}
	}
	return -1
}

// hlAssertCoverage 验证 token 序列有序、无缝、无重叠且覆盖整个输入。
func hlAssertCoverage(t *testing.T, sql string, toks []sqlToken) {
	t.Helper()
	if len(toks) == 0 {
		if len(sql) != 0 {
			t.Fatalf("空 token 序列但输入非空: %q", sql)
		}
		return
	}
	if toks[0].Start != 0 {
		t.Fatalf("首个 token 未从 0 开始: %+v", toks[0])
	}
	var b strings.Builder
	prevEnd := 0
	for i, tk := range toks {
		if tk.Start != prevEnd {
			t.Fatalf("token %d 不连续: want start %d, got %d (%q)", i, prevEnd, tk.Start, hlText(sql, tk))
		}
		if tk.Start < 0 || tk.End > len(sql) || tk.Start >= tk.End {
			t.Fatalf("token %d 区间非法: %+v (len=%d)", i, tk, len(sql))
		}
		if i > 0 && toks[i-1].Kind == tk.Kind && toks[i-1].End == tk.Start {
			t.Fatalf("相邻的同类 token 未合并: %+v, %+v", toks[i-1], tk)
		}
		b.WriteString(hlText(sql, tk))
		prevEnd = tk.End
	}
	if prevEnd != len(sql) {
		t.Fatalf("token 未覆盖全部输入: end=%d, len=%d", prevEnd, len(sql))
	}
	if got := b.String(); got != sql {
		t.Fatalf("token 拼接结果与原文不一致:\ngot  %q\nwant %q", got, sql)
	}
}

func TestTokenizeSQLKeywordBoundary(t *testing.T) {
	sql := "SELECT selected SELECTED sSELECT select_ select1 _select select$"
	toks := tokenizeSQL(sql)
	hlAssertCoverage(t, sql, toks)

	checks := []struct {
		word string
		kind int
	}{
		{"SELECT", tokKeyword},
		{"selected", tokPlain},
		{"SELECTED", tokPlain},
		{"sSELECT", tokPlain},
		{"select_", tokPlain},
		{"select1", tokPlain},
		{"_select", tokPlain},
		{"select$", tokPlain}, // $ 属于标识符字符
	}
	rest := sql
	for _, c := range checks {
		idx := strings.Index(rest, c.word)
		if idx < 0 {
			t.Fatalf("找不到片段 %q", c.word)
		}
		offset := len(sql) - len(rest) + idx
		if got := hlKindAt(sql, toks, offset); got != c.kind {
			t.Errorf("%q 的种类 = %d, want %d", c.word, got, c.kind)
		}
		rest = rest[idx+len(c.word):]
	}
}

func TestTokenizeSQLKeywordCaseInsensitive(t *testing.T) {
	for _, word := range []string{"Select", "sElEcT", "select", "SELECT"} {
		sql := word + " x"
		toks := tokenizeSQL(sql)
		hlAssertCoverage(t, sql, toks)
		if got := hlKindAt(sql, toks, 0); got != tokKeyword {
			t.Errorf("%q 未被识别为关键字, kind=%d", word, got)
		}
	}
}

func TestTokenizeSQLAllRequiredKeywords(t *testing.T) {
	keywords := strings.Fields(`
		SELECT FROM WHERE INSERT INTO VALUES UPDATE SET DELETE CREATE
		TABLE VIEW INDEX ALTER DROP ADD COLUMN PRIMARY KEY FOREIGN
		REFERENCES UNIQUE NOT NULL DEFAULT AND OR ORDER BY GROUP
		HAVING LIMIT OFFSET JOIN LEFT RIGHT INNER OUTER FULL ON AS
		DISTINCT COUNT SUM AVG MIN MAX CASE WHEN THEN ELSE END UNION
		ALL WITH RETURNING ASC DESC IS IN LIKE BETWEEN EXISTS
		TRANSACTION BEGIN COMMIT ROLLBACK GRANT REVOKE TRUNCATE
		REPLACE MERGE INT INTEGER TEXT VARCHAR CHAR DECIMAL NUMERIC
		DATE TIME TIMESTAMP BOOLEAN BLOB CLOB JSON TRUE FALSE`)
	for _, kw := range keywords {
		sql := " " + kw + " "
		toks := tokenizeSQL(sql)
		if got := hlKindAt(sql, toks, 1); got != tokKeyword {
			t.Errorf("关键字 %q 未被识别, kind=%d", kw, got)
		}
	}
}

func TestTokenizeSQLStringsAndEscapes(t *testing.T) {
	cases := []struct {
		name string
		sql  string
	}{
		{"单引号", "'SELECT * FROM t'"},
		{"单引号转义", "'it''s SELECT'"},
		{"双引号标识符", `"SELECT""x"`},
		{"反引号标识符", "`SELECT col`"},
		{"方括号标识符", "[SELECT col]"},
		{"方括号转义", "[a]]SELECT]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sql := c.sql
			toks := tokenizeSQL(sql)
			hlAssertCoverage(t, sql, toks)
			if len(toks) != 1 || toks[0].Kind != tokString {
				t.Fatalf("期望单个字符串 token, got %+v", toks)
			}
			if got := hlText(sql, toks[0]); got != sql {
				t.Fatalf("字符串 token 未覆盖整个字面量: got %q", got)
			}
		})
	}
}

func TestTokenizeSQLFakeKeywordsInStringsAndComments(t *testing.T) {
	cases := []struct {
		name string
		sql  string
	}{
		{"单引号字符串", "'SELECT FROM WHERE'"},
		{"双引号标识符", `"SELECT FROM"`},
		{"反引号标识符", "`SELECT FROM`"},
		{"方括号标识符", "[SELECT FROM]"},
		{"行注释", "-- SELECT FROM WHERE"},
		{"MySQL 行注释", "# SELECT FROM WHERE"},
		{"块注释", "/* SELECT FROM\nWHERE */"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sql := c.sql
			toks := tokenizeSQL(sql)
			hlAssertCoverage(t, sql, toks)
			offset := strings.Index(sql, "SELECT")
			if got := hlKindAt(sql, toks, offset); got != tokString && got != tokComment {
				t.Errorf("假关键字 SELECT 被着色为 kind=%d", got)
			}
			for _, kw := range []string{"FROM", "WHERE"} {
				if k := strings.Index(sql, kw); k >= 0 {
					if got := hlKindAt(sql, toks, k); got != tokString && got != tokComment {
						t.Errorf("假关键字 %s 被着色为 kind=%d", kw, got)
					}
				}
			}
		})
	}
}

func TestTokenizeSQLComments(t *testing.T) {
	cases := []struct {
		name      string
		sql       string
		wantKinds []int
	}{
		{"行注释止于换行", "-- c\nSELECT", []int{tokComment, tokPlain, tokKeyword}},
		{"行注释止于回车", "-- c\rSELECT", []int{tokComment, tokPlain, tokKeyword}},
		{"井号注释止于换行", "# c\nSELECT", []int{tokComment, tokPlain, tokKeyword}},
		{"块注释单行", "/* c */ SELECT", []int{tokComment, tokPlain, tokKeyword}},
		{"块注释跨行", "/* a\nb */ SELECT", []int{tokComment, tokPlain, tokKeyword}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			toks := tokenizeSQL(c.sql)
			hlAssertCoverage(t, c.sql, toks)
			if len(toks) != len(c.wantKinds) {
				t.Fatalf("token 数 = %d, want %d: %+v", len(toks), len(c.wantKinds), toks)
			}
			for i, want := range c.wantKinds {
				if toks[i].Kind != want {
					t.Errorf("token %d kind=%d, want %d (%q)", i, toks[i].Kind, want, hlText(c.sql, toks[i]))
				}
			}
		})
	}
}

func TestTokenizeSQLNumbers(t *testing.T) {
	cases := []struct {
		text string
		kind int
	}{
		{"0", tokNumber},
		{"12345", tokNumber},
		{"1.5", tokNumber},
		{"0.25", tokNumber},
		{"1e10", tokNumber},
		{"1E10", tokNumber},
		{"1e+10", tokNumber},
		{"1.2e-3", tokNumber},
		{"0xFF", tokNumber},
		{"0x1a2B", tokNumber},
		{"0X0", tokNumber},
	}
	for _, c := range cases {
		sql := "x " + c.text + " y"
		toks := tokenizeSQL(sql)
		hlAssertCoverage(t, sql, toks)
		offset := strings.Index(sql, c.text)
		if got := hlKindAt(sql, toks, offset); got != c.kind {
			t.Errorf("数字 %q 的 kind=%d, want %d", c.text, got, c.kind)
		}
		// 数字整体应落在同一个 token 内。
		for i := 0; i < len(c.text); i++ {
			if got := hlKindAt(sql, toks, offset+i); got != c.kind {
				t.Errorf("数字 %q 第 %d 字节 kind=%d", c.text, i, got)
			}
		}
	}
}

func TestTokenizeSQLVariables(t *testing.T) {
	cases := []struct {
		name string
		sql  string
	}{
		{"冒号参数", ":name"},
		{"AT 变量", "@user_id"},
		{"AT AT 变量", "@@version"},
		{"美元变量", "$1"},
		{"美元标识符", "$count"},
		{"问号占位符", "?"},
		{"问号后接字符", "?,"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sql := c.sql
			toks := tokenizeSQL(sql)
			hlAssertCoverage(t, sql, toks)
			if got := hlKindAt(sql, toks, 0); got != tokVariable {
				t.Errorf("%q 未被识别为变量, kind=%d", sql, got)
			}
		})
	}
}

func TestTokenizeSQLMergesAdjacentSameKind(t *testing.T) {
	sql := "abc def 123"
	toks := tokenizeSQL(sql)
	hlAssertCoverage(t, sql, toks)
	// "abc def " 全为 tokPlain，连续合并；"123" 为 tokNumber。
	if len(toks) != 2 {
		t.Fatalf("期望 2 个 token, got %+v", toks)
	}
	if toks[0].Kind != tokPlain || hlText(sql, toks[0]) != "abc def " {
		t.Errorf("第一个 token = (%d, %q)", toks[0].Kind, hlText(sql, toks[0]))
	}
	if toks[1].Kind != tokNumber || hlText(sql, toks[1]) != "123" {
		t.Errorf("第二个 token = (%d, %q)", toks[1].Kind, hlText(sql, toks[1]))
	}
}

func TestTokenizeSQLMixedFullCoverage(t *testing.T) {
	sql := "SELECT 'it''s ok', @id, 0x1F FROM [my table] -- SELECT 1\r\n" +
		"WHERE x >= 1.5e-2 /* SELECT */ GROUP BY y # tail"
	toks := tokenizeSQL(sql)
	hlAssertCoverage(t, sql, toks)

	checks := []struct {
		fragment string
		kind     int
	}{
		{"SELECT", tokKeyword},
		{"'it''s ok'", tokString},
		{"@id", tokVariable},
		{"0x1F", tokNumber},
		{"FROM", tokKeyword},
		{"[my table]", tokString},
		{"-- SELECT 1", tokComment},
		{"WHERE", tokKeyword},
		{"1.5e-2", tokNumber},
		{"/* SELECT */", tokComment},
		{"GROUP", tokKeyword},
		{"BY", tokKeyword},
		{"# tail", tokComment},
	}
	for _, c := range checks {
		offset := strings.Index(sql, c.fragment)
		if offset < 0 {
			t.Fatalf("找不到片段 %q", c.fragment)
		}
		if got := hlKindAt(sql, toks, offset); got != c.kind {
			t.Errorf("片段 %q 的 kind=%d, want %d", c.fragment, got, c.kind)
		}
	}
}

func TestLineRunsCropsToLine(t *testing.T) {
	sql := "SELECT a -- SELECT b\nFROM t /* c\nd */ WHERE x = 1"
	// 行范围不含换行符本身。
	nl1 := strings.IndexByte(sql, '\n')
	line1Start, line1End := 0, nl1
	line2Start, line2End := nl1+1, strings.IndexByte(sql[nl1+1:], '\n')+nl1+1
	line3Start, line3End := line2End+1, len(sql)

	runs := lineRuns(sql, line1Start, line1End)
	hlAssertCoverage(t, sql[line1Start:line1End], shiftRuns(runs, -line1Start))
	if len(runs) == 0 {
		t.Fatal("第一行没有 token")
	}
	// 行注释被裁到行尾，且不包含换行符。
	foundComment := false
	for _, r := range runs {
		if r.Kind != tokComment {
			continue
		}
		foundComment = true
		if r.End > line1End || strings.Contains(hlText(sql, r), "\n") {
			t.Errorf("行注释越界或含换行符: %q", hlText(sql, r))
		}
	}
	if !foundComment {
		t.Error("第一行未找到行注释 token")
	}

	runs2 := lineRuns(sql, line2Start, line2End)
	hlAssertCoverage(t, sql[line2Start:line2End], shiftRuns(runs2, -line2Start))
	// 跨行块注释在第二行只保留其开头部分，并且被裁切到行尾。
	for _, r := range runs2 {
		if r.End > line2End {
			t.Errorf("token 超出第二行边界: %+v", hlText(sql, r))
		}
		if strings.Contains(hlText(sql, r), "\n") {
			t.Errorf("第二行 token 含换行符: %q", hlText(sql, r))
		}
	}

	runs3 := lineRuns(sql, line3Start, line3End)
	hlAssertCoverage(t, sql[line3Start:line3End], shiftRuns(runs3, -line3Start))
	// 块注释在第三行以 "d */" 开始。
	foundCommentTail := false
	for _, r := range runs3 {
		if r.Kind == tokComment && hlText(sql, r) == "d */" {
			foundCommentTail = true
		}
	}
	if !foundCommentTail {
		t.Errorf("第三行未找到裁切后的块注释尾部: %+v", runs3)
	}
}

// shiftRuns 把 token 区间平移 delta，便于对单行切片复用覆盖检查。
func shiftRuns(runs []sqlToken, delta int) []sqlToken {
	out := make([]sqlToken, len(runs))
	copy(out, runs)
	for i := range out {
		out[i].Start += delta
		out[i].End += delta
	}
	return out
}

func TestLineRunsEmptyAndOutOfRange(t *testing.T) {
	sql := "SELECT 1"
	if got := lineRuns(sql, 4, 4); len(got) != 0 {
		t.Errorf("空范围应返回空，got %+v", got)
	}
	if got := lineRuns(sql, 100, 200); len(got) != 0 {
		t.Errorf("越界范围应返回空，got %+v", got)
	}
	all := lineRuns(sql, 0, len(sql))
	hlAssertCoverage(t, sql, all)
	if len(all) == 0 {
		t.Fatal("整段范围应返回 token")
	}
	// 位置交换时按排序后的范围处理。
	swapped := lineRuns(sql, len(sql), 0)
	if len(swapped) != len(all) {
		t.Errorf("交换边界结果不一致: %d vs %d", len(swapped), len(all))
	}
}

func TestTokenizeSQLEmpty(t *testing.T) {
	if got := tokenizeSQL(""); len(got) != 0 {
		t.Errorf("空输入应返回空 token 序列, got %+v", got)
	}
}
