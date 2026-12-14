package pdf

import (
	"bytes"
	"context"
	"github.com/petecoop/shredpdf"
	"os"
	"sync"
	"testing"
	"time"
)

func TestLivePool(t *testing.T) {
	if os.Getenv("ODT_LIVE") != "1" {
		t.Skip("set ODT_LIVE=1 for real conversions")
	}
	ctx := context.Background()
	tmpl, err := shredpdf.Open("../testdata/basic-template.odt")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := tmpl.Render(map[string]string{"test": "Live test"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewPool(ctx, Config{Workers: 2, RestartAfter: 6, Timeout: 8 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if !p.Ready() {
		t.Fatal("warmed pool not ready")
	}
	convert := func() {
		start := time.Now()
		b, err := doc.PDF(ctx, p)
		if err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) {
			t.Errorf("conversion: %v", err)
		}
		t.Log(time.Since(start))
	}
	for j := 0; j < 10; j++ {
		convert()
	}
	var wg sync.WaitGroup
	for j := 0; j < 4; j++ {
		wg.Add(1)
		go func() { defer wg.Done(); convert() }()
	}
	wg.Wait()
	p.Close()
	if p.Ready() {
		t.Fatal("closed pool ready")
	}
	if _, err = p.Convert(ctx, doc); err == nil {
		t.Fatal("closed pool accepted job")
	}
}
