// Package ui prints step-style progress output to stderr.
package ui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/term"
)

const (
	// titleWidth is the column width of the title; details are aligned after it.
	titleWidth = 34

	ansiReset  = "\x1b[0m"
	ansiBold   = "\x1b[1m"
	ansiDim    = "\x1b[2m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiCyan   = "\x1b[36m"
	clearLine  = "\r\x1b[2K"
)

type options struct {
	tty     bool // output is a terminal
	ansi    bool // ANSI escape sequences (cursor control, spinner) can be used
	color   bool // colors can be used
	unicode bool // Unicode glyphs can be used
}

type glyphs struct {
	ok, ng, arrow, warn, dot, ask string
	frames                        []string
}

var unicodeGlyphs = glyphs{
	ok: "✓", ng: "✗", arrow: "→", warn: "!", dot: "·", ask: "?",
	frames: []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"},
}

var asciiGlyphs = glyphs{
	ok: "[OK]", ng: "[NG]", arrow: "->", warn: "[!]", dot: ".", ask: "?",
	frames: []string{"|", "/", "-", "\\"},
}

type printer struct {
	mu      sync.Mutex
	w       io.Writer
	opt     options
	g       glyphs
	verbose bool
	active  *Step
}

func newPrinter(w io.Writer, opt options) *printer {
	g := asciiGlyphs
	if opt.unicode {
		g = unicodeGlyphs
	}
	return &printer{w: w, opt: opt, g: g}
}

var std = newPrinter(os.Stderr, detect(os.Stderr))

// detect inspects the output file and the environment.
func detect(f *os.File) options {
	tty := term.IsTerminal(int(f.Fd()))
	vtOK, unicodeOK := platformInit(f.Fd(), tty)
	o := options{tty: tty, unicode: unicodeOK}
	if tty {
		if vtOK {
			o.ansi = true
			o.color = !noColor(os.Getenv)
		} else {
			// legacy console: avoid escape sequences and Unicode
			o.unicode = false
		}
	}
	return o
}

// noColor reports whether the NO_COLOR convention (https://no-color.org/) is requested.
func noColor(getenv func(string) string) bool {
	return getenv("NO_COLOR") != ""
}

// SetOutput replaces the output writer (for tests). The output is treated as a plain, non-TTY writer.
// It returns a function which restores the previous state.
func SetOutput(w io.Writer) (restore func()) {
	prev := std
	n := newPrinter(w, options{unicode: true})
	n.verbose = prev.verbose
	std = n
	return func() { std = prev }
}

// SetVerbose enables or disables verbose output.
func SetVerbose(v bool) {
	std.mu.Lock()
	defer std.mu.Unlock()
	std.verbose = v
}

// ReportedError wraps an error which has already been displayed (by Step.Fail).
type ReportedError struct {
	Err error
}

func (e *ReportedError) Error() string { return e.Err.Error() }
func (e *ReportedError) Unwrap() error { return e.Err }

// IsReported reports whether err (or an error it wraps) has already been displayed.
func IsReported(err error) bool {
	for err != nil {
		if _, ok := err.(*ReportedError); ok {
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// ---- helpers (callers must hold p.mu where noted) ----

func (p *printer) paint(code, s string) string {
	if !p.opt.color {
		return s
	}
	return code + s + ansiReset
}

// text converts characters which cannot be shown in ASCII mode.
func (p *printer) text(s string) string {
	if p.opt.unicode {
		return s
	}
	return strings.NewReplacer("…", "...", "→", "->", "·", ".", "✓", "[OK]", "✗", "[NG]").Replace(s)
}

// write writes a complete line, erasing the spinner line first when needed. p.mu must be held.
func (p *printer) writeLine(s string) {
	if p.active != nil && p.opt.ansi {
		io.WriteString(p.w, clearLine)
	}
	io.WriteString(p.w, s+"\n")
}

func (p *printer) stepLine(mark, title, detail string) string {
	title = p.text(title)
	line := "  " + mark + " " + title
	if detail != "" {
		pad := titleWidth - utf8.RuneCountInString(title)
		if pad < 2 {
			pad = 2
		}
		line += strings.Repeat(" ", pad) + p.paint(ansiDim, p.text(detail))
	}
	return line
}

func (p *printer) errorLines(err error) []string {
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(err.Error()), "\n") {
		lines = append(lines, "    "+p.text(strings.TrimRight(l, "\r")))
	}
	return lines
}

// ---- Header / Info / Warn / Verbose / Error ----

// Header prints the header line followed by a blank line.
func Header(format string, args ...any) {
	p := std
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writeLine(p.paint(ansiBold, p.text(fmt.Sprintf(format, args...))))
	p.writeLine("")
}

// Blank prints an empty line.
func Blank() {
	p := std
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writeLine("")
}

// Info prints an informational line ("→ ...").
func Info(msg string) {
	p := std
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writeLine("  " + p.paint(ansiCyan, p.g.arrow) + " " + p.text(msg))
}

// Warn prints a warning line.
func Warn(msg string) {
	p := std
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writeLine("  " + p.paint(ansiYellow, p.g.warn) + " " + p.paint(ansiYellow, p.text(msg)))
}

// Verbose prints a dimmed detail line only when verbose output is enabled.
func Verbose(format string, args ...any) {
	p := std
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.verbose {
		return
	}
	p.writeLine(p.paint(ansiDim, "    "+p.g.dot+" "+p.text(fmt.Sprintf(format, args...))))
}

// Error prints an error which does not belong to any step.
func Error(err error) {
	p := std
	p.mu.Lock()
	defer p.mu.Unlock()
	// errors go to the same writer (stderr)
	p.writeLine(p.paint(ansiRed, "Error:") + " " + p.text(err.Error()))
}

// Prompt shows a prompt and reads a secret (no echo) from the terminal.
// No spinner may be running while it is called.
func Prompt(label string) string {
	p := std
	p.mu.Lock()
	io.WriteString(p.w, "  "+p.paint(ansiCyan, p.g.ask)+" "+p.text(label)+" ")
	p.mu.Unlock()

	val, _ := term.ReadPassword(int(os.Stdin.Fd()))

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.opt.ansi {
		io.WriteString(p.w, clearLine) // the Enter key is not echoed
	} else {
		io.WriteString(p.w, "\n")
	}
	return string(val)
}

// PromptVisible shows a prompt and reads a line from stdin with echo (for non-secret input such as MFA codes).
// No spinner may be running while it is called.
func PromptVisible(label string) string {
	return promptVisible(std, os.Stdin, label)
}

func promptVisible(p *printer, r io.Reader, label string) string {
	p.mu.Lock()
	io.WriteString(p.w, "  "+p.paint(ansiCyan, p.g.ask)+" "+p.text(label)+" ")
	p.mu.Unlock()

	// the terminal echoes the typed characters and the Enter key
	line, _ := bufio.NewReader(r).ReadString('\n')
	return strings.TrimSpace(line)
}

// ---- steps ----

// Step is a progress step. Create it with ui.Step or ui.Progress and finish it with Done or Fail.
type Step struct {
	p       *printer
	running string
	done    string
	failed  string
	stop    chan struct{}
	over    bool
}

// StepDone prints a completed step immediately.
func StepDone(title, detail string) {
	p := std
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writeLine(p.stepLine(p.paint(ansiGreen, p.g.ok), title, detail))
}

// StepFail prints a failed step immediately and returns err marked as already reported.
func StepFail(title string, err error) error {
	p := std
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.failLocked(title, err)
}

func (p *printer) failLocked(title string, err error) error {
	p.writeLine(p.stepLine(p.paint(ansiRed, p.g.ng), title, ""))
	for _, l := range p.errorLines(err) {
		p.writeLine(l)
	}
	return &ReportedError{Err: err}
}

// NewStep starts a step whose in-progress, completed and failed titles are all title.
func NewStep(title string) *Step {
	return Progress(title, title)
}

// Progress starts a step with different in-progress and completed titles.
// The failed title is the in-progress title without the trailing ellipsis.
func Progress(running, done string) *Step {
	failed := done
	if running != done {
		failed = strings.TrimSpace(strings.TrimRight(strings.TrimSuffix(running, "…"), "."))
	}
	p := std
	s := &Step{p: p, running: running, done: done, failed: failed, stop: make(chan struct{})}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.active = s
	if p.opt.ansi {
		p.drawSpinner(s, 0)
		go p.spin(s)
	}
	return s
}

func (p *printer) frame(i int) string {
	return p.g.frames[i%len(p.g.frames)]
}

// drawSpinner redraws the spinner line. p.mu must be held.
func (p *printer) drawSpinner(s *Step, i int) {
	io.WriteString(p.w, clearLine+"  "+p.paint(ansiCyan, p.frame(i))+" "+p.text(s.running))
}

func (p *printer) spin(s *Step) {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for i := 1; ; i++ {
		select {
		case <-s.stop:
			return
		case <-t.C:
			p.mu.Lock()
			if !s.over {
				p.drawSpinner(s, i)
			}
			p.mu.Unlock()
		}
	}
}

// finish stops the spinner and prints the result. p.mu is taken here.
func (s *Step) finish(print func(p *printer)) {
	p := s.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.over {
		return
	}
	s.over = true
	close(s.stop)
	print(p) // writeLine erases the spinner line while the step is still active
	if p.active == s {
		p.active = nil
	}
}

// Done completes the step successfully. detail may be empty.
func (s *Step) Done(detail string) {
	s.finish(func(p *printer) {
		p.writeLine(p.stepLine(p.paint(ansiGreen, p.g.ok), s.done, detail))
	})
}

// Fail marks the step as failed and prints err under it.
// The returned error is marked as already reported, so return it to the caller as is.
func (s *Step) Fail(err error) error {
	s.finish(func(p *printer) {
		p.failLocked(s.failed, err)
	})
	return &ReportedError{Err: err}
}
