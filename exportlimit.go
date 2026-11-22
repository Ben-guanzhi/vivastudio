package main

// exportlimit.go — how many rows an export may write.
//
// The grid caps a result at rowCap so a stray SELECT * cannot exhaust
// memory. That cap belongs to the VIEW, not to the file: an export that
// silently writes the truncated grid has thrown away rows the user asked
// for, and no message says so.
//
// So an export reads its own bound, higher than the grid's, and the place
// that bound is hit is stated out loud rather than left for the reader of
// the file to discover.

import (
	"fmt"
	"strings"
)

// exportRowCapDefault bounds one export. It is the kernel's own materialization
// bound times ten: high enough that a normal table exports whole, low enough
// that a runaway SELECT * still stops somewhere.
const exportRowCapDefault = 100000

// exportRowCapChoices are the bounds the preferences offer.
var exportRowCapChoices = []string{"10000", "50000", "100000", "500000", "1000000"}

// resolveExportCap turns a setting into a bound. Zero or a nonsense value
// takes the default; a negative one is nonsense rather than "everything".
func resolveExportCap(setting int) int {
	if setting <= 0 {
		return exportRowCapDefault
	}
	return setting
}

// exportCapLabel renders a bound for the preferences list.
func exportCapLabel(n string) string {
	switch n {
	case "10000":
		return tr("1 万行")
	case "50000":
		return tr("5 万行")
	case "100000":
		return tr("10 万行（默认）")
	case "500000":
		return tr("50 万行")
	case "1000000":
		return tr("100 万行")
	}
	return n
}

// exportTruncationNote says what an export left out. It is empty when
// nothing was dropped: a full export needs no apology.
//
// written is how many rows went into the file and total is what the source
// holds; total <= written means nothing was known to be missing.
func exportTruncationNote(written, total int, cap int) string {
	if total > written {
		return fmt.Sprintf(tr("已写出 %d 行，源数据共 %d 行：其余未导出。"), written, total)
	}
	if written >= cap {
		return fmt.Sprintf(tr("已写出 %d 行，达到导出上限 %d：源数据可能还有更多。"), written, cap)
	}
	return ""
}

// gridTruncationWarning tells the user the grid they are about to export was
// capped. The grid's cap is a display bound, so the file would inherit it
// silently — which is the thing this note exists to prevent.
func gridTruncationWarning(rows int) string {
	return fmt.Sprintf(tr("注意：网格只显示前 %d 行，导出将只包含这些行。要完整导出整张表，用「多表导出向导」。"), rows)
}

// exportCapChoicesText is the wizard's hint line, naming the bound it will
// actually honour.
func exportCapChoicesText(cap int) string {
	return fmt.Sprintf(tr("每张表导出一个文件，最多 %s 行（在偏好设置里可调）。"), formatThousands(cap))
}

// formatThousands puts a digit group separator in a count for the hint line.
func formatThousands(n int) string {
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(c)
	}
	return b.String()
}
