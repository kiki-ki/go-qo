// Package cmd provides the CLI commands for qo.
package cmd

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kiki-ki/go-qo/internal/cli"
	"github.com/kiki-ki/go-qo/internal/db"
	"github.com/kiki-ki/go-qo/internal/input"
	"github.com/kiki-ki/go-qo/internal/output"
	"github.com/kiki-ki/go-qo/internal/ui"
)

var version = "dev"

const stdinTableName = "tmp"

// options holds the flag values of a single invocation. Keeping them per
// command rather than in package state lets tests run independently.
type options struct {
	inputFormat  string
	outputFormat string
	query        string
	noHeader     bool
	printCommand bool
}

// newRootCmd builds the root command with its own flag state.
func newRootCmd() *cobra.Command {
	opts := &options{}

	cmd := &cobra.Command{
		Version: version,
		Use:     "qo [files...]",
		Short:   "Query structured data with SQL",
		Long:    "qo is a TUI/CLI tool that lets you query structured data using SQL.",
		Example: strings.Join([]string{
			"  qo data.json                                       # Interactive TUI mode",
			"  cat data.json | qo                                 # Pipe to TUI, output to stdout",
			"  cat data.json | qo - other.json                    # Read stdin alongside files",
			`  qo -q "SELECT * FROM data" data.json               # Direct query mode`,
			`  qo -o json data.csv -q "SELECT * FROM data"        # CSV to JSON`,
			`  qo -q "SELECT * FROM a JOIN b" a.csv b.json        # Join across formats`,
		}, "\n"),
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// Silenced here rather than on the command so that flag parsing
			// errors, which happen before RunE, still show usage. Everything
			// past this point is a runtime failure that usage cannot help with.
			cmd.SilenceUsage = true
			return run(cmd, args, opts)
		},
	}

	cmd.Flags().StringVarP(&opts.inputFormat, "input", "i", "", "Input format: json, csv, tsv, psv (default: by file extension, json if unknown)")
	cmd.Flags().StringVarP(&opts.outputFormat, "output", "o", "json", "Output format: json, jsonl, csv, tsv, psv, table")
	cmd.Flags().StringVarP(&opts.query, "query", "q", "", "SQL query to execute (if omitted, interactive mode)")
	cmd.Flags().BoolVar(&opts.noHeader, "no-header", false, "Treat first row as data, not header (CSV/TSV/PSV only)")
	cmd.Flags().BoolVar(&opts.printCommand, "print-command", false, "Print equivalent CLI command to stderr upon exit")

	return cmd
}

// runConfig holds the parsed configuration for a query run.
type runConfig struct {
	query      string
	filePaths  []string
	tableNames []string
	warnings   []string
}

func run(cmd *cobra.Command, args []string, opts *options) error {
	if err := validateFormats(opts); err != nil {
		return err
	}

	database, err := db.New()
	if err != nil {
		return fmt.Errorf("failed to initialize database: %w", err)
	}
	defer func() { _ = database.Close() }()

	// An unset -i leaves the format to each input, so files of different
	// formats can be joined.
	loader := input.NewLoader(database, input.Format(opts.inputFormat), &input.LoaderOptions{
		NoHeader: opts.noHeader,
	})

	filePaths, stdinRequested := input.SplitArgs(args)
	useStdin, err := input.UseStdin(filePaths, stdinRequested)
	if err != nil {
		return err
	}

	cfg := &runConfig{
		query:     opts.query,
		filePaths: filePaths,
	}

	if err := loadData(loader, cfg, useStdin); err != nil {
		return err
	}
	cfg.warnings = loader.Renamed()
	for _, w := range cfg.warnings {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %s\n", w)
	}

	return execute(database, cfg, opts, cmd.OutOrStdout(), cmd.ErrOrStderr(), useStdin)
}

// validateFormats checks if input/output formats are valid.
func validateFormats(opts *options) error {
	if opts.inputFormat != "" && !input.IsValidFormat(opts.inputFormat) {
		return fmt.Errorf("unsupported input format: %s (supported: %v)", opts.inputFormat, input.Formats())
	}
	if !output.IsValidFormat(opts.outputFormat) {
		return fmt.Errorf("unsupported output format: %s (supported: %v)", opts.outputFormat, output.Formats())
	}
	return nil
}

// loadData loads data from stdin and/or files into the database.
// Returns the list of loaded table names.
func loadData(loader *input.Loader, cfg *runConfig, useStdin bool) error {
	if !useStdin && len(cfg.filePaths) == 0 {
		return fmt.Errorf("no input data: provide files as arguments or pipe data via stdin")
	}

	var tableNames []string

	if useStdin {
		name, err := loader.LoadStdin(stdinTableName)
		if err != nil {
			return err
		}
		tableNames = append(tableNames, name)
	}

	if len(cfg.filePaths) > 0 {
		names, err := loader.LoadFiles(cfg.filePaths)
		if err != nil {
			return err
		}
		tableNames = append(tableNames, names...)
	}

	cfg.tableNames = tableNames
	return nil
}

// execute runs either UI or CLI mode based on configuration.
// UI mode is used when query is empty, CLI mode when query is provided via -q flag.
func execute(database *db.DB, cfg *runConfig, opts *options, out, errOut io.Writer, useStdin bool) error {
	if cfg.query == "" {
		result, err := ui.Run(database.DB, cfg.tableNames, cfg.warnings)
		if err != nil {
			return err
		}
		if result == nil || result.Query == "" {
			return nil
		}
		cfg.query = result.Query
	}
	if err := cli.Run(database.DB, cfg.query, &cli.Options{
		Format: output.Format(opts.outputFormat),
		Output: out,
	}); err != nil {
		return err
	}

	if opts.printCommand && !useStdin && len(cfg.filePaths) > 0 {
		if _, err := fmt.Fprintln(errOut, formatCLICommand(cfg, opts)); err != nil {
			return err
		}
	}
	return nil
}

// formatCLICommand formats the executed query and input files as an equivalent non-interactive CLI command.
func formatCLICommand(cfg *runConfig, opts *options) string {
	parts := []string{"qo"}
	if opts.inputFormat != "" {
		parts = append(parts, "-i", quoteArg(opts.inputFormat))
	}
	if opts.outputFormat != "" && opts.outputFormat != string(output.FormatJSON) {
		parts = append(parts, "-o", quoteArg(opts.outputFormat))
	}
	if opts.noHeader {
		parts = append(parts, "--no-header")
	}
	parts = append(parts, "-q", quoteQuery(cfg.query))
	for _, p := range cfg.filePaths {
		parts = append(parts, quoteArg(p))
	}
	return strings.Join(parts, " ")
}

// quoteQuery wraps the SQL query in double quotes and escapes special shell characters.
func quoteQuery(q string) string {
	escaped := strings.ReplaceAll(q, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	escaped = strings.ReplaceAll(escaped, `$`, `\$`)
	escaped = strings.ReplaceAll(escaped, "`", "\\`")
	return `"` + escaped + `"`
}

// quoteArg quotes an argument if it contains whitespace or shell-sensitive characters.
func quoteArg(s string) string {
	if isSafeArg(s) {
		return s
	}
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	escaped = strings.ReplaceAll(escaped, `$`, `\$`)
	escaped = strings.ReplaceAll(escaped, "`", "\\`")
	return `"` + escaped + `"`
}

// isSafeArg checks whether a string contains only safe path and identifier characters.
func isSafeArg(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' && r != '-' && r != '.' && r != '/' {
			return false
		}
	}
	return true
}

func Execute() error {
	return newRootCmd().Execute()
}
