package main

// batchedit_ui.go — the data-edit dialogs: batch column edit (one value onto
// every selected row, PK-keyed UPDATEs), the large-value viewer for one browse
// cell, and the column chooser the cell actions dispatch through.

import (
	"fmt"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// batchEditDialog is the batch column edit modal.
func (m *model) batchEditDialog(c ui.C) {
	theme := c.Theme()
	ui.Modal(c, &m.batchOpen, tr("批量编辑"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, fmt.Sprintf(tr("对选中的 %d 行，把一列统一改成新值。"), m.batchCount)).FontSize(11).Muted()
			if m.browseData != nil {
				ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(c, tr("目标列")).FontSize(11).Muted().Width(70)
					ui.Select(c, &m.batchCol, m.browseData.Columns, func(s string) string { return s }).Grow(1)
				})
			}
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, tr("新值")).FontSize(11).Muted().Width(70)
				ui.TextField(c, &m.batchValue, tr("新值"), "").Grow(1)
			})
			ui.Text(c, tr("每行生成一条按主键定位的 UPDATE；␀ 写作 NULL，数字列写裸数字。成功后自动刷新当前页。")).FontSize(10).Muted()
			if m.batchErr != "" {
				ui.Text(c, m.batchErr).FontSize(12).Color(theme.Danger)
			}
			if m.batchApplying {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Spinner(c)
					ui.Text(c, tr("正在执行…")).FontSize(11).Muted()
				})
			}
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("取消")).Outline().Clicked() {
				m.batchOpen = false
			}
			if m.batchApplying {
				ui.Spinner(c)
			} else if ui.Button(c, tr("执行")).Destructive().Clicked() {
				c.After(func() { m.submitBatchEdit() })
			}
		})
	})
}

// cellViewerDialog shows one browse cell's full text.
func (m *model) cellViewerDialog(c ui.C) {
	ui.Modal(c, &m.cellViewerOpen, tr("单元格全文"), func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(c, m.cellViewerCol).FontSize(12).Bold().Grow(1)
				if m.cellViewerIsBlob {
					ui.Text(c, fmt.Sprintf(tr("%d 字节"), len(m.cellViewerBlob))).FontSize(10).Muted().Mono()
					if m.cellViewerHasImage {
						if ui.Button(c, tr("图片")).Ghost().Small().Clicked() {
							m.cellViewerImage = true
						}
					}
					if ui.Button(c, tr("十六进制")).Ghost().Small().Clicked() {
						m.cellViewerHex = true
						m.cellViewerImage = false
					}
					if ui.Button(c, tr("文本")).Ghost().Small().Clicked() {
						m.cellViewerHex = false
						m.cellViewerImage = false
					}
					if ui.Button(c, tr("保存为文件")).Outline().Small().Clicked() {
						c.After(func() { m.saveCellBlob() })
					}
				} else {
					ui.Text(c, fmt.Sprintf(tr("%d 字符"), len([]rune(m.cellViewerText)))).FontSize(10).Muted().Mono()
				}
				if ui.Button(c, tr("复制全文")).Outline().Small().Clicked() {
					c.After(func() {
						_ = app.SetClipboardText(m.cellViewerText)
						m.toast.Show(tr("已复制全文"), "", ui.ToastSuccess)
					})
				}
			})
			ui.Scroll(c).Height(320).FillWidth().Children(func() {
				if m.cellViewerImage && m.cellViewerHasImage {
					ui.Image(c, m.cellViewerBitmap).Width(400).Height(300)
				} else {
					body := m.cellViewerText
					if m.cellViewerIsBlob && m.cellViewerHex {
						body, _ = blobHexOrText(m.browseData, m.browseGrid.Selected(), m.editCol, m.cellViewerText)
					}
					ui.Paragraph(c, body, 500).FontSize(11).Mono()
				}
			})
		})
	}, func() {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if ui.Button(c, tr("关闭")).Clicked() {
				m.cellViewerOpen = false
			}
		})
	})
}

// columnPickPopover is the browse grid's column chooser; the cell actions
// dispatch on the column picked here (the grid reports row clicks only).
func (m *model) columnPickPopover(c ui.C, anchor ui.Box) {
	if !m.colPickOpen {
		return
	}
	ui.Popover(c, anchor, &m.colPickOpen, func() {
		ui.Text(c, tr("选择一个列")).FontSize(11).Muted().PadX(6).PadY(4)
		ui.Column(c).Gap(2).Children(func() {
			for i, name := range m.browseData.Columns {
				i, name := i, name
				ui.Row(c.KeyInt(i)).Children(func() {
					if ui.Button(c, name).Ghost().Small().Clicked() {
						c.After(func() { m.chooseColumn(i) })
					}
				})
			}
		})
	})
}
