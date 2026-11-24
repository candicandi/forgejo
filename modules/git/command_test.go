// Copyright 2022 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package git

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunWithContextStd(t *testing.T) {
	cmd := NewCommand(t.Context(), "--version")
	stdout, stderr, err := cmd.RunStdString(&RunOpts{})
	require.NoError(t, err)
	assert.Empty(t, stderr)
	assert.Contains(t, stdout, "git version")

	cmd = NewCommand(t.Context(), "--no-such-arg")
	stdout, stderr, err = cmd.RunStdString(&RunOpts{})
	if assert.Error(t, err) {
		assert.Equal(t, stderr, err.Stderr())
		assert.Contains(t, err.Stderr(), "unknown option:")
		assert.Contains(t, err.Error(), "exit status 129 - unknown option:")
		assert.Empty(t, stdout)
	}

	cmd = NewCommand(t.Context())
	cmd.AddDynamicArguments("-test")
	require.ErrorIs(t, cmd.Run(&RunOpts{}), ErrBrokenCommand)

	cmd = NewCommand(t.Context())
	cmd.AddDynamicArguments("--test")
	require.ErrorIs(t, cmd.Run(&RunOpts{}), ErrBrokenCommand)

	subCmd := "version"
	cmd = NewCommand(t.Context()).AddDynamicArguments(subCmd) // for test purpose only, the sub-command should never be dynamic for production
	stdout, stderr, err = cmd.RunStdString(&RunOpts{})
	require.NoError(t, err)
	assert.Empty(t, stderr)
	assert.Contains(t, stdout, "git version")
}

func TestGitArgument(t *testing.T) {
	assert.True(t, isValidArgumentOption("-x"))
	assert.True(t, isValidArgumentOption("--xx"))
	assert.False(t, isValidArgumentOption(""))
	assert.False(t, isValidArgumentOption("x"))

	assert.True(t, isSafeArgumentValue(""))
	assert.True(t, isSafeArgumentValue("x"))
	assert.False(t, isSafeArgumentValue("-x"))
}

func TestCommandString(t *testing.T) {
	cmd := NewCommandContextNoGlobals(t.Context(), "a", "-m msg", "it's a test", `say "hello"`)
	assert.Equal(t, cmd.prog+` a "-m msg" "it's a test" "say \"hello\""`, cmd.String())

	cmd = NewCommandContextNoGlobals(t.Context(), "url: https://a:b@c/")
	assert.Equal(t, cmd.prog+` "url: https://sanitized-credential@c/"`, cmd.toString(true))
}

func TestGrepOnlyFunction(t *testing.T) {
	cmd := NewCommand(t.Context(), "anything-but-grep")
	assert.Panics(t, func() {
		cmd.AddGitGrepExpression("whatever")
	})
}

func TestAddAuthCredentialHelperForRemote(t *testing.T) {
	t.Run("URL with credentials is passed via credential helper", func(t *testing.T) {
		cmd := NewCommandContextNoGlobals(t.Context())
		commandURL, cleanup, err := cmd.AddAuthCredentialHelperForRemote("https://user:pass@example.com/v1/repos/foo/")
		require.NoError(t, err)
		defer cleanup()

		assert.Equal(t, "https://example.com/v1/repos/foo/", commandURL)

		var credentialFile string
		for _, arg := range cmd.args {
			if path, ok := strings.CutPrefix(arg, "credential.helper=store --file="); ok {
				credentialFile = path
			}
		}
		require.NotEmpty(t, credentialFile)

		fileContent, err := os.ReadFile(credentialFile)
		require.NoError(t, err)
		assert.Equal(t, "https://user:pass@example.com/v1/repos/foo/", string(fileContent))
	})

	t.Run("cleanup removes the credential file", func(t *testing.T) {
		cmd := NewCommandContextNoGlobals(t.Context())
		_, cleanup, err := cmd.AddAuthCredentialHelperForRemote("https://user:pass@example.com/foo")
		require.NoError(t, err)

		var credentialFile string
		for _, arg := range cmd.args {
			if path, ok := strings.CutPrefix(arg, "credential.helper=store --file="); ok {
				credentialFile = path
			}
		}
		require.NotEmpty(t, credentialFile)

		cleanup()
		_, err = os.Stat(credentialFile)
		assert.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("URL with an @ in its path but no userinfo is returned as-is", func(t *testing.T) {
		cmd := NewCommandContextNoGlobals(t.Context())
		commandURL, cleanup, err := cmd.AddAuthCredentialHelperForRemote("https://example.com/v1/repos/foo@2f/")
		require.NoError(t, err)
		defer cleanup()

		assert.Equal(t, "https://example.com/v1/repos/foo@2f/", commandURL)
		assert.Empty(t, cmd.args)
	})

	t.Run("URL with a username but no password is returned as-is", func(t *testing.T) {
		cmd := NewCommandContextNoGlobals(t.Context())
		commandURL, cleanup, err := cmd.AddAuthCredentialHelperForRemote("https://user@example.com/foo")
		require.NoError(t, err)
		defer cleanup()

		assert.Equal(t, "https://user@example.com/foo", commandURL)
		assert.Empty(t, cmd.args)
	})

	t.Run("URL with an empty password is returned as-is", func(t *testing.T) {
		cmd := NewCommandContextNoGlobals(t.Context())
		commandURL, cleanup, err := cmd.AddAuthCredentialHelperForRemote("https://user:@example.com/foo")
		require.NoError(t, err)
		defer cleanup()

		assert.Equal(t, "https://user:@example.com/foo", commandURL)
		assert.Empty(t, cmd.args)
	})

	t.Run("URL without userinfo is returned as-is", func(t *testing.T) {
		cmd := NewCommandContextNoGlobals(t.Context())
		commandURL, cleanup, err := cmd.AddAuthCredentialHelperForRemote("https://example.com/foo")
		require.NoError(t, err)
		defer cleanup()

		assert.Equal(t, "https://example.com/foo", commandURL)
		assert.Empty(t, cmd.args)
	})

	t.Run("SCP-style address is returned as-is", func(t *testing.T) {
		cmd := NewCommandContextNoGlobals(t.Context())
		commandURL, cleanup, err := cmd.AddAuthCredentialHelperForRemote("git@example.com:name/repo")
		require.NoError(t, err)
		defer cleanup()

		assert.Equal(t, "git@example.com:name/repo", commandURL)
		assert.Empty(t, cmd.args)
	})
}
