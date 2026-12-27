package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"

	"github.com/chiendao1808/atlassian-mcp/internal/config"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/console"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/registration"
	"github.com/chiendao1808/atlassian-mcp/internal/setup/storage"
)

// finish asks the last questions and then writes: settings, agents, PATH.
func (s *session) finish(changes []*registration.Change) error {
	file := s.file()
	if err := validate(file); err != nil {
		s.Printf("Cannot save these settings: %s.\n", err.Error())
		for _, p := range s.products() {
			p.recheck()
		}
		return errBack
	}
	data, err := encodeFile(file)
	if err != nil {
		return err
	}
	accepted := changes[:0]
	for _, c := range changes {
		if c.State == registration.Foreign {
			s.Printf("%s already has an \"atlassian\" entry that this tool did not create.\n  File:     %s\n  Program:  %s\n",
				c.Agent.String(), c.Path, c.Program)
			yes, err := s.Confirm("Replace it? The old entry will be lost. [y/N]: ", false)
			if err != nil {
				return err
			}
			if !yes {
				s.Printf("%s was not changed.\n", c.Agent.String())
				continue
			}
		}
		accepted = append(accepted, c)
	}
	addPath, err := s.askPath(len(accepted) > 0)
	if err != nil {
		return err
	}
	if s.Interrupted() {
		return console.ErrCanceled
	}
	return s.write(data, accepted, addPath)
}

func encodeFile(f *config.File) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(f)
	return out.Bytes(), err
}

// failure is an agent that was not registered.
type failure struct {
	change *registration.Change
	err    error
}

// write finishes the current file even after Ctrl+C, then stops and lists the rest.
func (s *session) write(data []byte, changes []*registration.Change, addPath bool) error {
	s.Printf("\n")
	var done []string
	var failed []failure
	// stopped ends the write phase after an interrupt. open are the agents that were not tried.
	stopped := func(open []*registration.Change, pathOpen bool) error {
		var left []string
		if len(done) == 0 {
			left = append(left, s.store.Path())
		}
		for _, f := range failed {
			left = append(left, f.change.Agent.String())
		}
		for _, c := range open {
			left = append(left, c.Agent.String())
		}
		if pathOpen {
			left = append(left, "PATH")
		}
		return s.reportPartial(done, left)
	}
	if err := s.store.Save(data); err != nil {
		var leftover *storage.LeftoverError
		if !errors.As(err, &leftover) || leftover.Unwrap() != nil {
			err = s.reportStore(err)
			if s.Interrupted() {
				return stopped(changes, addPath)
			}
			return err
		}
		s.printLeftovers(err)
	}
	done = append(done, s.store.Path())
	s.Printf("Saved %s\n", s.store.Path())

	width := len("Cursor")
	for _, c := range changes {
		width = max(width, len(c.Agent.String()))
	}
	var registered []registration.Agent
	for i, c := range changes {
		if s.Interrupted() {
			return stopped(changes[i:], addPath)
		}
		// Not s.Ctx: an interrupt must not leave this agent half changed.
		if err := c.Apply(context.WithoutCancel(s.Ctx)); err != nil {
			failed = append(failed, failure{c, err})
			s.Printf("%-*s  FAILED: %s\n", width, c.Agent.String(), err.Error())
			var command *registration.CommandError
			if errors.As(err, &command) && command.Removed {
				s.Printf("Its old \"atlassian\" entry was removed.\n")
			}
			continue
		}
		registered = append(registered, c.Agent)
		done = append(done, c.Agent.String())
		s.printRegistered(width, c)
	}
	pathFailed := false
	if addPath {
		if s.Interrupted() {
			return stopped(nil, true)
		}
		if err := s.appendUserPath(filepath.Dir(s.executable)); err != nil {
			pathFailed = true
			s.Printf("%-*s  FAILED: your user PATH could not be changed\n", width, "PATH")
		} else {
			done = append(done, "PATH")
			s.Printf("%-*s  updated\n", width, "PATH")
		}
	}
	if s.Interrupted() {
		return stopped(nil, pathFailed)
	}
	if slices.Contains(registered, registration.OMP) && s.agents.OMPDisabled() {
		s.Printf("Warning: OMP has atlassian disabled. To enable it, run in OMP: /mcp enable atlassian\n")
	}
	s.printClosing(registered, failed, pathFailed)
	if len(failed) > 0 || pathFailed {
		return errReported
	}
	return nil
}
