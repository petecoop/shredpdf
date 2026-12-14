package server

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type pausedConverter struct{ release chan struct{} }

func (c pausedConverter) Convert(ctx context.Context, _ []byte) ([]byte, error) {
	select {
	case <-c.release:
		return []byte("%PDF-"), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestRequestQueue(t *testing.T) {
	for _, action := range []string{"resume", "timeout", "cancel"} {
		t.Run(action, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				defer close(release)
				h := NewHandler(Options{Templates: os.DirFS("../testdata"), Converter: pausedConverter{release}, MaxConcurrent: 1, QueueTimeout: time.Second})
				first := httptest.NewRecorder()
				go h.ServeHTTP(first, httptest.NewRequest("POST", "/convert/pdf?template=basic-template", nil))
				synctest.Wait()
				if first.Body.Len() != 0 {
					t.Fatal("first conversion did not block")
				}
				health := httptest.NewRecorder()
				h.ServeHTTP(health, httptest.NewRequest("GET", "/health", nil))
				if health.Code != 200 {
					t.Fatal(health.Code)
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				body := strings.NewReader(`{"test":"queued"}`)
				req := httptest.NewRequestWithContext(ctx, "POST", "/render/odt?template=basic-template", body)
				second := httptest.NewRecorder()
				done := make(chan struct{})
				go func() { defer close(done); h.ServeHTTP(second, req) }()
				synctest.Wait()
				select {
				case <-done:
					t.Fatal("request rejected instead of queued")
				default:
				}
				if body.Len() != int(req.ContentLength) {
					t.Fatal("read queued body")
				}
				switch action {
				case "resume":
					release <- struct{}{}
					<-done
					if second.Code != 200 || !strings.HasPrefix(second.Body.String(), "PK") {
						t.Fatal(second.Code, second.Body.String())
					}
				case "timeout":
					time.Sleep(time.Second)
					<-done
					if second.Code != 503 || !strings.Contains(second.Body.String(), "request queue timeout") {
						t.Fatal(second.Code, second.Body.String())
					}
				case "cancel":
					cancel()
					synctest.Wait()
					select {
					case <-done:
					default:
						t.Fatal("cancelled request still waiting")
					}
					if second.Body.Len() != 0 {
						t.Fatal("response after cancellation")
					}
				}
				if action != "resume" && body.Len() != int(req.ContentLength) {
					t.Fatal("read abandoned body")
				}
			})
		})
	}
}

func TestDefaultQueueBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		h := NewHandler(Options{Templates: os.DirFS("../testdata"), Converter: pausedConverter{release}})
		var requests [50]*httptest.ResponseRecorder
		for i := range requests {
			requests[i] = httptest.NewRecorder()
			go h.ServeHTTP(requests[i], httptest.NewRequest("POST", "/convert/pdf?template=basic-template", nil))
		}
		synctest.Wait()
		time.Sleep(29 * time.Second)
		close(release)
		synctest.Wait()
		for i, w := range requests {
			if w.Code != 200 || w.Body.String() != "%PDF-" {
				t.Errorf("request %d: %d %q", i, w.Code, w.Body.String())
			}
		}
	})
}
