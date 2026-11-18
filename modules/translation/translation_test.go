// Copyright 2023 The Gitea Authors. All rights reserved.
// Copyright 2024 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package translation

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"forgejo.org/modules/setting"
	"forgejo.org/modules/translation/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mkdir(t *testing.T, elems ...string) {
	require.NoError(t, os.MkdirAll(filepath.Join(elems...), 0o755))
}

func write(t *testing.T, content string, elems ...string) {
	require.NoError(t, os.WriteFile(filepath.Join(elems...), []byte(content), 0o644))
}

func TestTrSize(t *testing.T) {
	l := NewLocale("")
	size := int64(1)
	assert.Equal(t, "1 munits.data.b", l.TrSize(size).String())
	size *= 2048
	assert.Equal(t, "2 munits.data.kib", l.TrSize(size).String())
	size *= 2048
	assert.Equal(t, "4 munits.data.mib", l.TrSize(size).String())
	size *= 2048
	assert.Equal(t, "8 munits.data.gib", l.TrSize(size).String())
	size *= 2048
	assert.Equal(t, "16 munits.data.tib", l.TrSize(size).String())
	size *= 2048
	assert.Equal(t, "32 munits.data.pib", l.TrSize(size).String())
	size *= 128
	assert.Equal(t, "4 munits.data.eib", l.TrSize(size).String())
}

func TestPrettyNumber(t *testing.T) {
	i18n.ResetDefaultLocales()

	allLangMap = make(map[string]*LangType)
	allLangMap["id-ID"] = &LangType{Lang: "id-ID", Name: "Bahasa Indonesia"}

	l := NewLocale("id-ID")
	assert.Equal(t, "1.000.000", l.PrettyNumber(1000000))
	assert.Equal(t, "1.000.000,1", l.PrettyNumber(1000000.1))
	assert.Equal(t, "1.000.000", l.PrettyNumber("1000000"))
	assert.Equal(t, "1.000.000", l.PrettyNumber("1000000.0"))
	assert.Equal(t, "1.000.000,1", l.PrettyNumber("1000000.1"))

	l = NewLocale("nosuch")
	assert.Equal(t, "1,000,000", l.PrettyNumber(1000000))
	assert.Equal(t, "1,000,000.1", l.PrettyNumber(1000000.1))
}

func TestLocalePrecedence(t *testing.T) {
	key := "test.one"
	deTr := "eins"
	deAlt := "einse"
	enTr := "one"
	enAlt := "1"
	filenameDE := "locale_de-DE.json"
	filenameEN := "locale_en-US.json"
	localeDE := "de-DE"
	localeEN := "en-US"

	t.Run("Precedence of custom non english translation", func(t *testing.T) {
		baseDir := t.TempDir()

		options := baseDir + "/" + "options"
		custom := baseDir + "/" + "custom"
		builtInLn := options + "/" + "locale_next"
		customLn := custom + "/" + "options" + "/" + "locale_next"
		setting.StaticRootPath = baseDir
		setting.CustomPath = custom
		setting.Names = []string{"English", "German"}
		setting.Langs = []string{"en-US", "de-DE"}

		mkdir(t, builtInLn)
		mkdir(t, customLn)

		localeDEBuiltin := fmt.Sprintf("{ \"%s\": \"%s\" }", key, deTr)
		localeDECustom := fmt.Sprintf("{ \"%s\": \"%s\" }", key, deAlt)

		localeENBuiltin := fmt.Sprintf("{ \"%s\": \"%s\" }", key, enTr)
		localeENCustom := fmt.Sprintf("{ \"%s\": \"%s\" }", key, enAlt)

		write(t, localeDEBuiltin, builtInLn, filenameDE)
		write(t, localeDECustom, customLn, filenameDE)
		write(t, localeENBuiltin, builtInLn, filenameEN)
		write(t, localeENCustom, customLn, filenameEN)

		refreshLocales()
		tl, _ := i18n.DefaultLocales.Locale(localeDE)
		assert.Equal(t, deAlt, tl.TrString(key))
	})

	t.Run("Precedence of custom english translation", func(t *testing.T) {
		baseDir := t.TempDir()

		options := baseDir + "/" + "options"
		custom := baseDir + "/" + "custom"
		builtInLn := options + "/" + "locale_next"
		customLn := custom + "/" + "options" + "/" + "locale_next"
		setting.StaticRootPath = baseDir
		setting.CustomPath = custom
		setting.Names = []string{"English", "German"}
		setting.Langs = []string{"en-US", "de-DE"}

		mkdir(t, builtInLn)
		mkdir(t, customLn)

		localeENBuiltin := fmt.Sprintf("{ \"%s\": \"%s\" }", key, enTr)
		localeENCustom := fmt.Sprintf("{ \"%s\": \"%s\" }", key, enAlt)

		write(t, localeENBuiltin, builtInLn, filenameEN)
		write(t, localeENCustom, customLn, filenameEN)

		refreshLocales()
		tl, _ := i18n.DefaultLocales.Locale(localeEN)
		assert.Equal(t, enAlt, tl.TrString(key))
	})

	t.Run("Precedence of non english translation", func(t *testing.T) {
		baseDir := t.TempDir()

		options := baseDir + "/" + "options"
		custom := baseDir + "/" + "custom"
		builtInLn := options + "/" + "locale_next"
		customLn := custom + "/" + "options" + "/" + "locale_next"
		setting.StaticRootPath = baseDir
		setting.CustomPath = custom
		setting.Names = []string{"English", "German"}
		setting.Langs = []string{"en-US", "de-DE"}

		mkdir(t, builtInLn)
		mkdir(t, customLn)

		localeDEBuiltin := fmt.Sprintf("{ \"%s\": \"%s\" }", key, deTr)
		localeENBuiltin := fmt.Sprintf("{ \"%s\": \"%s\" }", key, enTr)
		localeENCustom := fmt.Sprintf("{ \"%s\": \"%s\" }", key, enAlt)

		write(t, localeDEBuiltin, builtInLn, filenameDE)
		write(t, localeENBuiltin, builtInLn, filenameEN)
		write(t, localeENCustom, customLn, filenameEN)

		refreshLocales()
		tl, _ := i18n.DefaultLocales.Locale(localeDE)
		assert.Equal(t, deTr, tl.TrString(key))
	})
}
