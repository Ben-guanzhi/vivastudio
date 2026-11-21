package main

// SQL 词法高亮：纯字符串逻辑，不依赖任何 UI / gfx 包。
// 所有区间均为字节区间 [Start, End)，tokenizeSQL 的输出覆盖输入的所有字节。

// token 种类，用 iota 定义。
const (
	tokPlain int = iota
	tokKeyword
	tokString
	tokNumber
	tokComment
	tokVariable
)

// sqlToken 描述一个 token 的类型及其在原始 SQL 中的字节区间 [Start, End)。
type sqlToken struct {
	Kind       int
	Start, End int
}

// hlKeywords 是大小写不敏感匹配的 SQL 关键字集合。
// 匹配时要求完整单词边界（左右都不是字母/数字/下划线/$）。
var hlKeywords = map[string]struct{}{
	"SELECT": {}, "FROM": {}, "WHERE": {}, "INSERT": {}, "INTO": {},
	"VALUES": {}, "UPDATE": {}, "SET": {}, "DELETE": {}, "CREATE": {},
	"TABLE": {}, "VIEW": {}, "INDEX": {}, "ALTER": {}, "DROP": {},
	"ADD": {}, "COLUMN": {}, "PRIMARY": {}, "KEY": {}, "FOREIGN": {},
	"REFERENCES": {}, "UNIQUE": {}, "NOT": {}, "NULL": {}, "DEFAULT": {},
	"AND": {}, "OR": {}, "ORDER": {}, "BY": {}, "GROUP": {},
	"HAVING": {}, "LIMIT": {}, "OFFSET": {}, "JOIN": {}, "LEFT": {},
	"RIGHT": {}, "INNER": {}, "OUTER": {}, "FULL": {}, "ON": {},
	"AS": {}, "DISTINCT": {}, "COUNT": {}, "SUM": {}, "AVG": {},
	"MIN": {}, "MAX": {}, "CASE": {}, "WHEN": {}, "THEN": {},
	"ELSE": {}, "END": {}, "UNION": {}, "ALL": {}, "WITH": {},
	"RETURNING": {}, "ASC": {}, "DESC": {}, "IS": {}, "IN": {},
	"LIKE": {}, "BETWEEN": {}, "EXISTS": {}, "TRANSACTION": {}, "BEGIN": {},
	"COMMIT": {}, "ROLLBACK": {}, "GRANT": {}, "REVOKE": {}, "TRUNCATE": {},
	"REPLACE": {}, "MERGE": {}, "INT": {}, "INTEGER": {}, "TEXT": {},
	"VARCHAR": {}, "CHAR": {}, "DECIMAL": {}, "NUMERIC": {}, "DATE": {},
	"TIME": {}, "TIMESTAMP": {}, "BOOLEAN": {}, "BLOB": {}, "CLOB": {},
	"JSON": {}, "TRUE": {}, "FALSE": {},
}

