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
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/petecoop/shredpdf"
	"github.com/petecoop/shredpdf/docs"
	"github.com/petecoop/shredpdf/pdf"
	"github.com/petecoop/shredpdf/server"
)

// version is set at release time with -ldflags "-X main.version=...".
var version = ""

func versionString() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

const usage = `Usage: shredpdf <command> [file.odt] [options]
  inspect   file.odt [--verbose]
  validate  file.odt [--strict] [--data data.json] [--schema schema.json]
  render    file.odt [--strict] --data data.json --output result.odt|result.pdf
  convert   file.odt --output result.pdf
  version
  serve     [--strict] [--no-uploads] [--no-convert] [--max-concurrent 8] [--queue-timeout 30s] [--render-timeout 30s] [--addr 127.0.0.1:8080] [--templates DIR] [--workers 1] [--no-pdf] [--playground] [--samples DIR] [--docs] [--includes DIR] [--log-format text|json]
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
	if args[0] == "version" || args[0] == "--version" {
		fmt.Println("shredpdf", versionString())
		return nil
	}
	cmd := args[0]
	args = args[1:]
	var c pdf.Config
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	var verbose bool
	if cmd == "inspect" {
		flags.BoolVar(&verbose, "verbose", false, "include source locations for each variable")
	}
	playground := flags.Bool("playground", false, "serve the web playground at /playground/")
	serveDocs := flags.Bool("docs", false, "serve the documentation at /docs/ (release builds only)")
	docsProxy := flags.String("docs-proxy", "", "development: serve /docs/ from a running docs dev server at this URL")
	includes := flags.String("includes", "", "trusted directory of .txt template fragments")
	addr := flags.String("addr", "127.0.0.1:8080", "HTTP listen address")
	templates := flags.String("templates", "", "directory of named ODT templates (disabled by default)")
	samples := flags.String("samples", "", "playground: directory of JSON sample data named like the templates, e.g. invoice.json")
	strict := flags.Bool("strict", false, "validate data and check selected expressions while rendering")
	noUploads := flags.Bool("no-uploads", false, "accept named templates only")
	noConvert := flags.Bool("no-convert", false, "disable the direct PDF conversion endpoint")
	maxConcurrent := flags.Int("max-concurrent", server.DefaultMaxConcurrent, "maximum active document requests")
	queueTimeout := flags.Duration("queue-timeout", server.DefaultQueueTimeout, "maximum wait for a document request slot")
	renderTimeout := flags.Duration("render-timeout", 30*time.Second, "time limit for ODT rendering")
	noPDF := flags.Bool("no-pdf", false, "disable PDF service")
	logFormat := flags.String("log-format", "text", "server log format: text or json")
	schemaPath := flags.String("schema", "", "available input schema JSON path")
	data := flags.String("data", "", "JSON data path or -")
	output := flags.String("output", "", "output path")
	flags.IntVar(&c.Workers, "workers", 1, "number of resident workers")
	flags.IntVar(&c.RestartAfter, "restart-after", 100, "jobs per worker")
	flags.DurationVar(&c.Timeout, "timeout", 30*time.Second, "PDF conversion timeout including the wait for a worker")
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
	if *renderTimeout <= 0 {
		return errors.New("--render-timeout must be positive")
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
		if *maxConcurrent <= 0 {
			return errors.New("--max-concurrent must be positive")
		}
		if *queueTimeout <= 0 {
			return errors.New("--queue-timeout must be positive")
		}
		if *noUploads && (*templates == "" || *playground) {
			return errors.New("--no-uploads requires --templates and is incompatible with --playground")
		}
		var docsProxyURL *url.URL
		if *docsProxy != "" {
			u, err := url.Parse(*docsProxy)
			if err != nil || u.Host == "" {
				return fmt.Errorf("--docs-proxy: invalid URL %q", *docsProxy)
			}
			docsProxyURL = u
		} else if *serveDocs && docs.Site == nil {
			return errors.New("--docs: this build does not include the documentation")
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
		var sampleFiles fs.FS
		if *samples != "" {
			if !*playground || *templates == "" {
				return errors.New("--samples needs --playground and --templates")
			}
			root, err := os.OpenRoot(*samples)
			if err != nil {
				return err
			}
			defer root.Close()
			sampleFiles = root.FS()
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
		var api http.Handler = server.NewHandler(server.Options{
			MaxConcurrent: *maxConcurrent, QueueTimeout: *queueTimeout,
			NoUploads: *noUploads, NoConvert: *noConvert, Strict: *strict, RenderTimeout: *renderTimeout,
			Engine: engine, Templates: files, Converter: converter, Playground: *playground, Samples: sampleFiles,
		})
		switch {
		case docsProxyURL != nil:
			api = docsDevProxy(docsProxyURL, api)
		case *serveDocs:
			mux := http.NewServeMux()
			mux.Handle("/", api)
			mux.Handle("GET /docs/", http.StripPrefix("/docs/", http.FileServerFS(docs.Site)))
			api = mux
		}
		if *serveDocs || docsProxyURL != nil {
			api = redirectDocsRoot(api)
		}
		handler := server.Logging(api, nil)
		timeout := c.Timeout
		if timeout == 0 {
			timeout = 30 * time.Second
		}
		processingTimeout := *queueTimeout + *renderTimeout + timeout
		srv := &http.Server{
			Addr: *addr, Handler: handler,
			ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second,
			ReadTimeout:  *queueTimeout + 60*time.Second,
			WriteTimeout: processingTimeout + 60*time.Second,
		}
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
		if *serveDocs || docsProxyURL != nil {
			slog.Info("docs ready", "url", base+"/docs/")
		}
		done := make(chan error, 1)
		go func() { done <- srv.Serve(ln) }()
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			slog.Info("shutting down")
			shutdown, cancel := context.WithTimeout(context.Background(), processingTimeout+10*time.Second)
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
	if *data != "" && values == nil {
		return errors.New("data must be a JSON object")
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
		render := func() (shredpdf.Document, error) {
			ctx, cancel := context.WithTimeout(ctx, *renderTimeout)
			defer cancel()
			if *strict {
				return t.RenderStrictContext(ctx, values)
			}
			return t.RenderContext(ctx, values)
		}
		switch cmd {
		case "inspect":
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(t.InspectWithOptions(shredpdf.InspectOptions{Verbose: verbose}))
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
				if *strict {
					_, err = render()
				} else {
					err = t.Validate(values)
				}
				if err != nil {
					return err
				}
			}
			fmt.Println("OK")
			return nil
		case "render":
			doc, err = render()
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
