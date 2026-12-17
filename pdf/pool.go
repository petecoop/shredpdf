// Package pdf manages persistent, isolated LibreOffice instances over local UNO pipes.
package pdf

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed Worker.java
var bridge []byte

// ErrUnavailable indicates a missing dependency, worker startup failure or closed pool.
var ErrUnavailable = errors.New("PDF converter unavailable")

// ErrTimeout also matches deadlines from the caller's context.
var ErrTimeout = context.DeadlineExceeded

func startupError(err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, ErrTimeout) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}

type Config struct {
	Lazy                                 bool          // Start workers on demand instead of warming them in NewPool.
	IdleTimeout                          time.Duration // Stop unused workers after this interval. Zero keeps them warm.
	Workers                              int
	RestartAfter                         int
	Timeout                              time.Duration
	Office, Java, Classpath, LibraryPath string
}
type Pool struct {
	ready  atomic.Int32
	cfg    Config
	free   chan *slot
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
}

// A slot survives worker restarts. Only the owner of the slot may arm or
// disarm its timer. Checkout waits for any ongoing idle cleanup to finish.
type slot struct {
	worker
	timer   *time.Timer
	stopped chan struct{}
}

func (s *slot) checkout() {
	if s.timer != nil {
		if !s.timer.Stop() {
			<-s.stopped
		}
		s.timer = nil
	}
}

func (p *Pool) release(s *slot) {
	if p.cfg.IdleTimeout > 0 && s.dir != "" && p.ctx.Err() == nil {
		s.stopped = make(chan struct{})
		s.timer = time.AfterFunc(p.cfg.IdleTimeout, func() {
			p.ready.Add(-1)
			s.stop()
			close(s.stopped)
		})
	}
	p.free <- s
}

type worker struct {
	dir          string
	office, java *exec.Cmd
	in           io.WriteCloser
	out          *bufio.Reader
	jobs         int
}

func defaults(c *Config) error {
	if c.Workers == 0 {
		c.Workers = 1
	}
	if c.RestartAfter == 0 {
		c.RestartAfter = 100
	}
	if c.Timeout == 0 {
		c.Timeout = 30 * time.Second
	}
	if c.Workers < 1 || c.Workers > 64 || c.IdleTimeout < 0 || c.Timeout < 0 || c.RestartAfter < 0 {
		return errors.New("invalid pool configuration")
	}
	if c.Office == "" {
		c.Office = "soffice"
	}
	if c.Java == "" {
		c.Java = "java"
	}
	for _, bin := range []*string{&c.Office, &c.Java} {
		p, err := exec.LookPath(*bin)
		if err != nil {
			return startupError(err)
		}
		*bin, err = filepath.Abs(p)
		if err != nil {
			return err
		}
	}
	if c.Classpath == "" {
		for _, base := range []string{"/Applications/LibreOffice.app/Contents/Resources/java", "/usr/lib/libreoffice/program/classes", "/usr/share/java", "/opt/libreoffice/program/classes"} {
			if _, err := os.Stat(filepath.Join(base, "libreoffice.jar")); err == nil {
				c.Classpath = filepath.Join(base, "*")
				break
			}
		}
		if c.Classpath == "" {
			return startupError(errors.New("LibreOffice Java bindings missing: install libreoffice-java-common or set Classpath"))
		}
	}
	if c.LibraryPath == "" {
		c.LibraryPath = "/usr/lib/libreoffice/program"
		if strings.Contains(c.Classpath, ".app/") {
			c.LibraryPath = "/Applications/LibreOffice.app/Contents/Frameworks"
		}
	}
	return nil
}

