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

const usage = `Usage: shredpdf <command> [file.odt|file.docx] [options]
  inspect   file.odt|file.docx [--verbose] [--sample]
  validate  file.odt|file.docx [--strict] [--data data.json] [--schema schema.json]
  render    file.odt|file.docx [--strict] --data data.json --output result.odt|result.docx|result.pdf
  convert   file.odt|file.docx --output result.pdf
  version
  serve     [--strict] [--no-uploads] [--no-convert] [--max-concurrent 8] [--queue-timeout 30s] [--render-timeout 30s] [--addr 127.0.0.1:8080] [--templates DIR] [--workers 1] [--no-pdf] [--playground] [--samples DIR] [--docs] [--includes DIR] [--log-format text|json]
Use - for JSON on stdin. Run shredpdf serve --help for pool options.`

type serveConfig struct {
	addr          string
	templates     string
	samples       string
	docsProxy     string
	logFormat     string
	playground    bool
	serveDocs     bool
	strict        bool
	noUploads     bool
	noConvert     bool
	noPDF         bool
	maxConcurrent int
	queueTimeout  time.Duration
	renderTimeout time.Duration
	pool          pdf.Config
}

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
	var cfg serveConfig
	flags := flag.NewFlagSet(cmd, flag.ContinueOnError)
	var verbose, sample bool
	if cmd == "inspect" {
		flags.BoolVar(&sample, "sample", false, "output editable JSON input instead of the inspection report")
		flags.BoolVar(&verbose, "verbose", false, "include source locations for each variable")
	}
	flags.BoolVar(&cfg.playground, "playground", false, "serve the web playground at /playground/")
	flags.BoolVar(&cfg.serveDocs, "docs", false, "serve the documentation at /docs/ (release builds only)")
	flags.StringVar(&cfg.docsProxy, "docs-proxy", "", "development: serve /docs/ from a running docs dev server at this URL")
	includes := flags.String("includes", "", "trusted directory of .txt template fragments")
	flags.StringVar(&cfg.addr, "addr", "127.0.0.1:8080", "HTTP listen address")
	flags.StringVar(&cfg.templates, "templates", "", "directory of named ODT/DOCX templates (disabled by default)")
	flags.StringVar(&cfg.samples, "samples", "", "playground: directory of JSON sample data named like the templates, e.g. invoice.json")
	flags.BoolVar(&cfg.strict, "strict", false, "validate data and check selected expressions while rendering")
	flags.BoolVar(&cfg.noUploads, "no-uploads", false, "accept named templates only")
	flags.BoolVar(&cfg.noConvert, "no-convert", false, "disable the direct PDF conversion endpoint")
	flags.IntVar(&cfg.maxConcurrent, "max-concurrent", server.DefaultMaxConcurrent, "maximum active document requests")
	flags.DurationVar(&cfg.queueTimeout, "queue-timeout", server.DefaultQueueTimeout, "maximum wait for a document request slot")
	flags.DurationVar(&cfg.renderTimeout, "render-timeout", 30*time.Second, "time limit for template rendering")
	flags.BoolVar(&cfg.noPDF, "no-pdf", false, "disable PDF service")
	flags.StringVar(&cfg.logFormat, "log-format", "text", "server log format: text or json")
	schemaPath := flags.String("schema", "", "available input schema JSON path")
	data := flags.String("data", "", "JSON data path or -")
	output := flags.String("output", "", "output path")
	flags.IntVar(&cfg.pool.Workers, "workers", 1, "number of resident workers")
	flags.IntVar(&cfg.pool.RestartAfter, "restart-after", 100, "jobs per worker")
	flags.DurationVar(&cfg.pool.Timeout, "timeout", 30*time.Second, "PDF conversion timeout including the wait for a worker")
	flags.StringVar(&cfg.pool.Office, "soffice", "soffice", "LibreOffice executable")
	flags.StringVar(&cfg.pool.Java, "java", "java", "JDK executable")
	flags.StringVar(&cfg.pool.Classpath, "classpath", "", "UNO Java classpath")
	flags.StringVar(&cfg.pool.LibraryPath, "library-path", "", "native UNO library directory")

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
	if cfg.renderTimeout <= 0 {
		return errors.New("--render-timeout must be positive")
	}
	engine := shredpdf.New()
	if err := loadIncludes(engine, *includes); err != nil {
		return err
	}
	if cmd == "serve" {
		if path != "" {
			return errors.New(usage)
		}
		return runServe(ctx, engine, cfg)
	}
	if path == "" {
		return errors.New(usage)
	}
	switch cmd {
	case "inspect", "validate", "render", "convert":
	default:
		return errors.New(usage)
	}

	var outExt string
	if cmd == "render" || cmd == "convert" {
		var err error
		outExt, err = validateOutput(cmd, path, *output)
		if err != nil {
			return err
		}
	}
	values, err := readJSONData(*data)
	if err != nil {
		return err
	}
	var doc shredpdf.Document
	if cmd == "convert" {
		b, err := readBoundedArchive(path)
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
			ctx, cancel := context.WithTimeout(ctx, cfg.renderTimeout)
			defer cancel()
			if cfg.strict {
				return t.RenderStrictContext(ctx, values)
			}
			return t.RenderContext(ctx, values)
		}
		switch cmd {
		case "inspect":
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			report := t.InspectWithOptions(shredpdf.InspectOptions{Verbose: verbose})
			if sample {
				return enc.Encode(report.Sample())
			}
			return enc.Encode(report)
		case "validate":
			if err := validateCommand(t, *schemaPath, *data, values, cfg.strict, render); err != nil {
				return err
			}
			fmt.Println("OK")
			return nil
		case "render":
			if outExt != ".pdf" && outExt != t.Format().Ext() {
				return fmt.Errorf("cannot save %s template as %s", t.Format(), outExt)
			}
			doc, err = render()
			if err != nil {
				return err
			}
		}
	}
	if (outExt == ".odt" || outExt == ".docx") && cmd == "render" {
		return doc.Save(*output)
	}
	return exportPDF(ctx, cfg.pool, doc, *output)
}

