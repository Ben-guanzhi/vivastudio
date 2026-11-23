package main

// i18n_plan_cmp.go — the plan comparison's strings, kept with the feature so
// the coverage scan finds them next to the code that shows them. The base
// dictionary's guard applies: an existing key is never overwritten.

func init() {
	for _, s := range [][2]string{
		{"计划对比", "Plan comparison"},
		{"左右各输入一条语句（或同一语句的两个版本），对比它们的执行计划。", "Enter a statement on each side (or two versions of one), and compare their plans."},
		{"左", "Left"},
		{"右", "Right"},
		{"原语句", "original"},
		{"改写后", "rewritten"},
		{"对比计划", "Compare plans"},
		{"两条语句都要填", "Both statements are needed"},
		{"差异位置", "Differing positions"},
		{"两个计划一致：没有可报告的差异。", "The two plans agree: nothing to report."},
		{"已变化", "changed"},
		{"仅左侧", "left only"},
		{"仅右侧", "right only"},
		{"一致", "same"},
		{"对比", "compare"},
		{"成本下降", "cost down"},
		{"成本上升", "cost up"},
		{"成本持平", "cost flat"},
		{"估算行数", "estimated rows"},
		{"（无）", "(none)"},
		{"左计划", "left plan"},
		{"右计划", "right plan"},
		{"没有连接", "No connection"},
		{"先连接一个引擎", "Connect an engine first"},
	} {
		if _, exists := translations[s[0]]; !exists {
			translations[s[0]] = map[string]string{"en": s[1]}
		}
	}
}