// NewPool prewarms workers unless Lazy is set. ctx controls startup only.
// The caller owns the pool and must call Close.
func NewPool(ctx context.Context, c Config) (*Pool, error) {
	if err := defaults(&c); err != nil {
		return nil, err
	}
	life, cancel := context.WithCancel(context.Background())
	p := &Pool{cfg: c, ctx: life, cancel: cancel, free: make(chan *slot, c.Workers)}
	for j := 0; j < c.Workers; j++ {
		p.free <- &slot{}
	}
	if c.Lazy {
		return p, nil
	}
	for j := 0; j < c.Workers; j++ {
		w := <-p.free
		startup, done := context.WithTimeout(ctx, c.Timeout)
		err := w.start(startup, c)
		if err == nil {
			p.ready.Add(1)
		}
		// Offset the initial retirement thresholds so busy peers rarely recycle together.
		w.jobs = j * c.RestartAfter / c.Workers
		done()
		p.free <- w
		if err != nil {
			p.Close()
			return nil, startupError(err)
		}
	}
	// Start idle timers only after the entire pool has warmed.
	if c.IdleTimeout > 0 {
		for range c.Workers {
			p.release(<-p.free)
		}
	}
	return p, nil
}
func (w *worker) start(ctx context.Context, c Config) error {
	dir, err := os.MkdirTemp("", "shredpdf-worker-")
	if err != nil {
		return err
	}
	w.dir = dir
	if err = os.WriteFile(filepath.Join(dir, "Worker.java"), bridge, 0600); err != nil {
		return err
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return err
	}
	pipe := fmt.Sprintf("shredpdf%x", nonce)
	profile := (&url.URL{Scheme: "file", Path: filepath.Join(dir, "profile")}).String()
	w.office = exec.Command(c.Office, "-env:UserInstallation="+profile, "--headless", "--norestore", "--nodefault", "--nofirststartwizard", "--accept=pipe,name="+pipe+";urp;")
	w.office.Dir = dir
	isolateOffice(w.office)
	if err = w.office.Start(); err != nil {
		return err
	}
	w.java = exec.Command(c.Java, "-Djava.library.path="+c.LibraryPath, "-cp", c.Classpath, "Worker.java", pipe)
	w.java.Dir = dir
	w.in, err = w.java.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := w.java.StdoutPipe()
	if err != nil {
		return err
	}
	w.out = bufio.NewReader(stdout)
	if err = w.java.Start(); err != nil {
		return err
	}
	if err = w.expect(ctx, "ready"); err != nil {
		return fmt.Errorf("starting UNO worker (check JDK and LibreOffice bindings): %w", err)
	}
	return nil
}
func (w *worker) expect(ctx context.Context, want string) error {
	ch := make(chan error, 1)
	reader := w.out
	go func() {
		line, err := reader.ReadString('\n')
		if err == nil && strings.TrimSpace(line) != want {
			err = errors.New("unexpected UNO response")
		}
		ch <- err
	}()
	select {
	case err := <-ch:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (w *worker) stop() {
	if w.in != nil {
		w.in.Close()
	}
	for _, cmd := range []*exec.Cmd{w.java, w.office} {
		if cmd != nil && cmd.Process != nil {
			if cmd == w.office {
				killOffice(cmd)
			} else {
				cmd.Process.Kill()
			}
			cmd.Wait()
		}
	}
	if w.dir != "" {
		os.RemoveAll(w.dir)
	}
	*w = worker{}
}

// Ready reports whether the pool has a warmed worker, including busy workers.
func (p *Pool) Ready() bool { return p.ctx.Err() == nil && p.ready.Load() > 0 }
func (p *Pool) Close() error {
	p.once.Do(func() {
		p.cancel()
		for j := 0; j < cap(p.free); j++ {
			w := <-p.free
			w.checkout()
			w.stop()
		}
	})
	return nil
}
func (p *Pool) Convert(ctx context.Context, input []byte) (out []byte, err error) {
	if p.ctx.Err() != nil {
		return nil, fmt.Errorf("%w: pool closed", ErrUnavailable)
	}
	ctx, cancel := context.WithTimeout(ctx, p.cfg.Timeout)
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()
	var w *slot
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-p.ctx.Done():
		return nil, fmt.Errorf("%w: pool closed", ErrUnavailable)
	case w = <-p.free:
		w.checkout()
	}
	if p.ctx.Err() != nil {
		p.free <- w
		return nil, fmt.Errorf("%w: pool closed", ErrUnavailable)
	}
	if err = ctx.Err(); err != nil {
		p.release(w)
		return nil, err
	}
	if w.dir == "" {
		if err = w.start(ctx, p.cfg); err != nil {
			w.stop()
			p.free <- w
			return nil, startupError(err)
		}
		p.ready.Add(1)
	}
	defer func() {
		if err == nil && w.jobs < p.cfg.RestartAfter {
			p.release(w)
			return
		}
		// The slot remains checked out until the replacement is ready. Close drains all slots.
		p.ready.Add(-1)
		go func() {
			w.stop()
			for p.ctx.Err() == nil {
				startup, done := context.WithTimeout(p.ctx, p.cfg.Timeout)
				err := w.start(startup, p.cfg)
				done()
				if err == nil {
					p.ready.Add(1)
					break
				}
				w.stop()
				select {
				case <-p.ctx.Done():
				case <-time.After(time.Second):
				}
			}
			p.release(w)
		}()
	}()

	ext := inputExtension(input)
	src, dst := filepath.Join(w.dir, "input."+ext), filepath.Join(w.dir, "output.pdf")
	defer os.Remove(src)
	defer os.Remove(dst)
	if err = os.WriteFile(src, input, 0600); err != nil {
		return nil, err
	}
	if _, err = io.WriteString(w.in, "convert "+ext+"\n"); err != nil {
		return nil, err
	}
	if err = w.expect(ctx, "done"); err != nil {
		return nil, fmt.Errorf("LibreOffice conversion failed: %w", err)
	}
	w.jobs++
	f, err := os.Open(dst)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out, err = io.ReadAll(io.LimitReader(f, (128<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(out) > 128<<20 || !bytes.HasPrefix(out, []byte("%PDF-")) {
		return nil, errors.New("invalid or oversized PDF")
	}
	return out, nil
}

// inputExtension mirrors shredpdf.DetectFormat without importing the root package.
func inputExtension(input []byte) string {
	z, err := zip.NewReader(bytes.NewReader(input), int64(len(input)))
	if err != nil {
		return "odt"
	}
	hasDocx, hasMimetype := false, false
	for _, f := range z.File {
		switch f.Name {
		case "mimetype":
			hasMimetype = true
		case "word/document.xml":
			hasDocx = true
		}
	}
	if hasDocx && !hasMimetype {
		return "docx"
	}
	return "odt"
}
