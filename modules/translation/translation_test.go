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
	/* Idea
	- 4 possible files in precedence sequence:
		- 1 Translated string from `$FORGEJO_CUSTOM/custom/options/locale_next/locale_*.json`
		- 2 Translated string from `options/locale_next/locale_*.json`
		- 3 English string from `$FORGEJO_CUSTOM/custom/options/locale_next/locale_en-US.json`
		- 4 English string from `options/locale_next/locale_en-US.json`
	Testcases
		- 1 exists, has key
			- 2, 3, 4 exist and have key too
			- key(1) should take precedence
		- 1 exists, has key
			- 2, 3, 4 exist and don't have key
			- key(1) should be in locale
		- 1 exist, has key
			- 2, 3, 4, exist but only 2 or 3 or 4 have key
			- key(1) should take precedence
		- 1 exist, does not have key
			- 2, 3, 4 exist and have key
			- key(2) should take precedence
		- 1 not exist
			- 2, 3, 4 exist and have key
			- key(2) should take precedence
	Prep
		- How do I Write file to $FORGEJO_CUSTOM/custom/options/locale_next/locale_de-DE.json in test?
			- custom and internal files are looked for in same folder in unit test
		- get common key from options/locale_next/locale_*.json
	*/

	// AssetFS expects paths
	// - "/home/erik/repo/extern/telekom_mms/forgejo/modules/translation/custom/options"
	// - "/home/erik/repo/extern/telekom_mms/forgejo/modules/translation/options"

	// Now we could do small test cases
	// where we write json files to the given dirs
	// and let the loading logic do the loading
	// and then check if keys exist or not
	// and maybe do translations

	// Set custom path to custom

	key := "test.one"
	deTr := "eins"
	deAlt := "einse"
	enTr := "one"
	enAlt := "1"
	filenameDE := "locale_de-DE.json"
	filenameEN := "locale_en-US.json"
	localeDE := "de-DE"
	//localeEN := "en-US"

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

}
