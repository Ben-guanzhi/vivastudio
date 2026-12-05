package main

// market30.go —— v5 #12 市场 3.0 的纯数据层。
//
// 口径（architecture-redesign-v5 §任务 12）：license 展示与选择（安装时）、
// metering 面板（开发者自助查量）、结算契约客户端（沙箱/模拟，不落地真钱流）。
//
// 为什么用镜像 shape 而不是直接 import 生成产物：workspace-spec 已发布模块
// v0.5.0 不含 economic 类型（只在本工作区的未提交树里）。直接 import 会让
// single-repo 构建失败。这里定义与 proto 同构的本地 shape，生成产物发布后
// 调用方换成 spec.LicenseSpec/... 即可零改动接入——是映射，不是对拍语义。
//
// 铁律一（诚实）：无数据 → 显示「—」；不冒充真实结算；不打印假 0。
// 铁律二（安全）：结算走沙箱；本层不持有任何密钥、不发真实支付请求。

import (
	"fmt"
	"sort"
)

// ---- license（镜像 economic.proto LicenseKind / LicenseSpec） ----

// LicenseKind 与 proto LicenseKind 枚举同构。
type LicenseKind int32

const (
	LicenseKindPerSeat LicenseKind = 0
	LicenseKindSite    LicenseKind = 1
	LicenseKindOEM     LicenseKind = 2
	LicenseKindTrial   LicenseKind = 3
)

// String 是稳定的人读名（进 tr() 的键）。
func (k LicenseKind) String() string {
	switch k {
	case LicenseKindPerSeat:
		return "per-seat"
	case LicenseKindSite:
		return "site"
	case LicenseKindOEM:
		return "oem"
	case LicenseKindTrial:
		return "trial"
	}
	return "unknown"
}

// LicenseSpec 与 proto LicenseSpec 同构（最小可见面）。
type LicenseSpec struct {
	Kind      LicenseKind `json:"kind"`
	Seats     int32       `json:"seats,omitempty"`
	ExpiresAt string      `json:"expires_at,omitempty"`
	SpdxSkuID string      `json:"spdx_sku_id,omitempty"`
	PluginID  string      `json:"plugin_id,omitempty"`
}

// LicenseChoice 是一次安装期选择的可选项（UI 纯数据）。
type LicenseChoice struct {
	Spec        LicenseSpec `json:"spec"`
	Label       string      `json:"label"`
	Description string      `json:"description"`
	Selectable  bool        `json:"selectable"`
}

// licenseChoices 给出某插件可选的 license 形态清单。这是纯数据，供 UI
// 渲染「安装时选择」；不发起网络、不校验密钥。
func licenseChoices(pluginID string, trialAvailable bool) []LicenseChoice {
	out := []LicenseChoice{
		{
			Spec:        LicenseSpec{Kind: LicenseKindPerSeat, PluginID: pluginID},
			Label:       tr("按席位授权"),
			Description: tr("每个并发席位一个授权，适合团队逐步扩容"),
			Selectable:  true,
		},
		{
			Spec:        LicenseSpec{Kind: LicenseKindSite, PluginID: pluginID},
			Label:       tr("站点授权"),
			Description: tr("整站点不限席位，适合固定团队规模"),
			Selectable:  true,
		},
		{
			Spec:        LicenseSpec{Kind: LicenseKindOEM, PluginID: pluginID},
			Label:       tr("OEM 分发"),
			Description: tr("随产品再分发，需单独商务约定"),
			Selectable:  true,
		},
	}
	if trialAvailable {
		out = append(out, LicenseChoice{
			Spec:        LicenseSpec{Kind: LicenseKindTrial, PluginID: pluginID},
			Label:       tr("试用"),
			Description: tr("限时全功能试用，到期后转正式授权"),
			Selectable:  true,
		})
	}
	return out
}

