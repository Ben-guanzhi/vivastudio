package main

// app_adopt.go — (*model).adopt: adopting finished effects on the window
// thread, in declaration order. Kept on its own because of its size.
//
// Status: stable. Stage: moved verbatim out of app.go on 2026-12-26
// (docs/evolution-plan-2.md C1); no logic changed.

import (
	"fmt"
	"log"

	"github.com/Ben-guanzhi/dbcore"
	"github.com/vivaui/viva/ui"
)

// adopt adopts finished effects on the window thread, in declaration order.
func (m *model) adopt() {
	if c, err, ok := m.connect.Take(); ok {
		if err != nil {
			if !m.handleSSHHostKeyError(err, m.connectKey, false) {
				msg := connectFailureMessage(err, m.connectKey.profile.Kind)
				m.connectErr = msg
				log.Printf("[connect] failed: %v", err)
				// The toast leads with the ACTION, not the raw driver text: a user
				// can fix a wrong port from the hint, not from "connection refused".
				m.toast.Show(tr("连接失败"), diagnoseConnectError(err, m.connectKey.profile.Kind).Hint, ui.ToastError)
			}
		} else if c != nil {
			log.Printf("[connect] ok: %s (%s)", c.Profile.Name, c.Profile.Kind)
			m.connectErr = ""
			// The streamed result's bound comes from the settings: the grid
			// holds what an export would write.
			c.exportCap = m.exportCap()
			// Carry the active catalog generation to a newly opened connection
			// so its metadata slot opens with the right version.
			c.setCatalogVersion(m.catalogGeneration)
			m.conns[c.Profile.Name] = c
			m.activeKey = c.Profile.Name
			// A pending database-browser read waits for this connect: now
			// that the connection is live, the list can be armed.
			if m.dbListOpen && m.dbListSrc == c.Profile.Name {
				m.startDatabases()
			}
			m.schemas, m.schemaErr = nil, ""
			m.result, m.messages, m.runErr, m.running = nil, nil, "", false
			m.results, m.resultIdx = nil, 0
			m.browseData, m.browseErr, m.browsing = nil, "", false
			m.browsePage = 1
			m.browseSort = nil
			m.browseAfter = nil
			m.detail, m.detailErr = nil, ""
			// A KV connection (Redis) has no relational catalog: its tab is
			// the keyspace browser, seeded for a fresh SCAN.
			if c.isKVOnly() {
				m.tab = tabKV
				m.kvPattern, m.kvCursor, m.kvNextCursor = "*", 0, 0
				m.kvPrevCursor, m.kvKeys, m.kvSel = nil, nil, ""
				m.kvValue = dbcore.BoundedRedisValue{}
			} else {
				m.tab = tabQuery
				// Seed the navigator from the last catalog snapshot (P2-14): the
				// tree paints immediately, then startLoad refreshes from the server.
				if cached := cachedSchemas(c.Profile); len(cached) > 0 {
					m.schemas = cached
					m.catalogGeneration = catalogGenerationFor(c.Profile)
					c.setCatalogVersion(m.catalogGeneration)
					m.catalogVersion++
					m.tree.rebuild(m.schemas, m.catalogVersion)
				}
				m.startLoad()
			}
			m.persistLastConnect(c.Profile.Name)
			m.toast.Show(tr("已连接"), fmt.Sprintf("%s · %s", engineLabel(c.Profile.Kind), c.Profile.Name), ui.ToastSuccess)
			// The new connection is the active session: read its transaction
			// state back from the server (engines with a verified probe only).
			m.armTxProbe(m.activeTxConn())
			// The context menu's 打开数据: re-open this connection's last
			// browsed table once its catalog lands (the browse needs the
			// live conn, which exists already; the catalog is for the tree).
			if m.pendingOpen.table != "" && c.Profile.Name == m.activeKey {
				open := m.pendingOpen
				m.pendingOpen = lastTable{}
				m.deferredOpen = open
			}
		}
	}
	if schemas, err, ok := m.load.Take(); ok {
		// The loadKey's conn is the connection whose catalog was read, so
		// the generation stamp lands even if the user switched tabs meanwhile.
		k := m.loadKey
		if err != nil {
			m.schemaErr = err.Error()
			m.toast.Show(tr("目录读取失败"), err.Error(), ui.ToastError)
		} else {
			m.schemas, m.schemaErr = schemas, ""
			// Generation is content-derived: "" means unknown (older cache or
			// no cached entry), which is treated as changed so the tree paints
			// the fresh snapshot. An unchanged generation still updates the
			// cached timestamp without rebuilding the tree.
			gen := catalogGeneration(schemas)
			changed := gen == "" || m.catalogGeneration == "" || m.catalogGeneration != gen
			m.catalogGeneration = gen
			// Stage 2.2: hand the content-derived catalog generation to the
			// connection so a stale metadata slot is retired before the next
			// catalog/monitor read. Credentials are never part of this stamp.
			if k.conn != nil {
				k.conn.setCatalogVersion(gen)
			}
			// Persist the fresh catalog for the next launch (P2-14). Cache
			// writes are best-effort: a read-only profile dir must never break
			// a successful connection.
			if conn := m.activeConn(); conn != nil {
				_ = rememberSchemas(conn.Profile, cloneSchemas(schemas))
			}
			if changed {
				// The catalog changed: re-derive the tree's rows (the tree owns
				// the structure; the catalog is only its source).
				m.catalogVersion++
				m.tree.rebuild(m.schemas, m.catalogVersion)
			}
			// A pending 打开数据: the connection and its catalog are in.
			if m.deferredOpen.table != "" {
				open := m.deferredOpen
				m.deferredOpen = lastTable{}
				m.openTable(open.schema, open.table)
			}
		}
	}
	if out, runErr, ok := m.exec.Take(); ok {
		owner := m.sessionByID(out.consoleID)
		if out.consoleID != "" && owner == nil {
			// The console that launched this shared run was closed: discard the
			// outcome instead of painting it into whichever console is active.
			for _, e := range m.execRecorder.drain() {
				m.history.append(e)
			}
			m.endRun()
			m.running = m.activeConsole().running
		} else if owner != nil && owner != m.activeConsole() {
			owner.running = false
			m.adoptConsoleOutcome(owner, out, runErr)
			m.running = m.activeConsole().running
		} else {
			if owner != nil {
				owner.running = false
				owner.cancelled = false
			}
			m.applyRunOutcome(out, runErr)
			if conn := m.activeConn(); conn != nil && conn.Dead() {
				m.refreshDerivedViews()
			}
		}
	}
	// Per-console editor runs land on the console that launched them, never
	// overwriting a result another console is displaying.
	for i := range m.consoles {
		con := &m.consoles[i]
		if con.exec == nil {
			continue
		}
		if out, runErr, ok := con.exec.Take(); ok {
			con.running = false
			if out.session != nil {
				if con.sessionConn != nil && con.sessionConn != out.session {
					con.sessionConn.Close()
				}
				con.sessionConn = out.session
				con.pinnedTo = out.session.Profile.Name
				con.sessionConn.inheritSessionSettings(m.conns[out.session.Profile.Name])
			}
			if i == m.consoleIdx {
				con.cancelled = false
				m.applyRunOutcome(out, runErr)
				m.running = con.running
			} else {
				m.adoptConsoleOutcome(con, out, runErr)
			}
		}
	}
	if res, err, ok := m.browse.Take(); ok {
		m.browsing = false
		if err != nil {
			m.browseErr = err.Error()
		} else {
			m.browseData, m.browseErr = res, ""
			m.captureAfter(res)
			m.noteBrowse(m.browseSchema, m.browseTable)
		}
	}
	if d, err, ok := m.struct_.Take(); ok {
		m.detailLoading = false
		if err != nil {
			m.detailErr = err.Error()
		} else {
			m.detail, m.detailErr = d, ""
		}
	}
	if o, err, ok := m.cols.Take(); ok {
		m.colsLoading = false
		if err != nil {
			// A failed fetch closes the branch and surfaces the reason in the
			// navigator: the tree must not loop asking a broken server.
			m.tree.tablesOpen[o.Schema+"\x00"+o.Table] = false
			m.treeErr = firstLine(err.Error())
		} else {
			m.tree.setTableDetail(m.schemas, o.Schema, o.Table, o, m.catalogVersion)
			m.treeErr = ""
		}
	}
	// The whole-catalog DDL dump lands: open it in a new console, the way
	// Generate SQL does — the console being typed into stays untouched.
	if script, err, ok := m.ddl.Take(); ok {
		m.ddlRunning = false
		if err != nil {
			m.ddlErr = firstLine(err.Error())
			m.requestRepaint()
		} else {
			m.ddlErr = ""
			m.ddlScript = script
			text := renderDDLScript(script)
			m.tab = tabQuery
			m.newConsole()
			m.activeConsole().Text = text
			m.setEditorText(text)
			m.requestRepaint()
		}
	}
	// One schema's extra metadata (sequences, routines) lands: store it on
	// the node (Supported=false records "asked, nothing here") and re-derive.
	if mo, err, ok := m.meta.Take(); ok {
		if err == nil {
			for si := range m.schemas {
				if m.schemas[si].Name == mo.Schema {
					m.schemas[si].Sequences = mo.Sequences
					m.schemas[si].Routines = mo.Routines
					m.schemas[si].EnumTypes = mo.EnumTypes
					m.schemas[si].Packages = mo.Packages
					m.schemas[si].Jobs = mo.Jobs
					m.schemas[si].Synonyms = mo.Synonyms
					m.schemas[si].ExtraLoaded = true
					break
				}
			}
			m.catalogVersion++
			m.tree.rebuild(m.schemas, m.catalogVersion)
		}
		// An error leaves ExtraLoaded false: the next expansion retries, and
		// a transient failure does not permanently hide the objects.
	}
	// An object's source text lands: open it in a new console, the way
	// Generate SQL does — the console being typed into stays untouched.
	if src, err, ok := m.src.Take(); ok {
		m.tab = tabQuery
		if err != nil {
			m.newConsole()
			m.activeConsole().Text = "-- 源码读取失败：" + firstLine(err.Error())
			m.setEditorText(m.activeConsole().Text)
		} else {
			m.newConsole()
			m.activeConsole().Text = src
			m.setEditorText(src)
		}
		m.requestRepaint()
	}
	// The target table's columns land: the mapping UI can render now.
	if cols, err, ok := m.importTarget.Take(); ok {
		if err != nil {
			m.importTargetCols = nil
			m.importErr = firstLine(err.Error())
		} else {
			m.importTargetCols = cols
		}
		m.syncImportMapSel()
		m.requestRepaint()
	}
	// The CSV import lands: the toast reports the row count, the dialog
	// closes and the browsed table refreshes (the import may have created
	// the table this page is showing).
	if out, err, ok := m.imp.Take(); ok {
		m.importing = false
		if err != nil {
			m.importErr = firstLine(err.Error())
			m.toast.Show(tr("导入失败"), m.importErr, ui.ToastError)
		} else {
			m.importOpen = false
			m.toast.Show(tr("导入完成"), fmt.Sprintf(tr("%d 行 → %s"), out.Rows, out.Table), ui.ToastSuccess)
			if m.browseTable == out.Table {
				m.startBrowse(m.browseSchema, m.browseTable, 1)
			} else {
				// A new table appeared: the catalog needs a reload.
				m.startLoad()
			}
		}
		m.requestRepaint()
	}
	// The manual transaction's outcome: a toast with the result, and the
	// status bar's transaction badge follows the connection's live state.
	if out, err, ok := m.tx.Take(); ok {
		if err != nil {
			m.txMsg = ""
			m.toast.Show(tr("事务")+txOpLabel(out.Op)+"失败", firstLine(err.Error()), ui.ToastError)
		} else {
			m.txMsg = ""
			m.toast.Show(tr("事务已")+txOpLabel(out.Op), "", ui.ToastSuccess)
		}
		m.armTxProbe(m.activeTxConn())
	}
	// The transaction-state read-back lands: store only the result that still
	// matches the current key; a stale generation is discarded.
	if m.txProbeState != nil {
		if out, err, ok := m.txProbeState.Take(); ok {
			if err == nil && m.adoptTxProbe(out) {
				m.requestRepaint()
			}
		}
	}
	// Full-text search lands.
	if out, err, ok := m.search.Take(); ok {
		m.searchRunning = false
		if err != nil {
			m.searchErr = firstLine(err.Error())
		} else {
			m.searchErr = ""
			m.searchResult = out
		}
		m.requestRepaint()
	}
	// The designer's DDL execution lands: report, close, refresh the structure.
	if out, err, ok := m.designApply.Take(); ok {
		m.designApplying = false
		if err != nil {
			m.designErr = firstLine(err.Error())
			m.toast.Show(tr("DDL 执行失败"), m.designErr, ui.ToastError)
		} else {
			m.designErr = ""
			m.toast.Show(tr("DDL 已执行"), fmt.Sprintf(tr("%d 条语句"), out.Count), ui.ToastSuccess)
			m.designOpen = false
			m.startDetail(m.designSchema, m.designTable)
			m.startLoad()
		}
		m.requestRepaint()
	}
	// The index or foreign-key DDL lands: report, close, refresh the table.
	if out, err, ok := m.idxApply.Take(); ok {
		if err != nil {
			m.idxErr = firstLine(err.Error())
			m.toast.Show(tr("DDL 执行失败"), m.idxErr, ui.ToastError)
		} else {
			m.idxErr = ""
			m.toast.Show(tr("DDL 已执行"), fmt.Sprintf(tr("%d 条语句"), out), ui.ToastSuccess)
			m.idxOpen = false
			m.idxPending = ""
			m.startDetail(m.browseSchema, m.detailTable)
			m.startLoad()
		}
		m.requestRepaint()
	}
	// The CHECK-constraint statement lands: report and refresh the structure.
	if out, err, ok := m.chk.Take(); ok {
		if err != nil {
			m.chkErr = firstLine(err.Error())
			m.toast.Show(tr("DDL 执行失败"), m.chkErr, ui.ToastError)
		} else {
			m.chkErr = ""
			m.toast.Show(tr("DDL 已执行"), fmt.Sprintf(tr("%d 条语句"), out), ui.ToastSuccess)
			m.chkOpen = false
			m.chkPending = ""
			m.startDetail(m.browseSchema, m.detailTable)
			m.startLoad()
		}
		m.requestRepaint()
	}
	// The comment statement lands: report and refresh the catalog so the new
	// comment shows in the tree.
	if out, err, ok := m.cmt.Take(); ok {
		if err != nil {
			m.cmtErr = firstLine(err.Error())
			m.toast.Show(tr("注释写入失败"), m.cmtErr, ui.ToastError)
		} else {
			m.cmtErr = ""
			m.cmtOpen = false
			m.toast.Show(tr("注释已更新"), fmt.Sprintf(tr("%d 条语句"), out), ui.ToastSuccess)
			m.startLoad()
		}
		m.requestRepaint()
	}
	// The monitoring read lands: the variables are shown, or the reason they
	// could not be read.
	if vars, err, ok := m.mon.Take(); ok {
		m.monLoading = false
		if err != nil {
			m.monErr = firstLine(err.Error())
			m.monVars = nil
		} else {
			m.monErr = ""
			m.monVars = monitorVariableList(vars)
		}
		m.requestRepaint()
	}
	// The session list lands: show it or the reason it could not be read.
	if rows, err, ok := m.sessList.Take(); ok {
		m.sessLoading = false
		if err != nil {
			m.sessErr = firstLine(err.Error())
		} else {
			m.sessRows, m.sessErr = rows, ""
		}
		m.requestRepaint()
	}
	// The lock list lands: show it or the reason it could not be read.
	if rows, err, ok := m.lockList.Take(); ok {
		m.lockLoading = false
		if err != nil {
			m.sessErr = firstLine(err.Error())
		} else {
			m.lockRows, m.sessErr = rows, ""
		}
		m.requestRepaint()
	}
	// The navigator's database list lands: cache it under the connection that
	// asked. The key carries the profile, so the name comes from it rather
	// than being tracked separately.
	if names, err, ok := m.connDBsState.Take(); ok {
		name := m.connDBsKey.profile.Name
		if err != nil {
			m.setConnDatabases(name, nil, firstLine(err.Error()))
		} else {
			m.setConnDatabases(name, names, "")
		}
		m.requestRepaint()
	}
	// The database list lands: show it or the reason it could not be read.
	if items, err, ok := m.dbListState.Take(); ok {
		m.dbListLoading = false
		if err != nil {
			m.dbListErr = firstLine(err.Error())
		} else {
			m.dbListItems, m.dbListErr = items, ""
		}
		m.requestRepaint()
	}
	// The plugin catalog lands: both halves arrive together (M13), so the
	// plugin list and the extension list can never be half-updated.
	if landed, err, ok := m.plugCat.Take(); ok {
		m.plugLoading = false
		if err != nil {
			m.plugErr = firstLine(err.Error())
		} else {
			m.plugEntries, m.plugExts, m.plugErr = landed.plugins, landed.extensions, ""
		}
		m.requestRepaint()
	}
	// A downloaded plugin lands: register it, or say why it was refused.
	if path, err, ok := m.plugDl.Take(); ok {
		engine := m.plugDlKey.engine
		m.plugInstalling = ""
		if err != nil {
			m.plugErr = firstLine(err.Error())
		} else {
			m.registerDownloadedPlugin(engine, path, m.plugDlKey.argsJSON)
		}
		m.requestRepaint()
	}
	// A session kill lands: report and re-read the list.
	if _, err, ok := m.sessKill.Take(); ok {
		if err != nil {
			m.toast.Show(tr("结束会话失败"), firstLine(err.Error()), ui.ToastError)
		} else {
			m.sessKillPending = ""
			m.toast.Show(tr("会话已结束"), "", ui.ToastSuccess)
			if m.sessMode == "locks" {
				m.startLocks()
			} else {
				m.startSessions()
			}
		}
		m.requestRepaint()
	}
	// The structured plan lands: switch to the plan tab and show the tree.
	if out, err, ok := m.plan.Take(); ok {
		if err != nil {
			m.planOutcome = planOutcome{Err: firstLine(err.Error())}
		} else {
			m.planOutcome = out
		}
		m.tab = tabPlan
		m.requestRepaint()
	}
	// The plan comparison lands: fill the dialog's report.
	if out, err, ok := m.planCmpEffect.Take(); ok {
		if err != nil {
			m.planCmpOut = planCmpOutcome{Err: firstLine(err.Error())}
		} else {
			m.planCmpOut = out
		}
		m.planCmp.Done = true
		m.planCmp.Left = m.planCmpOut.Left
		m.planCmp.Right = m.planCmpOut.Right
		m.planCmp.Rows = diffPlanTrees(m.planCmpOut.Left, m.planCmpOut.Right)
		m.planCmp.Err = m.planCmpOut.Err
		m.requestRepaint()
	}
	// The element operation lands: report and re-read the selected key.
	if op, err, ok := m.kvElem.Take(); ok {
		m.kvElemApplying = false
		switch op {
		case "set":
			note := ""
			if err == nil {
				note = m.kvSel
			}
			if err != nil {
				m.toast.Show(tr("元素写入失败"), firstLine(err.Error()), ui.ToastError)
			} else {
				m.toast.Show(tr("元素已更新"), note, ui.ToastSuccess)
			}
		case "delete":
			if err != nil {
				m.toast.Show(tr("元素删除失败"), firstLine(err.Error()), ui.ToastError)
			} else {
				m.toast.Show(tr("元素已删除"), m.kvSel, ui.ToastSuccess)
			}
		case "append":
			if err != nil {
				m.toast.Show(tr("添加失败"), firstLine(err.Error()), ui.ToastError)
			} else {
				m.toast.Show(tr("已添加"), m.kvSel, ui.ToastSuccess)
			}
		}
		if err == nil {
			m.kvSelectKey(m.kvSel) // the value pane re-reads and shows the change
		}
		m.requestRepaint()
	}
	// The command console lands: append the command + reply (or error) to the
	// history and stop the running marker.
	if out, err, ok := m.kvCmd.Take(); ok {
		m.kvCmdRunning = false
		cmd := m.kvCmdKey.cmd
		if err != nil {
			m.kvCmdErr = firstLine(err.Error())
			m.kvCmdHistory = append(m.kvCmdHistory, kvCmdEntry{Cmd: cmd, Reply: m.kvCmdErr, IsErr: true})
		} else {
			m.kvCmdErr = ""
			m.kvCmdHistory = append(m.kvCmdHistory, kvCmdEntry{Cmd: cmd, Reply: out.Reply})
		}
		m.requestRepaint()
	}
	// The KV scan lands: adopt the page and drop the selection (a stale key
	// from another page would read against the wrong keyspace state).
	if out, err, ok := m.kvScan.Take(); ok {
		m.kvLoading = false
		if err != nil {
			m.kvErr = firstLine(err.Error())
		} else {
			m.kvErr = ""
			m.kvNextCursor = out.Cursor
			m.kvKeys = out.Keys
			m.kvSel = ""
			m.kvValue = dbcore.BoundedRedisValue{}
		}
		m.requestRepaint()
	}
	// The KV value lands.
	if v, err, ok := m.kvValueState.Take(); ok {
		m.kvValueLoading = false
		if err != nil {
			m.kvErr = firstLine(err.Error())
		} else {
			m.kvErr = ""
			m.kvValue = v
			m.kvSelKind = v.Value.Type
		}
		m.requestRepaint()
	}
	// The KV admin op lands: report it and refresh the current page.
	if op, err, ok := m.kvAdminState.Take(); ok {
		if err != nil {
			m.toast.Show(tr("键操作失败"), firstLine(err.Error()), ui.ToastError)
		} else {
			switch op {
			case "delete":
				m.toast.Show(tr("键已删除"), m.kvSel, ui.ToastSuccess)
				m.kvSel = ""
			case "rename":
				m.toast.Show(tr("键已重命名"), m.kvSel+" → "+m.kvRenameText, ui.ToastSuccess)
				m.kvSel = m.kvRenameText
			case "ttl":
				m.toast.Show(tr("TTL 已更新"), m.kvSel, ui.ToastSuccess)
			}
			m.startKVScan(m.kvCursor, false)
		}
		m.requestRepaint()
	}
	// The batch edit lands: report and refresh the browsed page.
	if out, err, ok := m.batch.Take(); ok {
		m.batchApplying = false
		if err != nil {
			m.batchErr = firstLine(err.Error())
			m.toast.Show(tr("批量编辑失败"), m.batchErr, ui.ToastError)
		} else {
			m.batchOpen = false
			m.toast.Show(tr("批量编辑完成"), fmt.Sprintf(tr("%d 条 UPDATE"), out.Count), ui.ToastSuccess)
			m.startBrowse(m.browseSchema, m.browseTable, 1)
		}
		m.requestRepaint()
	}
	// The data comparison lands: keep the report or the reason it failed.
	if rep, err, ok := m.cmp.Take(); ok {
		m.cmpRunning = false
		if err != nil {
			m.cmpErr = firstLine(err.Error())
		} else {
			m.cmpErr = ""
			m.rowDiffReport = rep
		}
		m.requestRepaint()
	}
	// The transfer lands: report and refresh the catalog when a table was created.
	if out, err, ok := m.xfer.Take(); ok {
		m.xferRunning = false
		if err != nil {
			m.xferErr = firstLine(err.Error())
			m.toast.Show(tr("数据传输失败"), m.xferErr, ui.ToastError)
		} else {
			m.xferOpen = false
			note := fmt.Sprintf(tr("%d 行 → %s.%s"), out.Rows, m.xferDstConn, m.xferDstTable)
			if out.Created {
				note += tr("（已建表）")
			}
			m.toast.Show(tr("传输完成"), note, ui.ToastSuccess)
			if m.xferDstConn == m.activeKey && out.Created {
				m.startLoad()
			}
		}
		m.requestRepaint()
	}
	// The whole-database sync lands: report per table, and reload the target's
	// catalog when it is the connection now displayed.
	if out, err, ok := m.syncState.Take(); ok {
		m.syncLanding(out, err)
		m.requestRepaint()
	}
	// The multi-table export lands: report files written, name any table
	// whose rows did not all fit the bound, close the wizard.
	if out, err, ok := m.multi.Take(); ok {
		m.multiRunning = false
		if err != nil || out.Err != "" {
			msg := out.Err
			if err != nil {
				msg = firstLine(err.Error())
			}
			m.multiErr = msg
			m.toast.Show(tr("多表导出出错"), msg, ui.ToastError)
		} else {
			m.multiOpen = false
			m.multiDone = fmt.Sprintf(tr("已导出 %d 个文件"), out.Files)
			// A short file that says nothing is the failure this line
			// prevents: the user cannot tell a full export from a
			// truncated one by looking at the file.
			if len(out.Dropped) > 0 {
				m.multiDropped = out.Dropped
				multiCap := resolveExportCap(m.settings.ExportRowLimit)
				m.multiDone += " · " + fmt.Sprintf(tr("%d 张表达到导出上限"), len(out.Dropped))
				m.toast.Show(tr("部分表被截断"),
					fmt.Sprintf(tr("%d 张表达到上限 %s 行，其余行未导出"), len(out.Dropped), formatThousands(multiCap)),
					ui.ToastWarning)
			} else {
				m.multiDropped = nil
				m.toast.Show(tr("多表导出完成"), m.multiDone, ui.ToastSuccess)
			}
		}
		m.requestRepaint()
	}
	// The AI generation lands. Only the answer is shown: a model that wraps
	// SQL in prose is normal, and the raw text stays available for review.
	if out, err, ok := m.aiGen.Take(); ok {
		m.aiBusy = false
		// A comparison owns the answer: it records the result per model and
		// starts the next one, instead of filling the single-answer fields.
		if m.aiCompareRunning() {
			m.aiCompareLanding(out, err)
			m.requestRepaint()
			return
		}
		turn := aiTurn{
			Question: m.aiGenKey.question,
			Provider: string(m.aiGenKey.provider),
			Model:    m.aiGenKey.model,
			Usage:    out.Usage,
		}
		m.aiTotalUsage.Add(out.Usage)
		if err != nil {
			turn.Err = firstLine(err.Error())
			m.aiErr = turn.Err
			m.aiSQL = ""
			m.aiRaw = ""
		} else {
			turn.Raw = out.Response
			m.aiRaw = out.Response
			if out.SQL == "" {
				turn.Err = tr("模型没有给出 SQL；看原文自行取用或换个问法。")
				m.aiErr = turn.Err
				m.aiSQL = ""
			} else {
				turn.SQL = out.SQL
				m.aiSQL = out.SQL
				m.aiErr = ""
				m.settings.AIProvider = string(m.aiGenKey.provider)
				m.settings.AIURL = m.aiGenKey.base
				saveSettings(m.settings)
			}
		}
		m.aiHist.add(turn)
		// An "@ai" directive rewrites its own line: the answer was asked for
		// in the editor, so it lands in the editor.
		if m.aiCommandPending != nil {
			m.finishAICommand(turn.SQL)
			m.requestRepaint()
		}
		// An explain-or-fix answer carries something extra: the corrected
		// statement (fix) or the prose (explain), kept separately so the
		// dialog can offer "apply" for one and plain reading for the other.
		if m.aiFixKind == aiFixStatement || m.aiFixKind == aiExplainStatement || m.aiFixKind == aiExplainError {
			m.storeAIFixAnswer(m.aiFixKind, aiGenerateResult{SQL: turn.SQL, Response: turn.Raw})
		}
		m.requestRepaint()
	}
	// The dialog's test probe lands: the result is the dialog's message.
	if _, err, ok := m.testConnState.Take(); ok && m.testGen != 0 {
		m.testing = false
		if err != nil {
			if m.handleSSHHostKeyError(err, m.testConnKey, true) {
				m.dialogErr = ""
				m.requestRepaint()
			} else {
				m.dialogErr = "测试失败：" + firstLine(err.Error())
			}
		} else {
			m.dialogErr = ""
			m.testOk = "连接成功"
		}
	}
	// The adoption pass may have changed the connection map; the history pane
	// may have a new entry to show. Re-derive the frame's caches once, here.
	m.refreshDerivedViews()
}
