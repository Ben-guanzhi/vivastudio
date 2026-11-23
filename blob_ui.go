package main

// blob_ui.go — saving a BLOB cell's raw bytes to a file. The hex view is for
// reading; the save writes the ORIGINAL bytes, never the hex text.

import (
	"os"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

// saveCellBlob writes the current cell's raw bytes to a file the user picks.
func (m *model) saveCellBlob() {
	if !m.cellViewerIsBlob || m.cellViewerBlob == nil {
		m.toast.Show(tr("这个单元格不是 BLOB"), "", ui.ToastWarning)
		return
	}
	path, err := app.SaveFile(app.SaveFileOptions{
		Title:            tr("保存 BLOB"),
		SuggestedName:    m.cellViewerCol + ".bin",
		DefaultExtension: "bin",
	})
	if err != nil {
		if err != app.ErrUnsupported {
			m.toast.Show(tr("保存失败"), err.Error(), ui.ToastError)
		}
		return
	}
	if err := os.WriteFile(path, m.cellViewerBlob, 0o644); err != nil {
		m.toast.Show(tr("保存失败"), err.Error(), ui.ToastError)
		return
	}
	m.toast.Show(tr("已保存 BLOB"), path, ui.ToastSuccess)
}
