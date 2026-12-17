package pdf

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
	"testing/synctest"
	"time"
)

func TestPoolErrors(t *testing.T) {
	ctx := context.Background()
	if _, err := NewPool(ctx, Config{Office: "/no/such/office"}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := NewPool(ctx, Config{IdleTimeout: -1}); err == nil {
		t.Fatal("accepted negative idle timeout")
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPool(ctx, Config{Office: bin, Java: bin, Classpath: "unused", Lazy: true})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.Ready() {
		t.Fatal("lazy pool started")
	}
	expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	if _, err = p.Convert(expired, nil); !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
	p.Close()
	if _, err = p.Convert(ctx, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}

func TestLiveIdleRestart(t *testing.T) {
	if os.Getenv("SHREDPDF_LIVE") != "1" {
		t.Skip("set SHREDPDF_LIVE=1 for real conversions")
	}
	ctx := context.Background()
	p, err := NewPool(ctx, Config{Lazy: true, IdleTimeout: 150 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	doc, err := os.ReadFile("../testdata/basic-template.odt")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		result, err := p.Convert(ctx, doc)
		if err != nil || !bytes.HasPrefix(result, []byte("%PDF-")) || !p.Ready() {
			t.Fatalf("convert: %v", err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for p.Ready() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if p.Ready() {
			t.Fatal("worker remained warm")
		}
	}
}

func TestIdleTimerOnlyStopsFreeSlots(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		p := &Pool{cfg: Config{IdleTimeout: time.Second}, ctx: ctx, cancel: cancel, free: make(chan *slot, 1)}
		defer p.Close()
		p.ready.Add(1)
		w := &slot{worker: worker{dir: t.TempDir()}}
		p.release(w)
		w = <-p.free
		w.checkout()
		time.Sleep(2 * time.Second)
		if !p.Ready() {
			t.Fatal("stopped a busy worker")
		}
		p.release(w)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if p.Ready() || w.dir != "" {
			t.Fatal("idle worker still running")
		}
	})
}
