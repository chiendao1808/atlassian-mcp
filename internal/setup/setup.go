// Package setup is the interactive "atlassian-mcp setup" command. It asks for the servers, signs
// in, saves the settings in a private file and adds the server to coding agents.
package setup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/platforms"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/registration"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
)

const (
	exitDone     = 0
	exitFailed   = 1
	exitCanceled = 130
)

// system holds the surroundings of setup, so that a test can replace each of them.
type system struct {
	home           string
	workDir        string
	executable     string
	getenv         func(string) string    // process environment
	userEnv        func(string) string    // stored Windows user environment, empty on Linux
	machinePath    func() (string, error) // stored PATH of all Windows users, empty on Linux
	userPath       func() (string, error)
	appendUserPath func(dir string) error
	openConsole    func() (console.Device, error)
	store          storage.Store
	agents         *registration.System
}

func newSystem() (*system, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	workDir, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return &system{
		home:           home,
		workDir:        workDir,
		executable:     executable,
		getenv:         os.Getenv,
		userEnv:        platforms.UserEnv,
		machinePath:    platforms.MachinePath,
		userPath:       platforms.UserPath,
		appendUserPath: platforms.AppendUserPath,
		openConsole:    platforms.OpenConsole,
		store:          newFileStore(home),
		agents: &registration.System{
			Home:       home,
			Executable: executable,
			LookPath:   exec.LookPath,
			Claude:     runClaude,
			Replace:    platforms.ReplaceFile,
		},
	}, nil
}

func newFileStore(home string) *storage.FileStore {
	return storage.New(home, storage.PrivateOps{
		CreateDir:  platforms.CreatePrivateDir,
		CreateFile: platforms.CreatePrivateFile,
		Inspect:    platforms.InspectPrivate,
		Replace:    platforms.MovePrivate,
	})
}

// runClaude starts in the root folder, where no project or local entry can hide the user entry.
func runClaude(ctx context.Context, args ...string) (string, error) {
	path, err := exec.LookPath("claude")
	if err != nil {
		return "", exec.ErrNotFound
	}
	// cmd.exe would read these characters in a batch file argument as syntax.
	if ext := strings.ToLower(filepath.Ext(path)); (ext == ".cmd" || ext == ".bat") && strings.ContainsAny(strings.Join(args, ""), `&|<>^%!"`) {
		return "", errors.New("unsafe argument for a batch file")
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = filepath.VolumeName(path) + string(filepath.Separator)
	platforms.Detach(cmd)
	output, err := cmd.CombinedOutput()
	return string(output), err
}

// Run starts the dialogue on the controlling terminal and returns the exit code.
func Run(ctx context.Context, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	sys, err := newSystem()
	if err != nil {
		fmt.Fprintln(stderr, "Setup cannot start:", err)
		return exitFailed
	}
	return sys.run(ctx, stderr)
}

func (sys *system) run(ctx context.Context, stderr io.Writer) int {
	con, err := sys.openConsole()
	if errors.Is(err, console.ErrCannotHide) {
		fmt.Fprintln(stderr, "Setup cannot hide what you type in this terminal. No settings were saved.")
		return exitFailed
	}
	if err != nil {
		fmt.Fprint(stderr, `Setup needs an interactive terminal. No settings were saved.
On Windows, use PowerShell. In CI, do not run setup: start atlassian-mcp with
environment variables.
`)
		return exitFailed
	}
	defer func() { _ = con.Restore() }()

	s := &session{
		system:     sys,
		Terminal:   console.New(ctx, con),
		jira:       &product{name: jiraName},
		confluence: &product{name: confluenceName},
		bitbucket:  &product{name: bitbucketName},
	}
	err = s.dialogue()
	switch {
	case err == nil:
		return exitDone
	case errors.Is(err, errPartial):
		return exitCanceled
	case errors.Is(err, console.ErrCanceled):
		s.printStopped()
		s.Printf("To start again, run: %s\n", s.commandHere())
		return exitCanceled
	}
	return exitFailed
}