// licenseSummary 是市场面板里一行 license 的可读摘要；缺字段用「—」。
func licenseSummary(spec LicenseSpec) []string {
	lines := []string{tr("授权形态") + ": " + spec.Kind.String()}
	if spec.Seats > 0 {
		lines = append(lines, tr("席位")+": "+itoa(int(spec.Seats)))
	} else {
		lines = append(lines, tr("席位")+": "+orDash(""))
	}
	expires := spec.ExpiresAt
	if expires == "" {
		expires = tr("永久")
	}
	lines = append(lines, tr("到期")+": "+expires)
	if spec.SpdxSkuID != "" {
		lines = append(lines, tr("SKU")+": "+spec.SpdxSkuID)
	}
	return lines
}

// ---- metering（镜像 economic.proto MeteringEvent / MeteringBatch） ----

// MeteringEvent 与 proto MeteringEvent 同构（契约六字段，无查询文本）。
type MeteringEvent struct {
	PluginID   string `json:"plugin_id"`
	Version    string `json:"version"`
	Feature    string `json:"feature"`
	Count      int64  `json:"count"`
	Period     string `json:"period"`
	DeviceHash string `json:"device_hash"`
}

// MeteringBatch 与 proto MeteringBatch 同构。
type MeteringBatch struct {
	PluginID   string          `json:"plugin_id"`
	Version    string          `json:"version"`
	Events     []MeteringEvent `json:"events"`
	BatchID    string          `json:"batch_id"`
	ReportedAt string          `json:"reported_at,omitempty"`
}

// MeteringRow 是面板的一行（按 feature 聚合）。
type MeteringRow struct {
	Feature string `json:"feature"`
	Count   int64  `json:"count"`
	Period  string `json:"period"`
}

// meteringRows 把 batch 聚合成面板行；空 batch 返回空切片（UI 显示「—」）。
// 聚合在 UI 侧只做展示，真实聚合在 plugin-runtime 的聚合器（v5 #6）。
func meteringRows(b *MeteringBatch) []MeteringRow {
	if b == nil || len(b.Events) == 0 {
		return nil
	}
	agg := map[string]*MeteringRow{}
	for _, e := range b.Events {
		key := e.Feature + "\x00" + e.Period
		row, ok := agg[key]
		if !ok {
			row = &MeteringRow{Feature: e.Feature, Period: e.Period}
			agg[key] = row
		}
		row.Count += e.Count
	}
	out := make([]MeteringRow, 0, len(agg))
	for _, row := range agg {
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Feature != out[j].Feature {
			return out[i].Feature < out[j].Feature
		}
		return out[i].Period < out[j].Period
	})
	return out
}

// meteringTotal 返回面板总计；空 batch 返回 (0, false)，调用方据此显示「—」
// 而不是假 0（铁律一）。
func meteringTotal(b *MeteringBatch) (int64, bool) {
	rows := meteringRows(b)
	if len(rows) == 0 {
		return 0, false
	}
	var total int64
	for _, r := range rows {
		total += r.Count
	}
	return total, true
}

// ---- settlement（镜像 economic.proto Settlement*，沙箱/模拟） ----

// SettlementStatus 与 proto SettlementStatus 枚举同构。
type SettlementStatus int32

const (
	SettlementStatusPending  SettlementStatus = 0
	SettlementStatusSettled  SettlementStatus = 1
	SettlementStatusDisputed SettlementStatus = 2
	SettlementStatusFailed   SettlementStatus = 3
)

func (s SettlementStatus) String() string {
	switch s {
	case SettlementStatusPending:
		return "pending"
	case SettlementStatusSettled:
		return "settled"
	case SettlementStatusDisputed:
		return "disputed"
	case SettlementStatusFailed:
		return "failed"
	}
	return "unknown"
}

// SettlementLine 与 proto SettlementLine 同构。
type SettlementLine struct {
	Feature     string `json:"feature"`
	Quantity    int64  `json:"quantity"`
	UnitCents   int64  `json:"unit_cents"`
	AmountCents int64  `json:"amount_cents"`
}

