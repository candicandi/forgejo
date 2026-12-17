// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package cmd

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	asymkey_model "forgejo.org/models/asymkey"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/log"
	"forgejo.org/modules/setting"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
)

func TestGetKeyCheckMessage(t *testing.T) {
	for _, tt := range []struct {
		name        string
		key         *asymkey_model.PublicKey
		user        *user_model.User
		appName     string
		expectedMsg string
	}{
		{
			name: "deploy key",
			key: &asymkey_model.PublicKey{
				Type:    asymkey_model.KeyTypeDeploy,
				Name:    "deploy-test-key",
				Content: "key contents",
			},
			user: &user_model.User{
				Name: "test-user",
			},
			appName: "Codeberg",
			expectedMsg: "Hi there! You've successfully authenticated with the deploy key named " +
				"deploy-test-key, but Codeberg does not provide shell access.\nIf this is " +
				"unexpected, please log in with password and setup Codeberg under another user.",
		},
		{
			name: "principal",
			key: &asymkey_model.PublicKey{
				Type:    asymkey_model.KeyTypePrincipal,
				Name:    "principal-test-key",
				Content: "key contents",
			},
			user: &user_model.User{
				Name: "test-user",
			},
			appName: "Forgejo: Beyond coding. We forge.",
			expectedMsg: "Hi there! You've successfully authenticated with the principal " +
				"key contents, but this Forgejo instance does not provide shell access.\n" +
				"If this is unexpected, please log in with password and setup this Forgejo " +
				"instance under another user.",
		},
		{
			name: "user",
			key: &asymkey_model.PublicKey{
				Type:    asymkey_model.KeyTypeUser,
				Name:    "user-test-key",
				Content: "key contents",
			},
			user: &user_model.User{
				Name: "test-user",
			},
			appName: "Social Coding",
			expectedMsg: "Hi there, test-user! You've successfully authenticated with the key " +
				"named user-test-key, but Social Coding does not provide shell access.\n" +
				"If this is unexpected, please log in with password and setup Social Coding " +
				"under another user.",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			gotMsg := getKeyCheckMessage(tt.key, tt.user, tt.appName)
			if gotMsg != tt.expectedMsg {
				log.Fatal("expected key success message '%s' but got '%s'.", tt.expectedMsg, gotMsg)
			}
		})
	}
}

func captureIO(t *testing.T) (cleanup func(), finish func() (output string), inWrite *os.File) {
	t.Helper()

	inRead, inWrite, err := os.Pipe()
	if err != nil {
		t.Errorf("captureIo cannot create stdout pipe: %v", err)
	}
	savedIn := os.Stdin
	os.Stdin = inRead

	outRead, outWrite, err := os.Pipe()
	if err != nil {
		t.Errorf("captureIo cannot create stdout pipe: %v", err)
	}
	savedOut := os.Stdout
	os.Stdout = outWrite

	return func() {
			outWrite.Close()
			os.Stdout = savedOut
			inRead.Close()
			inWrite.Close()
			os.Stdin = savedIn
		}, func() (output string) {
			out, err := io.ReadAll(outRead)
			if err != nil {
				t.Errorf("captureIo cannot read stdout pipe: %v", err)
			}
			return string(out)
		}, inWrite
}

func TestLfsTransfer_VersionNegotiation(t *testing.T) {
	msg := strings.Join(
		[]string{
			"000eversion 1",
			"00000009quit",
			"0000",
		}, "\n",
	)
	expected := strings.Join(
		[]string{
			"000eversion=1",
			"0000000fstatus 200",
			"0000000fstatus 200",
			"0000",
		}, "\n",
	)

	app := cmdServ()
	app.Before = nil
	app.ReadArgsFromStdin = false
	app.ExitErrHandler = func(_ context.Context, _ *cli.Command, err error) {
		require.NoError(t, err)
	}

	t.Setenv("SSH_ORIGINAL_COMMAND", "git-lfs-transfer user40/repo60.git download")
	setting.IsProd = false
	setting.LFS.StartServer = true

	cleanup, finish, inWrite := captureIO(t)
	go func() {
		time.Sleep(2 * time.Second)
		cleanup()
	}()
	defer cleanup()
	inWrite.WriteString(msg)

	err := app.Run(t.Context(), []string{"test-serv", "key-1", "--debug"})
	out := finish()
	require.NoError(t, err)
	assert.Equal(t, expected, out)
}

func TestLfsTransfer_VersionError(t *testing.T) {
	msg := strings.Join(
		[]string{
			"000eversion 2",
			"0000",
		}, "\n",
	)
	expected := strings.Join(
		[]string{
			"000eversion=1",
			"0000000fstatus 400",
			"00010020Unexpected version received",
			"0000",
		}, "\n",
	)

	app := cmdServ()
	app.Before = nil
	app.ReadArgsFromStdin = false
	app.ExitErrHandler = func(_ context.Context, _ *cli.Command, err error) {
		assert.Error(t, err)
	}

	t.Setenv("SSH_ORIGINAL_COMMAND", "git-lfs-transfer user40/repo60.git download")
	setting.IsProd = false
	setting.LFS.StartServer = true

	cleanup, finish, inWrite := captureIO(t)
	go func() {
		time.Sleep(2 * time.Second)
		cleanup()
	}()
	defer cleanup()
	inWrite.WriteString(msg)

	err := app.Run(t.Context(), []string{"test-serv", "key-1", "--debug"})
	out := finish()
	require.Error(t, err)
	assert.Equal(t, expected, out)
}