// isIdentByte 报告 b 是否属于标识符字符；用于关键字的完整单词边界检查。
// 字母、数字、下划线以及部分数据库中的 $ 都视为标识符的一部分。
func isIdentByte(b byte) bool {
	return b == '_' || b == '$' ||
		(b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9')
}

// isASCIIDigit 报告 b 是否为 ASCII 数字。
func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

// isHexDigit 报告 b 是否为十六进制数字。
func isHexDigit(b byte) bool {
	return isASCIIDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

// scanQuoted 扫描以 quote 开头、用成对 quote 转义的引号串（' 或 "）。
// 返回结束位置（结束引号之后，或到字符串末尾）。
func scanQuoted(sql string, i int, quote byte) int {
	n := len(sql)
	j := i + 1
	for j < n {
		if sql[j] == quote {
			if j+1 < n && sql[j+1] == quote { // 成对引号表示转义
				j += 2
				continue
			}
			return j + 1
		}
		j++
	}
	return n
}

// scanBracket 扫描 [identifier]；SQL Server 中可用 ]] 转义 ]。
func scanBracket(sql string, i int) int {
	n := len(sql)
	j := i + 1
	for j < n {
		if sql[j] == ']' {
			if j+1 < n && sql[j+1] == ']' {
				j += 2
				continue
			}
			return j + 1
		}
		j++
	}
	return n
}

// scanNumber 扫描数字字面量：0x 十六进制、小数与指数。
// 只消费明确属于数字的字符，尾部的标识符字符留给后续扫描器处理。
func scanNumber(sql string, i int) int {
	n := len(sql)
	j := i

	// 十六进制：0x / 0X 后跟十六进制数字。
	if sql[j] == '0' && j+1 < n && (sql[j+1] == 'x' || sql[j+1] == 'X') {
		j += 2
		for j < n && isHexDigit(sql[j]) {
			j++
		}
		return j
	}

	for j < n && isASCIIDigit(sql[j]) {
		j++
	}
	// 小数部分：仅当点号后紧跟数字时消费，避免吃掉 "1." 后的内容。
	if j < n && sql[j] == '.' && j+1 < n && isASCIIDigit(sql[j+1]) {
		j++
		for j < n && isASCIIDigit(sql[j]) {
			j++
		}
	}
	// 指数部分：e/E 后可选符号，且至少要有一位数字。
	if j < n && (sql[j] == 'e' || sql[j] == 'E') {
		k := j + 1
		if k < n && (sql[k] == '+' || sql[k] == '-') {
			k++
		}
		if k < n && isASCIIDigit(sql[k]) {
			j = k + 1
			for j < n && isASCIIDigit(sql[j]) {
				j++
			}
		}
	}
	return j
}

// tokenizeSQL 把 sql 切成覆盖全部字节的 token 序列；相邻同类型 token 会被合并。
func tokenizeSQL(sql string) []sqlToken {
	n := len(sql)
	var toks []sqlToken

	// appendTok 在相同类型且首尾相接时合并到上一个 token。
	appendTok := func(kind, start, end int) {
		if start >= end {
			return
		}
		if len(toks) > 0 {
			last := &toks[len(toks)-1]
			if last.Kind == kind && last.End == start {
				last.End = end
				return
			}
		}
		toks = append(toks, sqlToken{Kind: kind, Start: start, End: end})
	}

	for i := 0; i < n; {
		c := sql[i]

		// 字符串 / 引号标识符 / 方括号标识符
		switch c {
		case '\'':
			j := scanQuoted(sql, i, '\'')
			appendTok(tokString, i, j)
			i = j
			continue
		case '"':
			j := scanQuoted(sql, i, '"')
			appendTok(tokString, i, j)
			i = j
			continue
		case '`':
			j := i + 1
			for j < n && sql[j] != '`' {
				j++
			}
			if j < n {
				j++
			}
			appendTok(tokString, i, j)
			i = j
			continue
		case '[':
			j := scanBracket(sql, i)
			appendTok(tokString, i, j)
			i = j
			continue
		}

		// 注释：-- 行注释、/* ... */ 块注释、# 行注释（MySQL）
		if c == '-' && i+1 < n && sql[i+1] == '-' {
			j := i + 2
			for j < n && sql[j] != '\n' && sql[j] != '\r' {
				j++
			}
			appendTok(tokComment, i, j)
			i = j
			continue
		}
		if c == '/' && i+1 < n && sql[i+1] == '*' {
			j := i + 2
			for j+1 < n && !(sql[j] == '*' && sql[j+1] == '/') {
				j++
			}
			if j+1 < n {
				j += 2 // 跳过结尾 */
			} else {
				j = n
			}
			appendTok(tokComment, i, j)
			i = j
			continue
		}
		if c == '#' {
			j := i + 1
			for j < n && sql[j] != '\n' && sql[j] != '\r' {
				j++
			}
			appendTok(tokComment, i, j)
			i = j
			continue
		}

		// 变量 / 参数：以 : @ $ ? 开头
		if c == ':' || c == '@' || c == '$' || c == '?' {
			j := i + 1
			for j < n && isIdentByte(sql[j]) {
				j++
			}
			appendTok(tokVariable, i, j)
			i = j
			continue
		}

		// 数字
		if isASCIIDigit(c) {
			j := scanNumber(sql, i)
			appendTok(tokNumber, i, j)
			i = j
			continue
		}

		// 关键字：必须以完整单词出现，按 ASCII 字母扫描后做大写字面匹配
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			j := i + 1
			for j < n && isIdentByte(sql[j]) {
				j++
			}
			word := make([]byte, j-i)
			for k := i; k < j; k++ {
				b := sql[k]
				if b >= 'a' && b <= 'z' {
					b -= 'a' - 'A'
				}
				word[k-i] = b
			}
			if _, ok := hlKeywords[string(word)]; ok {
				appendTok(tokKeyword, i, j)
			} else {
				appendTok(tokPlain, i, j)
			}
			i = j
			continue
		}

		// 其它字符（空白、标点、符号）归为普通文本，逐字节合并
		appendTok(tokPlain, i, i+1)
		i++
	}

	return toks
}

// lineRuns 返回与第 [lineStart, lineEnd) 字节范围相交的 token，裁到行边界。
// 完全落在行外的 token 会被过滤掉；跨越行的 token（例如块注释）只返回交集部分。
func lineRuns(sql string, lineStart, lineEnd int) []sqlToken {
	if lineEnd < lineStart {
		lineStart, lineEnd = lineEnd, lineStart
	}
	if lineEnd > len(sql) {
		lineEnd = len(sql)
	}
	if lineStart < 0 {
		lineStart = 0
	}
	if lineStart >= lineEnd {
		return nil
	}

	var runs []sqlToken
	for _, t := range tokenizeSQL(sql) {
		if t.End <= lineStart || t.Start >= lineEnd {
			continue
		}
		start, end := t.Start, t.End
		if start < lineStart {
			start = lineStart
		}
		if end > lineEnd {
			end = lineEnd
		}
		if start < end {
			runs = append(runs, sqlToken{Kind: t.Kind, Start: start, End: end})
		}
	}
	return runs
}