// SettlementStatement 与 proto SettlementStatement 同构。
type SettlementStatement struct {
	StatementID string           `json:"statement_id"`
	Period      string           `json:"period"`
	Lines       []SettlementLine `json:"lines"`
	TotalCents  int64            `json:"total_cents"`
	Status      SettlementStatus `json:"status"`
	Currency    string           `json:"currency"`
}

// SettlementClient 是结算契约客户端。**沙箱/模拟：不接真钱流。**
//
// 真实结算由后端服务承担，本客户端只做契约形状 + 展示。任何 Put 都必须
// 标明 Sandbox=true，否则调用方应拒绝（测试断言此边界）。
type SettlementClient struct {
	// Sandbox 必须为 true；本层不发真实支付网络请求。
	Sandbox bool
}

// NewSandboxSettlementClient 返回沙箱结算客户端。生产接入前必须先经 RFC。
func NewSandboxSettlementClient() *SettlementClient {
	return &SettlementClient{Sandbox: true}
}

// settlementStatement 返回一份模拟对账单（沙箱）。无数据时返回空 statement，
// 调用方显示「—」而不是假金额（铁律一）。
func (c *SettlementClient) settlementStatement(period string, batch *MeteringBatch) SettlementStatement {
	st := SettlementStatement{StatementID: "sandbox-" + period, Period: period, Currency: "CNY", Status: SettlementStatusPending}
	if !c.Sandbox {
		// 非沙箱未接入后端：如实标 failed，不冒充已结算。
		st.Status = SettlementStatusFailed
		return st
	}
	rows := meteringRows(batch)
	for _, r := range rows {
		// 沙箱单价固定为 0：明确「不产生真实金额」，而非编造价格。
		st.Lines = append(st.Lines, SettlementLine{
			Feature: r.Feature, Quantity: r.Count, UnitCents: 0, AmountCents: 0,
		})
	}
	return st
}

// settlementSummary 把对账单转成 UI 行；金额为 0 时显式标注「沙箱」。
func (c *SettlementClient) settlementSummary(st SettlementStatement) []string {
	lines := []string{
		tr("对账单") + ": " + st.StatementID,
		tr("期间") + ": " + st.Period,
		tr("状态") + ": " + st.Status.String(),
	}
	if len(st.Lines) == 0 {
		lines = append(lines, tr("明细")+": "+orDash(""))
		return lines
	}
	for _, l := range st.Lines {
		lines = append(lines, tr("明细")+": "+l.Feature+" × "+itoa(int(l.Quantity)))
	}
	if st.TotalCents == 0 {
		lines = append(lines, tr("金额")+": "+tr("沙箱（不产生真实金额）"))
	} else {
		lines = append(lines, tr("金额")+": "+formatCents(st.TotalCents, st.Currency))
	}
	return lines
}

func formatCents(cents int64, currency string) string {
	return itoa(int(cents/100)) + "." + pad2(int(cents%100)) + " " + currency
}

func pad2(n int) string {
	if n < 0 {
		n = -n
	}
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}

// ---- v6 #13：market 3.5 region 合规客户端 + 收入透明面板 ----

// Currency 与 proto economic v1.1 Currency 枚举同构（多币种）。
type Currency int32

const (
	CurrencyUnspecified Currency = 0
	CurrencyCNY         Currency = 1
	CurrencyUSD         Currency = 2
	CurrencyEUR         Currency = 3
	CurrencyJPY         Currency = 4
	CurrencyGBP         Currency = 5
)

func (c Currency) String() string {
	switch c {
	case CurrencyCNY:
		return "CNY"
	case CurrencyUSD:
		return "USD"
	case CurrencyEUR:
		return "EUR"
	case CurrencyJPY:
		return "JPY"
	case CurrencyGBP:
		return "GBP"
	}
	return "UNSPECIFIED"
}

// RegionComplianceCheck 镜像 v6 #3 economic v1.1 RegionComplianceCheck（schema 三路
// 生成 + conformance 已覆盖；本地纯数据层镜像同构形状，生成产物发布后零改动切换）。
type RegionComplianceCheck struct {
	RegionCode       string   `json:"region_code"`
	SettlementEntity string   `json:"settlement_entity"`
	DeliveryMode     string   `json:"delivery_mode"`
	TaxKind          string   `json:"tax_kind"`
	TaxRate          float64  `json:"tax_rate"`
	Currency         Currency `json:"currency"`
	HasTaxId         bool     `json:"has_tax_id"`
}

