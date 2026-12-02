// Copyright 2021 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

// defaultI18nLangNames must be a slice, we need the order
var defaultI18nLangNames = []string{
	"en-US", "English",
	"bg", "Български",
	"cs-CZ", "Čeština",
	"da", "Dansk",
	"de-DE", "Deutsch",
	"el-GR", "Ελληνικά",
	"eo", "Esperanto",
	"es-ES", "Español",
	"fa-IR", "فارسی",
	"fi-FI", "Suomi",
	"fil", "Filipino",
	"fr-FR", "Français",
	"hu-HU", "Magyar nyelv",
	"id-ID", "Bahasa Indonesia",
	"it-IT", "Italiano",
	"ja-JP", "日本語",
	"ko-KR", "한국어",
	"lv-LV", "Latviešu",
	"nb", "Norsk bokmål",
	"nds", "Plattdüütsch",
	"nl-NL", "Nederlands",
	"pl-PL", "Polski",
	"pt-BR", "Português do Brasil",
	"pt-PT", "Português de Portugal",
	"ru-RU", "Русский",
	"sl", "Slovenščina",
	"sv-SE", "Svenska",
	"tr-TR", "Türkçe",
	"uk-UA", "Українська",
	"zh-CN", "简体中文",
	"zh-HK", "繁體中文（香港）",
	"zh-TW", "繁體中文（台灣）",
}

func defaultI18nLangs() (res []string) {
	for i := 0; i < len(defaultI18nLangNames); i += 2 {
		res = append(res, defaultI18nLangNames[i])
	}
	return res
}

func defaultI18nNames() (res []string) {
	for i := 0; i < len(defaultI18nLangNames); i += 2 {
		res = append(res, defaultI18nLangNames[i+1])
	}
	return res
}

var (
	// I18n settings
	Langs []string
	Names []string
)

func loadI18nFrom(rootCfg ConfigProvider) {
	Langs = rootCfg.Section("i18n").Key("LANGS").Strings(",")
	if len(Langs) == 0 {
		Langs = defaultI18nLangs()
	}
	Names = rootCfg.Section("i18n").Key("NAMES").Strings(",")
	if len(Names) == 0 {
		Names = defaultI18nNames()
	}
}
