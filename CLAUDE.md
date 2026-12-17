# VivaStudio（DBeaver CE 复刻，Go 桌面客户端）

宿主只内置 SQLite/Redis；其余 10 个引擎走 `cmd/viva-sqlplugin`（独立 Go module）；
UI 框架在 `viva-local/`（go.mod replace，改动须留 README）。
发布包固定两个可执行文件：`vivastudio.exe` + `vivastudio-sqlplugin.exe`。

## 铁律（违反任一条，产出作废）
1. 不许假绿：断言必须读回数据库，不得靠 skip 冒充通过。
2. 缺哪格给哪格：不把"没有"说成零，不返回空列表冒充"无"。
3. 永不拼接 SQL：用户字节走绑定参数，标识符按方言引用（`ident.go` 唯一规则）。
4. 方言差异是语义：先查 `docs/dialect-facts.md`，表里没有就先探针（测完即删）再写实现。
5. 内核缺陷不绕过：登记 `docs/upstream-dbcore-issues.md`，不用客户端 hack 掩盖。

## 工程约束
- 宿主与插件的协议不可破坏兼容。
- 文件保持小而聚焦，文件头部写状态与阶段。
- 凭证不进源码、文档、日志。
- 禁止 sleep / 忙等等待 UI 就绪，用条件变量或事件。

## 开工
读 `build.md` 最新一节 → `docs/dbeaver-ce-gap-analysis.md`。
里程碑明细见 `docs/roadmap.md`：按序推进，不跨里程碑顺手实现。
引擎配方（会话视图、kill、EXPLAIN）必须真机逐条探测后再接线。

## DoD
```bash
go build ./... && go vet ./...
go run github.com/vivaui/viva/cmd/viva@v0.6.5 vet .   # 版本以 CI 锁的为准
go test -count=1 ./...
(cd cmd/viva-sqlplugin && GOWORK=off go vet ./... && GOWORK=off go test -count=1 ./...)
```
live 测试默认 skip；布防方式与变量名以代码里的 `os.Getenv` 为准，别凭记忆写。
交付必须含：改动文件 / 测试数量变化 / 真机证据 / **已知限制与未做清单**。

## 沟通
结论先行：做了什么、验证了什么、还差什么。
不确定就说不确定，引用文件/行号/服务器版本作证据。
