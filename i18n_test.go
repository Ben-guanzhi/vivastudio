package main

import "testing"

func TestTranslationFallback(t *testing.T) {
	old := uiLang
	defer func() { uiLang = old }()
	uiLang = "zh"
	if got := tr("运行"); got != "运行" {
		t.Fatalf("zh fallback = %q", got)
	}
	uiLang = "en"
	if got := tr("运行"); got != "Run" {
		t.Fatalf("en translate = %q", got)
	}
	// Untranslated source falls back verbatim.
	if got := tr("某个尚未翻译的长句"); got != "某个尚未翻译的长句" {
		t.Fatalf("unknown fallback = %q", got)
	}
}

func TestSetLanguage(t *testing.T) {
	old := uiLang
	defer func() { uiLang = old }()
	if !setLanguage("en") || uiLang != "en" {
		t.Fatal("set en failed")
	}
	if !setLanguage("zh") || uiLang != "zh" {
		t.Fatal("set zh failed")
	}
	if setLanguage("fr") || uiLang != "zh" {
		t.Fatal("unknown language must be rejected without changing state")
	}
	if languageLabel("en") != "English" || languageLabel("zh") != "中文" {
		t.Fatalf("labels: %q / %q", languageLabel("en"), languageLabel("zh"))
	}
	if len(languageCodes()) != 2 {
		t.Fatalf("codes = %v", languageCodes())
	}
}

func TestAllTabNamesHaveEnglish(t *testing.T) {
	for _, name := range tabNames {
		dict, ok := translations[name]
		if !ok || dict["en"] == "" {
			t.Errorf("tab %q has no English translation", name)
		}
	}
}
