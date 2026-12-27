package setup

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
	errCanceled   = errors.New("setup was canceled")
	errNoTerminal = errors.New("no interactive terminal")
	errCannotHide = errors.New("input cannot be hidden")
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

// console is the controlling terminal with echo and line editing off. Reads return UTF-8.
type console interface {
	io.ReadWriter
	width() int // columns before a line wraps, or 0 if unknown
	// restore drops unread input, so the shell cannot run it, and resets the modes.
	restore() error
}

// terminal asks the questions. It echoes input itself, so text typed too early never shows.
type terminal struct {
	console
	ctx     context.Context
	input   chan rune
	pending []rune // read ahead while looking for an escape sequence
}

func newTerminal(ctx context.Context, c console) *terminal {
	t := &terminal{console: c, ctx: ctx, input: make(chan rune, 4096)}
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

// text formats a message. Names and addresses can come from a server or a file, so nothing that
// could control the terminal passes.
func text(format string, args ...any) string {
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

func (t *terminal) printf(format string, args ...any) {
	_, _ = io.WriteString(t.console, text(format, args...))
}

// next returns one typed character. Ctrl+C, Ctrl+D and a closed terminal cancel the setup.
func (t *terminal) next() (rune, error) {
	if len(t.pending) > 0 {
		r := t.pending[0]
		t.pending = t.pending[1:]
		return r, nil
	}
	select {
	case <-t.ctx.Done():
		return 0, errCanceled
	case r, ok := <-t.input:
		if !ok || r == keyInterrupt || r == keyEndInput {
			return 0, errCanceled
		}
		return r, nil
	}
}

// soon is next, but reports false if nothing arrives within quietTime.
func (t *terminal) soon() (rune, bool, error) {
	timer := time.NewTimer(quietTime)
	defer timer.Stop()
	select {
	case <-t.ctx.Done():
		return 0, false, errCanceled
	case r, ok := <-t.input:
		if !ok || r == keyInterrupt || r == keyEndInput {
			return 0, false, errCanceled
		}
		return r, true, nil
	case <-timer.C:
		return 0, false, nil
	}
}

// discard drops waiting input, so that an extra Enter or a pasted line cannot answer the next
// question. It still notices a waiting request to cancel.
func (t *terminal) discard() error {
	t.pending = nil
	for {
		if _, more, err := t.soon(); err != nil || !more {
			return err
		}
	}
}

// interrupted reports a request to cancel without waiting for one.
func (t *terminal) interrupted() bool {
	for {
		select {
		case r, ok := <-t.input:
			if !ok || r == keyInterrupt || r == keyEndInput {
				return true
			}
		default:
			return t.ctx.Err() != nil
		}
	}
}

// line asks for visible text and returns it without surrounding spaces.
func (t *terminal) line(prompt string) (string, error) {
	answer, err := t.read(prompt, false)
	return strings.TrimSpace(answer), err
}

// secret asks for hidden text and shows one star for each character.
func (t *terminal) secret(prompt string) (string, error) {
	answer, err := t.read(prompt, true)
	if err != nil {
		return "", err
	}
	return answer, t.discard()
}

func (t *terminal) read(prompt string, masked bool) (string, error) {
	_, _ = io.WriteString(t.console, prompt)
	prompt = prompt[strings.LastIndexByte(prompt, '\n')+1:]
	var answer []rune
	shown := func() string {
		if masked {
			return strings.Repeat("*", len(answer))
		}
		return text("%s", string(answer))
	}
	redraw := func() { _, _ = io.WriteString(t.console, "\n"+prompt+shown()) }
	for {
		r, err := t.next()
		if err != nil {
			t.printf("\n")
			return "", err
		}
		switch {
		case r == '\r' || r == '\n':
			t.printf("\n")
			return string(answer), nil
		case r == keyPaste:
			t.printf("\nCtrl+V does not work here. Right-click to paste.")
			redraw()
		case r == keyBackspace || r == keyDelete:
			if len(answer) == 0 {
				continue
			}
			column := len([]rune(prompt)) + len(answer)
			wide := !masked && strings.ContainsFunc(string(answer), func(r rune) bool { return r > unicode.MaxASCII })
			answer = answer[:len(answer)-1]
			// Backspace cannot return to the row above, and a wide character takes two columns.
			if width := t.width(); wide || width > 0 && column%width == 0 {
				redraw()
			} else {
				t.printf("\b \b")
			}
		case r == keyEscape:
			if err := t.skipEscape(); err != nil {
				t.printf("\n")
				return "", err
			}
		case !unicode.IsControl(r):
			answer = append(answer, r)
			if masked {
				t.printf("*")
			} else {
				t.printf("%s", string(r))
			}
		}
	}
}

// skipEscape drops the rest of a key such as an arrow, which must not become part of a secret.
func (t *terminal) skipEscape() error {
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

// confirm asks a yes or no question. Input typed before the question does not count.
func (t *terminal) confirm(prompt string, byDefault bool) (bool, error) {
	for {
		if err := t.discard(); err != nil {
			return false, err
		}
		answer, err := t.line(prompt)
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
		t.printf("Type y or n, or press Enter.\n")
	}
}

// choose asks for a number from 1 to count. Enter returns byDefault. Input typed before the
// question does not count, because Enter can confirm the addresses or save.
func (t *terminal) choose(prompt string, count, byDefault int) (int, error) {
	for {
		if err := t.discard(); err != nil {
			return 0, err
		}
		answer, err := t.line(prompt)
		if err != nil {
			return 0, err
		}
		if answer == "" {
			return byDefault, nil
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= count {
			return n, nil
		}
		t.printf("Type a number from 1 to %d, or press Enter.\n", count)
	}
}
