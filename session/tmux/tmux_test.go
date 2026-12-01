package tmux

import (
	cmd2 "claude-squad/cmd"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"claude-squad/cmd/cmd_test"

	"github.com/stretchr/testify/require"
)

type MockPtyFactory struct {
	t *testing.T

	// Array of commands and the corresponding file handles representing PTYs.
	cmds  []*exec.Cmd
	files []*os.File
}

func (pt *MockPtyFactory) Start(cmd *exec.Cmd) (*os.File, error) {
	filePath := filepath.Join(pt.t.TempDir(), fmt.Sprintf("pty-%s-%d", pt.t.Name(), rand.Int31()))
	f, err := os.OpenFile(filePath, os.O_CREATE|os.O_RDWR, 0644)
	if err == nil {
		pt.cmds = append(pt.cmds, cmd)
		pt.files = append(pt.files, f)
	}
	return f, err
}

func (pt *MockPtyFactory) Close() {}

func NewMockPtyFactory(t *testing.T) *MockPtyFactory {
	return &MockPtyFactory{
		t: t,
	}
}

func TestSanitizeName(t *testing.T) {
	prefix := tmuxPrefix()

	session := NewTmuxSession("asdf", "program")
	require.Equal(t, prefix+"asdf", session.sanitizedName)

	session = NewTmuxSession("a sd f . . asdf", "program")
	require.Equal(t, prefix+"asdf__asdf", session.sanitizedName)
}

func TestTmuxPrefixReplacesTargetSeparators(t *testing.T) {
	prefix := tmuxPrefixForRepo("/Users/x/.remote-workstation")
	require.True(t, strings.HasPrefix(prefix, TmuxBasePrefix+"_remote-workstation_"))

	prefix = tmuxPrefixForRepo("/Users/x/proj:v2.1")
	require.True(t, strings.HasPrefix(prefix, TmuxBasePrefix+"proj_v2_1_"))
	require.NotContains(t, prefix, ".")
	require.NotContains(t, prefix, ":")
}

func TestSessionNameHasNoTargetSeparators(t *testing.T) {
	session := NewTmuxSession("fix:login v1.2", "program")
	require.Equal(t, tmuxPrefix()+"fix_loginv1_2", session.sanitizedName)
	require.NotContains(t, session.sanitizedName, ".")
	require.NotContains(t, session.sanitizedName, ":")
}

func TestStartTmuxSession(t *testing.T) {
	ptyFactory := NewMockPtyFactory(t)

	created := false
	cmdExec := cmd_test.MockCmdExec{
		RunFunc: func(cmd *exec.Cmd) error {
			if strings.Contains(cmd.String(), "has-session") && !created {
				created = true
				return fmt.Errorf("session already exists")
			}
			return nil
		},
		OutputFunc: func(cmd *exec.Cmd) ([]byte, error) {
			return []byte("output"), nil
		},
	}

	workdir := t.TempDir()
	session := newTmuxSession("test-session", "claude", ptyFactory, cmdExec)
	sessName := session.sanitizedName

	err := session.Start(workdir)
	require.NoError(t, err)
	require.Equal(t, 2, len(ptyFactory.cmds))
	require.Equal(t, fmt.Sprintf("tmux new-session -d -s %s -c %s claude", sessName, workdir),
		cmd2.ToString(ptyFactory.cmds[0]))
	require.Equal(t, fmt.Sprintf("tmux attach-session -t %s", sessName),
		cmd2.ToString(ptyFactory.cmds[1]))

	require.Equal(t, 2, len(ptyFactory.files))

	// File should be closed.
	_, err = ptyFactory.files[0].Stat()
	require.Error(t, err)
	// File should be open
	_, err = ptyFactory.files[1].Stat()
	require.NoError(t, err)
}

func TestCapturePaneContentStripsHyperlinks(t *testing.T) {
	raw := "\x1b[31mred\x1b[0m " +
		"\x1b]8;;file:///a/b.go\x1b\\b.go\x1b]8;;\x1b\\ " +
		"\x1b]8;id=x;https://example.com\x07site\x1b]8;;\x07"
	cmdExec := cmd_test.MockCmdExec{
		RunFunc: func(cmd *exec.Cmd) error { return nil },
		OutputFunc: func(cmd *exec.Cmd) ([]byte, error) {
			return []byte(raw), nil
		},
	}
	session := newTmuxSession("test-session", "claude", NewMockPtyFactory(t), cmdExec)

	want := "\x1b[31mred\x1b[0m b.go site"
	got, err := session.CapturePaneContent()
	require.NoError(t, err)
	require.Equal(t, want, got)

	got, err = session.CapturePaneContentWithOptions("-", "-")
	require.NoError(t, err)
	require.Equal(t, want, got)
}
