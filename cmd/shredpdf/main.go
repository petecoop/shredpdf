package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/petecoop/shredpdf"
	"github.com/petecoop/shredpdf/pdf"
	"github.com/petecoop/shredpdf/server"
)

const usage = `Usage: shredpdf <command> [file.odt] [options]
  inspect   file.odt
  validate  file.odt [--data data.json] [--schema schema.json]
  render    file.odt --data data.json --output result.odt|result.pdf
  convert   file.odt --output result.pdf
  serve     [--addr 127.0.0.1:8080] [--templates DIR] [--workers 1] [--no-pdf] [--playground] [--includes DIR] [--log-format text|json]
Use - for JSON on stdin. Run shredpdf serve --help for pool options.`

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	cancel()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Println(usage)
		return nil
	}
	cmd := args[0]
	args = args[1:]
	var c pdf.Config
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	playground := flags.Bool("playground", false, "serve the web playground at /playground/")
	includes := flags.String("includes", "", "trusted directory of .txt template fragments")
	addr := flags.String("addr", "127.0.0.1:8080", "HTTP listen address")
	templates := flags.String("templates", "", "directory of named ODT templates (disabled by default)")
	noPDF := flags.Bool("no-pdf", false, "disable PDF service")
	logFormat := flags.String("log-format", "text", "server log format: text or json")
	schemaPath := flags.String("schema", "", "available input schema JSON path")
	data := flags.String("data", "", "JSON data path or -")
	output := flags.String("output", "", "output path")
	flags.IntVar(&c.Workers, "workers", 1, "number of resident workers")
	flags.IntVar(&c.RestartAfter, "restart-after", 100, "jobs per worker")
	flags.DurationVar(&c.Timeout, "timeout", 30*time.Second, "worker timeout including queueing")
	flags.StringVar(&c.Office, "soffice", "soffice", "LibreOffice executable")
	flags.StringVar(&c.Java, "java", "java", "JDK executable")
	flags.StringVar(&c.Classpath, "classpath", "", "UNO Java classpath")
	flags.StringVar(&c.LibraryPath, "library-path", "", "native UNO library directory")
	var path string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		path = args[0]
		args = args[1:]
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if path == "" && flags.NArg() == 1 {
		path = flags.Arg(0)
	} else if flags.NArg() != 0 {
		return errors.New(usage)
	}
	engine := shredpdf.New()
	if *includes != "" {
		root, err := os.OpenRoot(*includes)
		if err != nil {
			return err
		}
		defer root.Close()
		entries, err := fs.ReadDir(root.FS(), ".")
		if err != nil {
			return err
		}
		for _, file := range entries {
			if !file.Type().IsRegular() || !strings.HasSuffix(file.Name(), ".txt") {
				continue
			}
			data, err := root.ReadFile(file.Name())
			if err != nil {
				return err
			}
			if err = engine.RegisterInclude(strings.TrimSuffix(file.Name(), ".txt"), string(data)); err != nil {
				return err
			}
		}
	}
	if cmd == "serve" {
		if path != "" {
			return errors.New(usage)
		}
		logger, err := newLogger(*logFormat, os.Stderr)
		if err != nil {
			return err
		}
		slog.SetDefault(logger)
		var files fs.FS
		if *templates != "" {
			root, err := os.OpenRoot(*templates)
			if err != nil {
				return err
			}
			defer root.Close()
			files = root.FS()
		}
		var converter shredpdf.Converter
		if !*noPDF {
			pool, err := pdf.NewPool(ctx, c)
			if err != nil {
				return err
			}
			defer pool.Close()
			converter = pool
		}
		handler := server.Logging(server.NewHandler(server.Options{Engine: engine, Templates: files, Converter: converter, Playground: *playground}), nil)
		srv := &http.Server{Addr: *addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, WriteTimeout: c.Timeout + 60*time.Second}
		ln, err := net.Listen("tcp", *addr)
		if err != nil {
			return err
		}
		base := serverURL(ln.Addr())
		pdfState := "enabled"
		if *noPDF {
			pdfState = "disabled"
		}
		slog.Info("shredpdf listening", "url", base, "pdf", pdfState)
		if *playground {
			slog.Info("playground ready", "url", base+"/playground/")
		}
		done := make(chan error, 1)
		go func() { done <- srv.Serve(ln) }()
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			slog.Info("shutting down")
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return srv.Shutdown(shutdown)
		}
	}
	if path == "" {
		return errors.New(usage)
	}
	var values map[string]any
	if *data != "" {
		var b []byte
		var err error
		if *data == "-" {
			b, err = io.ReadAll(os.Stdin)
		} else {
			b, err = os.ReadFile(*data)
		}
		if err != nil {
			return err
		}
		if err = json.Unmarshal(b, &values); err != nil {
			return err
		}
	}
	var doc shredpdf.Document
	if cmd == "convert" {
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err = shredpdf.CheckArchive(b); err != nil {
			return err
		}
		doc = b
	} else {
		t, err := engine.Open(path)
		if err != nil {
			return err
		}
		switch cmd {
		case "inspect":
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(t.Inspect())
		case "validate":
			if *schemaPath != "" {
				b, err := os.ReadFile(*schemaPath)
				if err != nil {
					return err
				}
				var schema shredpdf.Schema
				if err = json.Unmarshal(b, &schema); err != nil {
					return err
				}
				if err = t.ValidateSchema(&schema); err != nil {
					return err
				}
			}
			if *data != "" {
				if err = t.Validate(values); err != nil {
					return err
				}
			}
			fmt.Println("OK")
			return nil
		case "render":
			doc, err = t.RenderContext(ctx, values)
			if err != nil {
				return err
			}
		default:
			return errors.New(usage)
		}
	}
	if a, err := os.Stat(path); err == nil {
		if b, err := os.Stat(*output); err == nil && os.SameFile(a, b) {
			return errors.New("output would overwrite input")
		}
	}
	ext := strings.ToLower(filepath.Ext(*output))
	if ext == ".odt" && cmd == "render" {
		return doc.Save(*output)
	}
	if ext != ".pdf" {
		return errors.New(usage)
	}
	p, err := pdf.NewPool(ctx, c)
	if err != nil {
		return err
	}
	defer p.Close()
	b, err := doc.PDF(ctx, p)
	if err != nil {
		return err
	}
	return os.WriteFile(*output, b, 0600)
}

// serverURL turns a listener address into a browsable URL, showing localhost
// for wildcard binds such as :8080 or 0.0.0.0:8080.
func serverURL(a net.Addr) string {
	host, port, err := net.SplitHostPort(a.String())
	if err != nil {
		return "http://" + a.String()
	}
	if ip := net.ParseIP(host); ip == nil || ip.IsUnspecified() {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// newLogger returns a logger for the serve command. text keeps slog's default
// line format; json writes one JSON object per record.
func newLogger(format string, w io.Writer) (*slog.Logger, error) {
	switch format {
	case "text":
		return slog.Default(), nil
	case "json":
		return slog.New(slog.NewJSONHandler(w, nil)), nil
	}
	return nil, fmt.Errorf("unknown --log-format %q: use text or json", format)
}
