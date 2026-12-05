package main

import (
	"reflect"
	"testing"
)

// ---- v5 #12：license 展示与选择 ----

func TestLicenseChoicesCoverKinds(t *testing.T) {
	choices := licenseChoices("mysql", true)
	if len(choices) != 4 {
		t.Fatalf("expected 4 choices (per-seat/site/oem/trial), got %d", len(choices))
	}
	kinds := map[LicenseKind]bool{}
	for _, c := range choices {
		kinds[c.Spec.Kind] = true
		if !c.Selectable {
			t.Errorf("%s should be selectable", c.Spec.Kind)
		}
		if c.Label == "" || c.Description == "" {
			t.Errorf("%s missing label/description", c.Spec.Kind)
		}
	}
	for _, k := range []LicenseKind{LicenseKindPerSeat, LicenseKindSite, LicenseKindOEM, LicenseKindTrial} {
		if !kinds[k] {
			t.Errorf("missing kind %s", k)
		}
	}
}

func TestLicenseChoicesTrialOptional(t *testing.T) {
	if got := len(licenseChoices("mysql", false)); got != 3 {
		t.Fatalf("expected 3 choices without trial, got %d", got)
	}
}

func TestLicenseSummaryHonestPlaceholders(t *testing.T) {
	// 缺 seats/expires 时用「—」/「永久」，不打印假 0（铁律一）。
	lines := licenseSummary(LicenseSpec{Kind: LicenseKindPerSeat})
	joined := ""
	for _, l := range lines {
		joined += l + ";"
	}
	if !contains(joined, "per-seat") {
		t.Errorf("missing kind in summary: %s", joined)
	}
	// 席位缺失应是「—」而不是「0」。
	if contains(joined, tr("席位")+": 0") {
		t.Errorf("must not print fake zero seats: %s", joined)
	}
}

func TestLicenseKindStrings(t *testing.T) {
	cases := map[LicenseKind]string{
		LicenseKindPerSeat: "per-seat", LicenseKindSite: "site",
		LicenseKindOEM: "oem", LicenseKindTrial: "trial",
	}
	for k, want := range cases {
		if k.String() != want {
			t.Errorf("%d.String()=%s want %s", k, k.String(), want)
		}
	}
}

// ---- v5 #12：metering 面板 ----

func TestMeteringRowsAggregate(t *testing.T) {
	b := &MeteringBatch{PluginID: "mysql", Version: "1.0", Events: []MeteringEvent{
		{Feature: "query", Period: "2026-12", Count: 3},
		{Feature: "query", Period: "2026-12", Count: 4},
		{Feature: "schema", Period: "2026-12", Count: 1},
	}}
	rows := meteringRows(b)
	if len(rows) != 2 {
		t.Fatalf("expected 2 aggregated rows, got %d", len(rows))
	}
	// 排序稳定：schema < query? 按 Feature 字典序，"query" < "schema"。
	if rows[0].Feature != "query" || rows[0].Count != 7 {
		t.Errorf("query row = %+v, want count 7", rows[0])
	}
	total, ok := meteringTotal(b)
	if !ok || total != 8 {
		t.Errorf("total = %d,%v want 8,true", total, ok)
	}
}

func TestMeteringEmptyIsHonest(t *testing.T) {
	// 空 batch 必须返回 ok=false，UI 显示「—」而不是假 0（铁律一）。
	if _, ok := meteringTotal(nil); ok {
		t.Error("nil batch must report not-ok")
	}
	if _, ok := meteringTotal(&MeteringBatch{}); ok {
		t.Error("empty batch must report not-ok")
	}
	if rows := meteringRows(&MeteringBatch{}); len(rows) != 0 {
		t.Errorf("empty batch rows = %v", rows)
	}
}

func TestMeteringEventShapeHasNoQueryText(t *testing.T) {
	// 隐私红线：metering 事件结构不得含查询文本字段（与 plugin-runtime 聚合器一致）。
	// 这里用字段集合钉死契约形状。
	b := &MeteringBatch{Events: []MeteringEvent{{Feature: "query", Count: 1}}}
	_ = b
	// 反射检查字段集合。
	fields := []string{}
	typ := reflect.TypeOf(MeteringEvent{})
	for i := 0; i < typ.NumField(); i++ {
		fields = append(fields, typ.Field(i).Name)
	}
	want := map[string]bool{"PluginID": true, "Version": true, "Feature": true, "Count": true, "Period": true, "DeviceHash": true}
	if len(fields) != len(want) {
		t.Fatalf("MeteringEvent fields = %v, want exactly contract six", fields)
	}
	for _, f := range fields {
		if !want[f] {
			t.Errorf("unexpected field %s in MeteringEvent", f)
		}
	}
}

// ---- v5 #12：结算沙箱边界 ----

