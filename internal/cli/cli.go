// Package cli implements the ghk commands. Results go to stdout; progress and
// errors go to stderr.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/hightogether/geekhack-cli/internal/archive"
	"github.com/hightogether/geekhack-cli/internal/forum"
	"github.com/hightogether/geekhack-cli/internal/parse"
	"github.com/hightogether/geekhack-cli/internal/safetext"
	"github.com/hightogether/geekhack-cli/internal/ui"
)

// version of ghk. Published binaries get theirs from the tag: tools/release sets
// it when linking, so it has to stay a plain string variable.
var version = "dev"

func userAgent() string {
	return "ghk/" + version + " (+https://github.com/hightogether/geekhack-cli)"
}

// Exit codes.
const (
	exitOK          = 0
	exitError       = 1
	exitUsage       = 2
	exitNotFound    = 3
	exitNetwork     = 4
	exitUnexpected  = 5
	exitBlocked     = 6
	exitIncomplete  = 7
	exitInterrupted = 130
)

type usageError struct{ message string }

func (e usageError) Error() string { return e.message }

// Run executes a command and returns its exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	args, noColor := takeNoColor(args)
	return run(ctx, args, ui.Open(stdout, noColor), ui.Open(stderr, noColor))
}

// takeNoColor removes --no-color, which every command accepts, so that it also
// applies to help and to usage errors.
func takeNoColor(args []string) (rest []string, noColor bool) {
	for i, arg := range args {
		switch arg {
		case "--no-color", "-no-color":
			noColor = true
		case "--":
			return append(rest, args[i:]...), noColor
		default:
			rest = append(rest, arg)
		}
	}
	return rest, noColor
}

func run(ctx context.Context, args []string, stdout, stderr ui.Stream) int {
	err := dispatch(ctx, args, stdout, stderr)
	if err == nil {
		return exitOK
	}
	command := commandOf(args)
	if errors.Is(err, flag.ErrHelp) {
		page, ok := commandHelp[command]
		if !ok {
			page = overview
		}
		printHelp(stdout, stdout.Style, page)
		return exitOK
	}
	// An error may quote the forum or a server.
	fmt.Fprintln(stderr, stderr.Style.Paint("ghk:", ui.Red), safetext.Block(err.Error()))
	code := exitCode(ctx, err)
	if code == exitUsage {
		help := "ghk help"
		if command != "" {
			help += " " + command
		}
		fmt.Fprintf(stderr, "Run '%s' for usage.\n", help)
	}
	return code
}

// sumFailures sums up the parts of a run that failed. It keeps the kind of the
// failure, and so the exit code, when they all failed the same way.
func sumFailures(failures []error, total int, noun string) error {
	if len(failures) == 0 {
		return nil
	}
	summary := fmt.Sprintf("%d of %d %s failed", len(failures), total, noun)
	for _, err := range failures[1:] {
		if exitCode(context.Background(), err) != exitCode(context.Background(), failures[0]) {
			return errors.New(summary)
		}
	}
	return fmt.Errorf("%s: %w", summary, failures[0])
}

// commandOf returns the command the arguments are about, if it has a help page.
func commandOf(args []string) string {
	if len(args) > 1 && isHelp(args[0]) {
		args = args[1:]
	}
	if len(args) > 0 {
		if _, ok := commandHelp[args[0]]; ok {
			return args[0]
		}
	}
	return ""
}

func isHelp(arg string) bool { return arg == "help" || arg == "-h" || arg == "--help" }

func exitCode(ctx context.Context, err error) int {
	var bad usageError
	switch {
	case errors.As(err, &bad):
		return exitUsage
	case ctx.Err() != nil:
		return exitInterrupted
	case errors.Is(err, parse.ErrNotAccessible):
		return exitNotFound
	case errors.Is(err, parse.ErrBlocked):
		return exitBlocked
	case errors.Is(err, parse.ErrUnexpected):
		return exitUnexpected
	case errors.Is(err, forum.ErrNetwork):
		return exitNetwork
	case errors.Is(err, archive.ErrIncomplete):
		return exitIncomplete
	}
	return exitError
}

func dispatch(ctx context.Context, args []string, stdout, stderr ui.Stream) error {
	if len(args) == 0 {
		return usageError{"missing command"}
	}
	switch args[0] {
	case "archive":
		return runArchive(ctx, args[1:], stdout, stderr)
	case "search":
		return runSearch(ctx, args[1:], stdout, stderr)
	case "watch":
		return runWatch(ctx, args[1:], stdout, stderr)
	case "new":
		return runNew(ctx, args[1:], stdout, stderr)
	case "version":
		return runVersion(args[1:], stdout)
	}
	if isHelp(args[0]) {
		if len(args) > 1 && !isHelp(args[1]) && commandOf(args) == "" {
			return usageError{fmt.Sprintf("unknown command %q", args[1])}
		}
		return flag.ErrHelp
	}
	return usageError{fmt.Sprintf("unknown command %q", args[0])}
}

// parseFlags accepts flags before and after the positional arguments.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, usageError{err.Error()}
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		if n := len(args) - fs.NArg(); n > 0 && args[n-1] == "--" {
			return append(positional, fs.Args()...), nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// writeJSON prints v. The encoder leaves some control characters as they are,
// so they are escaped: the value is the same, and a terminal is not affected.
func writeJSON(w io.Writer, v any) error {
	var encoded bytes.Buffer
	enc := json.NewEncoder(&encoded)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	var b strings.Builder
	for _, r := range encoded.String() {
		if r >= 0x7f && r <= 0x9f || safetext.Reorders(r) {
			fmt.Fprintf(&b, `\u%04x`, r) // only found inside strings
			continue
		}
		b.WriteRune(r)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func runVersion(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError{"version takes no arguments"}
	}
	if *asJSON {
		return writeJSON(stdout, map[string]string{"version": version})
	}
	_, err = fmt.Fprintln(stdout, "ghk", version)
	return err
}
