package main

// aicompare_ui.go — the side-by-side comparison panel.
//
// The panel's job is to make a DIFFERENCE visible: one column per model, the
// question repeated once, each answer's SQL in full, and a per-column "adopt"
// that puts that statement in the editor. When every answer is identical it
// says so instead of making the user diff N copies by eye.

import (
	"strings"

	"github.com/vivaui/viva/ui"
)

// aiCompareDialog renders the comparison.
func (m *model) aiCompareDialog(c ui.C) {
	if m.aiCompare == nil {
		return
	}
	open := m.aiCompareOpen
	ui.Modal(c, &open, tr("跨模型对比"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, m.aiCompare.Question).FontSize(11).Bold()
			ui.Text(c, m.aiCompare.summary()).FontSize(10).Muted()
			if m.aiCompare.identical() {
				ui.Text(c, tr("所有模型的答案一致（仅格式不同）。")).FontSize(10).Muted()
			}
			ui.Scroll(c).FillWidth().Height(380).Children(func() {
				ui.Row(c).Gap(10).Children(func() {
					for i := range m.aiCompare.Entries {
						entry := m.aiCompare.Entries[i]
						m.aiCompareColumn(c, entry)
					}
				})
			})
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.aiCompareOpen = false
			}
		})
	})
}

// aiCompareColumn renders one model's answer.
func (m *model) aiCompareColumn(c ui.C, e aiCompareEntry) {
	ui.Column(c).Width(320).Gap(6).Pad(8).Radius(6).Background(c.Theme().Card).Children(func() {
		ui.Text(c, aiCompareLabel(e)).FontSize(11).Bold()
		switch {
		case e.Pending:
			ui.Spinner(c)
			ui.Text(c, tr("正在生成…")).FontSize(10).Muted()
		case e.Err != "":
			ui.Text(c, e.Err).FontSize(10).Color(c.Theme().Danger)
		case e.SQL == "":
			ui.Text(c, tr("模型没有给出 SQL")).FontSize(10).Muted()
		default:
			ui.Paragraph(c, e.SQL, 4).FontSize(10).Mono()
			if usage := e.Usage.Text(); usage != "" {
				ui.Text(c, usage).FontSize(9).Muted()
			}
			if ui.Button(c, tr("采用此语句")).Outline().XSmall().Clicked() {
				c.After(func() { m.aiCompareAdopt(e) })
			}
		}
	})
}

// aiCompareModelChoices lists the models a comparison may use: the configured
// model plus any others the user has entered this session. Duplicates are
// removed, and a single-model list is refused upstream — comparing one thing
// against itself decides nothing.
func (m *model) aiCompareModelChoices() []string {
	seen := map[string]bool{}
	var out []string
	add := func(model string) {
		model = strings.TrimSpace(model)
		if model == "" || seen[strings.ToLower(model)] {
			return
		}
		seen[strings.ToLower(model)] = true
		out = append(out, model)
	}
	add(m.aiModelName())
	for _, name := range m.settings.AICompareModels {
		add(name)
	}
	return out
}