// valid 是 region 合规的纯数据断言（对应 conformance region-compliance 用例）：
// 结算主体必须可路由、税率在 [0,1]、非 NONE 交付必须有税号、货币非空。
func (r *RegionComplianceCheck) valid() bool {
	if r.RegionCode == "" {
		return false
	}
	if r.SettlementEntity == "" {
		return false
	}
	if r.TaxRate < 0 || r.TaxRate > 1 {
		return false
	}
	if r.Currency == 0 {
		return false
	}
	if r.DeliveryMode != "NONE" && !r.HasTaxId {
		return false
	}
	return true
}

// Check 对一份 region 配置做合规校验（沙箱区域演练用）。
func (r *RegionComplianceCheck) Check() bool {
	if r == nil {
		return false
	}
	return r.valid()
}

// RegionClient 是 v6 #13 区域合规客户端：消费 economic v1.1 region 字段。
// 只做契约形状 + 合规校验；真实结算与合规主体仍在外部（v6 §八）。
type RegionClient struct {
	// 沙箱演练标记：区域字段只用于未来真实结算预备，不产生真实结算。
	Sandbox bool
}

// NewRegionClient 返回沙箱区域客户端。
func NewRegionClient() *RegionClient { return &RegionClient{Sandbox: true} }

// Route 把 region 配置路由到结算主体。
func (c *RegionClient) Route(rc *RegionComplianceCheck) (string, error) {
	if !c.Sandbox {
		return "", fmt.Errorf("EMBEDDED_REGION_SANDBOX_REQUIRED: production settlement needs an external region endpoint; sandbox only")
	}
	if !rc.Check() {
		return "", fmt.Errorf("region not compliant: settlement entity must be routable, tax rate in [0,1], non-NONE delivery must have tax id")
	}
	return rc.SettlementEntity, nil
}

// RevenuePanel 是开发者收入透明面板的数据结构（metering → 结算对账展示）。
// 数据与聚合器（v5 #6）结构一致；金额为 0 时显式标注沙箱（铁律一）。
type RevenuePanel struct {
	PluginID   string           `json:"plugin_id"`
	Period     string           `json:"period"`
	TotalCount int64            `json:"total_count"`
	TotalCents int64            `json:"total_cents"` // 沙箱恒 0
	Status     SettlementStatus `json:"status"`
	Sandbox    bool             `json:"sandbox"`
}

// BuildRevenuePanel 由 metering batch + 沙箱结算对账单构造面板。
func (c *RegionClient) BuildRevenuePanel(period string, batch *MeteringBatch, stmt SettlementStatement) RevenuePanel {
	var count int64
	if rows := meteringRows(batch); len(rows) > 0 {
		for _, r := range rows {
			count += r.Count
		}
	}
	return RevenuePanel{
		PluginID:   "",
		Period:     period,
		TotalCount: count,
		TotalCents: stmt.TotalCents,
		Status:     stmt.Status,
		Sandbox:    c.Sandbox,
	}
}

// revenueSummary 把面板转成 UI 行；沙箱时金额标注「沙箱」（铁律一）。
func (p RevenuePanel) revenueSummary() []string {
	lines := []string{
		tr("插件") + ": " + p.PluginID,
		tr("期间") + ": " + p.Period,
		tr("用量") + ": " + itoa(int(p.TotalCount)),
	}
	if p.TotalCents == 0 {
		lines = append(lines, tr("金额")+": "+tr("沙箱（不产生真实金额）"))
	}
	return lines
}

// RegionVerdict 是区域合规审查结果（供 UI/审计展示）。
func (c *RegionClient) RegionVerdict(rc *RegionComplianceCheck) string {
	if rc == nil || !rc.valid() {
		return "不符合"
	}
	return "合规"
}
