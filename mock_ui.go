package main

// mock_ui.go — the mock data generator's dialog. It produces an INSERT
// script into a fresh console rather than writing to the table: the user
// reviews the rows exactly the way the "generate INSERTs" action works.

import (
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

// openMock seeds the dialog from the last generation so a regenerate keeps
// the same shape; the seed defaults to the clock so a fresh open gives fresh
// data unless the user pins one.
func (m *model) openMock() {
	if m.browseTable == "" {
		m.toast.Show(tr("没有可生成的表"), tr("先在数据页签打开一张表"), ui.ToastWarning)
		return
	}
	if m.mockRows == "" {
		m.mockRows = "100"
	}
	if m.mockNullRatio == "" {
		m.mockNullRatio = "10"
	}
	m.mockSeed = strconv.FormatInt(timeNowUnix(), 10)
	m.mockOpen = true
	m.requestRepaint()
}

// mockDialog declares the generator's modal. Controls apply to the transient
// state; 生成 builds the script and hands it to a new console.
func (m *model) mockDialog(c ui.C) {
	ui.Modal(c, &m.mockOpen, tr("模拟数据 — ")+m.browseTable, func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, tr("按列类型生成假数据；主键用不重复的递增值，其余列按空值比例留空。")).FontSize(10).Muted()
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("行数")).FontSize(11).Muted().Width(90)
				ui.Select(c, &m.mockRows, mockRowChoices(), func(s string) string { return s }).Width(120)
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("空值比例 %")).FontSize(11).Muted().Width(90)
				ui.Select(c, &m.mockNullRatio, mockNullChoices(), func(s string) string { return s }).Width(120)
			})
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("seed")).FontSize(11).Muted().Width(90)
				ui.TextField(c, &m.mockSeed, "", "").Width(160)
				ui.Text(c, tr("相同 seed 生成相同数据")).FontSize(10).Muted()
			})
			// A preview of the first generated row, so the user sees the
			// shape before committing to the console.
			if preview := m.mockPreviewRow(); preview != "" {
				ui.Text(c, tr("首行预览：")+preview).FontSize(10).Mono()
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if ui.Button(c, tr("生成到控制台")).Small().Clicked() {
					c.After(func() { m.generateMock() })
				}
			})
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.mockOpen = false
			}
		})
	})
}

// mockRowChoices and mockNullChoices are the dialog's option lists.
func mockRowChoices() []string {
	return []string{"10", "50", "100", "500", "1000", "5000", "10000"}
}

func mockNullChoices() []string {
	return []string{"0", "10", "25", "50", "75"}
}

// mockPreviewRow renders the first generated row as "col=value, ..." so the
// dialog shows what the seed produces before the user commits.
func (m *model) mockPreviewRow() string {
	cols, _ := m.mockColumnSet(m.browseSchema, m.browseTable)
	if len(cols) == 0 {
		return ""
	}
	rows, err := m.mockGenerateRows(1)
	if err != nil {
		return ""
	}
	parts := make([]string, 0, len(cols))
	for _, c := range cols {
		parts = append(parts, c.Name+"="+rows[0][c.Name])
	}
	s := strings.Join(parts, ", ")
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

// mockGenerateRows parses the dialog's fields and generates. A bad or empty
// seed falls back to the clock: a typo must not block generation, and an
// unpinned seed is what a fresh open means anyway.
func (m *model) mockGenerateRows(n int) ([]mockRow, error) {
	plan := mockPlan{Rows: n, Seed: timeNowUnix()}
	if v, err := strconv.ParseInt(strings.TrimSpace(m.mockSeed), 10, 64); err == nil {
		plan.Seed = v
	}
	if v, err := strconv.Atoi(m.mockNullRatio); err == nil && v >= 0 && v <= 100 {
		plan.NullRatio = v
	}
	cols, _ := m.mockColumnSet(m.browseSchema, m.browseTable)
	if len(cols) == 0 {
		return nil, errMockNoColumns
	}
	return generateMockRows(cols, plan, newMockRand(plan.Seed)), nil
}

// generateMock builds the full script and hands it to a new console, the
// same hand-off the "generate INSERTs" action uses.
func (m *model) generateMock() {
	n := 100
	if v, err := strconv.Atoi(m.mockRows); err == nil && v > 0 {
		n = v
	}
	cols, _ := m.mockColumnSet(m.browseSchema, m.browseTable)
	if len(cols) == 0 {
		m.toast.Show(tr("没有列信息"), tr("先在目录里展开这张表的列，或打开它的数据页"), ui.ToastError)
		return
	}
	rows, err := m.mockGenerateRows(n)
	if err != nil {
		m.toast.Show(tr("生成失败"), err.Error(), ui.ToastError)
		return
	}
	plan := mockPlan{Rows: n, NullRatio: m.mockNullRatioInt(), Seed: mockSeedOf(m.mockSeed)}
	// The script is written for the engine the table lives on: it lands in the
	// editor to be run there, and identifier quoting is not portable. The
	// connection is asked rather than the browsed view because the column set can
	// come from the catalog with no grid loaded at all.
	script := mockScript(m.browseTable, cols, rows, plan, m.dialectOfDetail())
	m.mockOpen = false
	m.tab = tabQuery
	m.newConsole()
	m.activeConsole().Text = script
	m.setEditorText(script)
	m.requestRepaint()
}

// mockNullRatioInt parses the dialog's null ratio; an unparsable value means
// 0 (dense data), the safe default.
func (m *model) mockNullRatioInt() int {
	if v, err := strconv.Atoi(m.mockNullRatio); err == nil && v >= 0 && v <= 100 {
		return v
	}
	return 0
}

// mockSeedOf parses a seed string; empty or bad falls back to the clock.
func mockSeedOf(s string) int64 {
	if v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil {
		return v
	}
	return timeNowUnix()
}

// errMockNoColumns is the generator's one hard failure: no column list to
// fill means nothing to generate.
var errMockNoColumns = errMock("表中没有列信息")

// timeNowUnix is the default seed: the wall clock, so a fresh open gives
// fresh data until the user pins a seed.
func timeNowUnix() int64 { return time.Now().Unix() }

type errMock string

func (e errMock) Error() string { return string(e) }
