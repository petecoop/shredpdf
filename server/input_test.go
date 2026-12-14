package server

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type capture struct{ doc []byte }

func (c *capture) Convert(_ context.Context, b []byte) ([]byte, error) {
	c.doc = b
	return []byte("%PDF-"), nil
}

func TestNamedTemplates(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "bill.odt")
	copyFrom := func(src string) {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	copyFrom("../testdata/basic-template.odt")
	outside, err := filepath.Abs("../testdata/basic-template.odt")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, filepath.Join(dir, "link.odt")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	c := new(capture)
	h := WithTemplates(c, root.FS())
	request := func(method, path, data string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	vars := url.QueryEscape(`{"test":"Query"}`)
	for _, tc := range []struct{ method, path, body, want string }{
		{"POST", "/?template=bill", `{"test":"Body"}`, "Body"},
		{"GET", "/?template=bill&vars=" + vars, "", "Query"},
		{"POST", "/index.php?template=bill.odt&vars=" + vars, `{"test":"Ignored"}`, "Query"},
	} {
		w := request(tc.method, tc.path, tc.body, 200)
		if w.Header().Get("Content-Disposition") != "inline; filename=bill.pdf" || w.Header().Get("Content-Type") != "application/pdf" {
			t.Fatal(w.Header())
		}
		z, err := zip.NewReader(bytes.NewReader(c.doc), int64(len(c.doc)))
		if err != nil {
			t.Fatal(err)
		}
		f, err := z.Open("content.xml")
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil || !bytes.Contains(b, []byte("Basic template "+tc.want)) {
			t.Fatal(tc.path, err)
		}
	}
	for _, bad := range []string{"", "missing", "link", "../bill", "/bill", "sub/bill", "..\\bill", ".hidden"} {
		request("GET", "/?template="+url.QueryEscape(bad), "", 400)
	}
	request("POST", "/?template=bill", "invalid", 400)
	request("GET", "/?template=bill&vars=null", "", 400)
	request("POST", "/templates/validate?template=bill", "{}", 422)
	request("POST", "/render/odt?template=bill", `{"test":"X"}`, 200)
	request("POST", "/convert/pdf?template=bill", "", 200)
	copyFrom("../testdata/tablerow.odt")
	if !strings.Contains(request("POST", "/templates/inspect?template=bill", "", 200).Body.String(), `"items"`) {
		t.Fatal("stale cache")
	}
}