func TestSettlementSandboxOnly(t *testing.T) {
	b := &MeteringBatch{Events: []MeteringEvent{{Feature: "query", Period: "2026-12", Count: 5}}}
	client := NewSandboxSettlementClient()
	if !client.Sandbox {
		t.Fatal("sandbox client must have Sandbox=true")
	}
	st := client.settlementStatement("2026-12", b)
	if st.Status == SettlementStatusFailed {
		t.Errorf("sandbox must not fail: %+v", st)
	}
	if st.TotalCents != 0 {
		t.Errorf("sandbox must not produce real money, got %d cents", st.TotalCents)
	}
	if len(st.Lines) != 1 || st.Lines[0].AmountCents != 0 {
		t.Errorf("sandbox lines must be zero-amount: %+v", st.Lines)
	}
}

func TestSettlementNonSandboxHonestFailure(t *testing.T) {
	// 非沙箱未接后端时必须如实标 failed，不冒充已结算（铁律一）。
	client := &SettlementClient{Sandbox: false}
	st := client.settlementStatement("2026-12", nil)
	if st.Status != SettlementStatusFailed {
		t.Errorf("non-sandbox without backend must fail honestly, got %s", st.Status)
	}
}

func TestSettlementSummaryMarksSandbox(t *testing.T) {
	b := &MeteringBatch{Events: []MeteringEvent{{Feature: "query", Period: "2026-12", Count: 2}}}
	c := NewSandboxSettlementClient()
	lines := c.settlementSummary(c.settlementStatement("2026-12", b))
	joined := ""
	for _, l := range lines {
		joined += l + ";"
	}
	if !contains(joined, "沙箱") {
		t.Errorf("summary must mark sandbox: %s", joined)
	}
}

// ---- v6 #13：market 3.5 region 合规客户端 + 收入透明面板 ----

func TestRegionComplianceValid(t *testing.T) {
	rc := &RegionComplianceCheck{
		RegionCode: "CN", SettlementEntity: "entity-cn", DeliveryMode: "ELECTRONIC",
		TaxKind: "VAT", TaxRate: 0.13, Currency: CurrencyCNY, HasTaxId: true,
	}
	if !rc.Check() {
		t.Fatal("compliant region must pass")
	}
	// 非法：缺结算主体
	bad := &RegionComplianceCheck{RegionCode: "CN", DeliveryMode: "ELECTRONIC", TaxKind: "VAT", TaxRate: 0.13, Currency: CurrencyCNY, HasTaxId: true}
	if bad.Check() {
		t.Fatal("missing settlement entity must fail")
	}
	// 非法：税率越界
	bad2 := &RegionComplianceCheck{RegionCode: "CN", SettlementEntity: "entity-cn", DeliveryMode: "ELECTRONIC", TaxKind: "VAT", TaxRate: 1.5, Currency: CurrencyCNY, HasTaxId: true}
	if bad2.Check() {
		t.Fatal("out-of-range tax rate must fail")
	}
}

func TestRegionClientSandboxRoute(t *testing.T) {
	c := NewRegionClient()
	rc := &RegionComplianceCheck{
		RegionCode: "CN", SettlementEntity: "entity-cn", DeliveryMode: "ELECTRONIC",
		TaxKind: "VAT", TaxRate: 0.13, Currency: CurrencyCNY, HasTaxId: true,
	}
	entity, err := c.Route(rc)
	if err != nil {
		t.Fatalf("sandbox route error: %v", err)
	}
	if entity != "entity-cn" {
		t.Fatalf("route entity = %s, want entity-cn", entity)
	}
}

func TestRegionClientRejectsNonSandbox(t *testing.T) {
	c := &RegionClient{Sandbox: false}
	_, err := c.Route(&RegionComplianceCheck{RegionCode: "CN", SettlementEntity: "e"})
	if err == nil {
		t.Fatal("non-sandbox region must refuse (no real settlement)")
	}
}

func TestRevenuePanelHonestSandbox(t *testing.T) {
	c := NewRegionClient()
	batch := &MeteringBatch{PluginID: "mysql", Events: []MeteringEvent{{Feature: "query", Period: "2026-12", Count: 5}}}
	stmt := NewSandboxSettlementClient().settlementStatement("2026-12", batch)
	panel := c.BuildRevenuePanel("2026-12", batch, stmt)
	if panel.TotalCents != 0 {
		t.Errorf("sandbox revenue must be 0, got %d", panel.TotalCents)
	}
	if !panel.Sandbox {
		t.Error("panel must mark sandbox")
	}
	sum := panel.revenueSummary()
	joined := ""
	for _, l := range sum {
		joined += l + ";"
	}
	if !contains(joined, "沙箱") {
		t.Errorf("revenue summary must mark sandbox: %s", joined)
	}
}

func TestRegionVerdict(t *testing.T) {
	c := NewRegionClient()
	good := &RegionComplianceCheck{RegionCode: "CN", SettlementEntity: "e", DeliveryMode: "NONE", TaxRate: 0.13, Currency: CurrencyCNY}
	if got := c.RegionVerdict(good); got != "合规" {
		t.Errorf("good region verdict = %s, want 合规", got)
	}
	bad := &RegionComplianceCheck{RegionCode: "CN"}
	if got := c.RegionVerdict(bad); got != "不符合" {
		t.Errorf("bad region verdict = %s, want 不符合", got)
	}
}

