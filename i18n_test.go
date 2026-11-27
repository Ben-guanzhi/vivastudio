package main

import (
	"strings"
	"testing"
)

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
	if setLanguage("xx") || uiLang != "zh" {
		t.Fatal("unknown language must be rejected without changing state")
	}
	if languageLabel("en") != "English" || languageLabel("zh") != "中文" {
		t.Fatalf("labels: %q / %q", languageLabel("en"), languageLabel("zh"))
	}
	// 25 selectable languages: zh + en (full) + 23 core-coverage.
	if len(languageCodes()) != 25 {
		t.Fatalf("codes = %d (%v)", len(languageCodes()), languageCodes())
	}
	if !setLanguage("ja") || uiLang != "ja" {
		t.Fatal("ja must be selectable")
	}
}

func TestCoreTranslations(t *testing.T) {
	old := uiLang
	defer func() { uiLang = old }()
	// Every core word must translate in every selectable language except zh
	// (the source) and en (supplied by the full dictionary, not the core row).
	for source, row := range coreTranslations {
		for _, spec := range coreLanguages {
			if spec.Code == "zh" || spec.Code == "en" {
				continue
			}
			if strings.TrimSpace(row[spec.Code]) == "" {
				t.Errorf("core word %q missing in %s", source, spec.Code)
			}
		}
	}
	// tr must pick the core translation for a non-English language.
	uiLang = "ja"
	if got := tr("运行"); got != "実行" {
		t.Fatalf("ja 运行 = %q", got)
	}
	uiLang = "de"
	if got := tr("停止"); got != "Stopp" {
		t.Fatalf("de 停止 = %q", got)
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
