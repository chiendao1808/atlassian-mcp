// Package console asks the questions of setup on a terminal. Only what is the same on every
// operating system belongs here.
package console

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var (
	ErrCanceled   = errors.New("setup was canceled")
	ErrNoTerminal = errors.New("no interactive terminal")
	ErrCannotHide = errors.New("input cannot be hidden")
)

const (
	keyInterrupt = 0x03 // Ctrl+C, when the console does not turn it into a signal
	keyEndInput  = 0x04 // Ctrl+D
	keyPaste     = 0x16 // Ctrl+V, when the console does not paste
	keyEscape    = 0x1b
	keyBackspace = 0x08
	keyDelete    = 0x7f

	// quietTime is how long the input must be silent before it counts as empty. A long paste
	// arrives in several parts.
	quietTime = 30 * time.Millisecond
)

// Device is the controlling terminal with echo and line editing off. Reads return UTF-8.
type Device interface {
	io.ReadWriter
	Width() int // columns before a line wraps, or 0 if unknown
	// Restore drops unread input, so the shell cannot run it, and resets the modes.
	Restore() error
}

// Terminal asks the questions. It echoes input itself, so text typed too early never shows.
type Terminal struct {
	console Device
	Ctx     context.Context
	input   chan rune
	pending []rune // read ahead while looking for an escape sequence
}

func New(ctx context.Context, c Device) *Terminal {
	t := &Terminal{console: c, Ctx: ctx, input: make(chan rune, 4096)}
	go func() {
		defer close(t.input)
		reader := bufio.NewReader(c)
		for {
			r, size, err := reader.ReadRune()
			if err != nil {
				return
			}
			if r == unicode.ReplacementChar && size == 1 {
				continue
			}
			select {
			case t.input <- r:
			case <-ctx.Done():
				return
			}
		}
	}()
	return t
}

// Text formats a message. Names and addresses can come from a server or a file, so nothing that
// could control the terminal passes.
func Text(format string, args ...any) string {
	for i, arg := range args {
		if s, ok := arg.(string); ok {
			args[i] = strings.Map(func(r rune) rune {
				if unicode.IsPrint(r) {
					return r
				}
				return '?'
			}, s)
		}
	}
	return fmt.Sprintf(format, args...)
}

func (t *Terminal) Printf(format string, args ...any) {
	_, _ = io.WriteString(t.console, Text(format, args...))
}

// next returns one typed character. Ctrl+C, Ctrl+D and a closed terminal cancel the setup.
func (t *Terminal) next() (rune, error) {
	if len(t.pending) > 0 {
		r := t.pending[0]
		t.pending = t.pending[1:]
		return r, nil
	}
	select {
	case <-t.Ctx.Done():
		return 0, ErrCanceled
	case r, ok := <-t.input:
		if !ok || r == keyInterrupt || r == keyEndInput {
			return 0, ErrCanceled
		}
		return r, nil
	}
}

// soon is next, but reports false if nothing arrives within quietTime.
func (t *Terminal) soon() (rune, bool, error) {
	timer := time.NewTimer(quietTime)
	defer timer.Stop()
	select {
	case <-t.Ctx.Done():
		return 0, false, ErrCanceled
	case r, ok := <-t.input:
		if !ok || r == keyInterrupt || r == keyEndInput {
			return 0, false, ErrCanceled
		}
		return r, true, nil
	case <-timer.C:
		return 0, false, nil
	}
}

// Discard drops waiting input, so that an extra Enter or a pasted line cannot answer the next
// question. It still notices a waiting request to cancel.
func (t *Terminal) Discard() error {
	t.pending = nil
	for {
		if _, more, err := t.soon(); err != nil || !more {
			return err
		}
	}
}

// Interrupted reports a request to cancel without waiting for one.
func (t *Terminal) Interrupted() bool {
	for {
		select {
		case r, ok := <-t.input:
			if !ok || r == keyInterrupt || r == keyEndInput {
				return true
			}
		default:
			return t.Ctx.Err() != nil
		}
	}
}

// Line asks for visible text and returns it without surrounding spaces.
func (t *Terminal) Line(prompt string) (string, error) {
	answer, err := t.read(prompt, false)
	return strings.TrimSpace(answer), err
}

// Secret asks for hidden text and shows one star for each character.
func (t *Terminal) Secret(prompt string) (string, error) {
	answer, err := t.read(prompt, true)
	if err != nil {
		return "", err
	}
	return answer, t.Discard()
}

func (t *Terminal) read(prompt string, masked bool) (string, error) {
	_, _ = io.WriteString(t.console, prompt)
	prompt = prompt[strings.LastIndexByte(prompt, '\n')+1:]
	var answer []rune
	shown := func() string {
		if masked {
			return strings.Repeat("*", len(answer))
		}
		return Text("%s", string(answer))
	}
	redraw := func() { _, _ = io.WriteString(t.console, "\n"+prompt+shown()) }
	for {
		r, err := t.next()
		if err != nil {
			t.Printf("\n")
			return "", err
		}
		switch {
		case r == '\r' || r == '\n':
			t.Printf("\n")
			return string(answer), nil
		case r == keyPaste:
			t.Printf("\nCtrl+V does not work here. Right-click to paste.")
			redraw()
		case r == keyBackspace || r == keyDelete:
			if len(answer) == 0 {
				continue
			}
			column := len([]rune(prompt)) + len(answer)
			wide := !masked && strings.ContainsFunc(string(answer), func(r rune) bool { return r > unicode.MaxASCII })
			answer = answer[:len(answer)-1]
			// Backspace cannot return to the row above, and a wide character takes two columns.
			if width := t.console.Width(); wide || width > 0 && column%width == 0 {
				redraw()
			} else {
				t.Printf("\b \b")
			}
		case r == keyEscape:
			if err := t.skipEscape(); err != nil {
				t.Printf("\n")
				return "", err
			}
		case !unicode.IsControl(r):
			answer = append(answer, r)
			if masked {
				t.Printf("*")
			} else {
				t.Printf("%s", string(r))
			}
		}
	}
}

// skipEscape drops the rest of a key such as an arrow, which must not become part of a secret.
func (t *Terminal) skipEscape() error {
	r, more, err := t.soon()
	if err != nil || !more {
		return err
	}
	if r != '[' && r != 'O' {
		t.pending = append(t.pending, r)
		return nil
	}
	for {
		r, more, err := t.soon()
		if err != nil || !more || r >= 0x40 && r <= 0x7e {
			return err
		}
	}
}

// Confirm asks a yes or no question. Input typed before the question does not count.
func (t *Terminal) Confirm(prompt string, byDefault bool) (bool, error) {
	for {
		if err := t.Discard(); err != nil {
			return false, err
		}
		answer, err := t.Line(prompt)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(answer) {
		case "":
			return byDefault, nil
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		t.Printf("Type y or n, or press Enter.\n")
	}
}

// Choose asks for a number from 1 to count. Enter returns byDefault. Input typed before the
// question does not count, because Enter can confirm the addresses or save.
func (t *Terminal) Choose(prompt string, count, byDefault int) (int, error) {
	for {
		if err := t.Discard(); err != nil {
			return 0, err
		}
		answer, err := t.Line(prompt)
		if err != nil {
			return 0, err
		}
		if answer == "" {
			return byDefault, nil
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= count {
			return n, nil
		}
		t.Printf("Type a number from 1 to %d, or press Enter.\n", count)
	}
}