func loadIncludes(engine *shredpdf.Engine, dir string) error {
	if dir == "" {
		return nil
	}
	root, err := os.OpenRoot(dir)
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
	return nil
}

func readJSONData(path string) (map[string]any, error) {
	if path == "" {
		return nil, nil
	}
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	var values map[string]any
	if err = json.Unmarshal(b, &values); err != nil {
		return nil, err
	}
	if values == nil {
		return nil, errors.New("data must be a JSON object")
	}
	return values, nil
}

func readBoundedArchive(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, shredpdf.MaxInput+1))
}

func validateOutput(cmd, inputPath, outputPath string) (string, error) {
	ext := strings.ToLower(filepath.Ext(outputPath))
	if ext != ".pdf" && !((ext == ".odt" || ext == ".docx") && cmd == "render") {
		return "", errors.New(usage)
	}
	if a, err := os.Stat(inputPath); err == nil {
		if b, err := os.Stat(outputPath); err == nil && os.SameFile(a, b) {
			return "", errors.New("output would overwrite input")
		}
	}
	return ext, nil
}

func validateCommand(t *shredpdf.Template, schemaPath, dataPath string, values map[string]any, strict bool, render func() (shredpdf.Document, error)) error {
	if schemaPath != "" {
		b, err := os.ReadFile(schemaPath)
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
	if dataPath != "" {
		if strict {
			_, err := render()
			return err
		}
		return t.Validate(values)
	}
	return nil
}

func exportPDF(ctx context.Context, cfg pdf.Config, doc shredpdf.Document, outputPath string) error {
	p, err := pdf.NewPool(ctx, cfg)
	if err != nil {
		return err
	}
	defer p.Close()
	b, err := doc.PDF(ctx, p)
	if err != nil {
		return err
	}
	return os.WriteFile(outputPath, b, 0600)
}

func runServe(ctx context.Context, engine *shredpdf.Engine, cfg serveConfig) error {
	if cfg.maxConcurrent <= 0 {
		return errors.New("--max-concurrent must be positive")
	}
	if cfg.queueTimeout <= 0 {
		return errors.New("--queue-timeout must be positive")
	}
	if cfg.noUploads && (cfg.templates == "" || cfg.playground) {
		return errors.New("--no-uploads requires --templates and is incompatible with --playground")
	}
	var docsProxyURL *url.URL
	if cfg.docsProxy != "" {
		u, err := url.Parse(cfg.docsProxy)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("--docs-proxy: invalid URL %q", cfg.docsProxy)
		}
		docsProxyURL = u
	} else if cfg.serveDocs && docs.Site == nil {
		return errors.New("--docs: this build does not include the documentation")
	}
	logger, err := newLogger(cfg.logFormat, os.Stderr)
	if err != nil {
		return err
	}
	var files fs.FS
	if cfg.templates != "" {
		root, err := os.OpenRoot(cfg.templates)
		if err != nil {
			return err
		}
		defer root.Close()
		files = root.FS()
	}
	var sampleFiles fs.FS
	if cfg.samples != "" {
		if !cfg.playground || cfg.templates == "" {
			return errors.New("--samples needs --playground and --templates")
		}
		root, err := os.OpenRoot(cfg.samples)
		if err != nil {
			return err
		}
		defer root.Close()
		sampleFiles = root.FS()
	}
	var converter shredpdf.Converter
	if !cfg.noPDF {
		pool, err := pdf.NewPool(ctx, cfg.pool)
		if err != nil {
			return err
		}
		defer pool.Close()
		converter = pool
	}
	var api http.Handler = server.NewHandler(server.Options{
		MaxConcurrent: cfg.maxConcurrent, QueueTimeout: cfg.queueTimeout,
		NoUploads: cfg.noUploads, NoConvert: cfg.noConvert, Strict: cfg.strict, RenderTimeout: cfg.renderTimeout,
		Engine: engine, Templates: files, Converter: converter, Playground: cfg.playground, Samples: sampleFiles,
	})
	switch {
	case docsProxyURL != nil:
		api = docsDevProxy(docsProxyURL, api)
	case cfg.serveDocs:
		mux := http.NewServeMux()
		mux.Handle("/", api)
		mux.Handle("GET /docs/", http.StripPrefix("/docs/", http.FileServerFS(docs.Site)))
		api = mux
	}
	if cfg.serveDocs || docsProxyURL != nil {
		api = redirectDocsRoot(api)
	}
	handler := server.Logging(api, logger)
	timeout := cfg.pool.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	processingTimeout := cfg.queueTimeout + cfg.renderTimeout + timeout
	srv := &http.Server{
		Addr: cfg.addr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second,
		ReadTimeout:  cfg.queueTimeout + 60*time.Second,
		WriteTimeout: processingTimeout + 60*time.Second,
	}
	ln, err := net.Listen("tcp", cfg.addr)
	if err != nil {
		return err
	}
	base := serverURL(ln.Addr())
	pdfState := "enabled"
	if cfg.noPDF {
		pdfState = "disabled"
	}
	logger.Info("shredpdf listening", "url", base, "pdf", pdfState)
	if cfg.playground {
		logger.Info("playground ready", "url", base+"/playground/")
	}
	if cfg.serveDocs || docsProxyURL != nil {
		logger.Info("docs ready", "url", base+"/docs/")
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdown, cancel := context.WithTimeout(context.Background(), processingTimeout+10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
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
