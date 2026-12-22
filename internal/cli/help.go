package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/hightogether/geekhack-cli/internal/ui"
)

// helpPage is what 'ghk help' shows, for ghk or for one command.
type helpPage struct {
	usage    []string
	about    string
	sections []helpSection
	footer   string
}

type helpSection struct {
	heading string
	rows    []helpRow
}

type helpRow struct{ name, args, text, note string }

var (
	dataDirRow = helpRow{name: "--data-dir", args: "DIR", text: "where the archive lives", note: "(default ~/ghk-data)"}
	jsonRow    = helpRow{name: "--json", text: "print the result as JSON"}
	noColorRow = helpRow{name: "--no-color", text: "plain text", note: "(also: NO_COLOR environment variable)"}
	commonRows = []helpRow{dataDirRow, jsonRow, noColorRow}
)

func flagSection(rows ...helpRow) helpSection {
	return helpSection{"Flags:", append(rows, commonRows...)}
}

var overview = helpPage{
	usage: []string{"ghk <command> [flags]"},
	sections: []helpSection{
		{"Commands:", []helpRow{
			{name: "archive", args: "<url|topic-id>", text: "save a thread: posts, images and attachments"},
			{name: "search", args: "<text>...", text: "search what you archived (offline)"},
			{name: "watch", text: "check the followed threads once"},
			{name: "watch add", args: "<url|topic-id>", text: "follow a thread"},
			{name: "watch list", text: "show the followed threads"},
			{name: "watch remove", args: "<url|topic-id>", text: "stop following"},
			{name: "new", text: "list the new Group Buy and Interest Check threads"},
			{name: "version", text: "print the version"},
		}},
		{"Common flags:", commonRows},
	},
	footer: "Run 'ghk help <command>' for the flags of one command.",
}

var commandHelp = map[string]helpPage{
	"archive": {
		usage: []string{"ghk archive <url|topic-id> [flags]"},
		about: "Save a thread. Running it again only adds what is new.",
		sections: []helpSection{flagSection(
			helpRow{name: "--format", args: "FORMAT", text: "also export the thread: json or markdown"},
			helpRow{name: "--output", args: "FILE", text: "export file", note: "(default <data-dir>/exports/topic-<id>.<ext>)"},
			helpRow{name: "--refresh", text: "read every page again and pick up edited posts"},
		)},
	},
	"search": {
		usage: []string{"ghk search <text>... [flags]"},
		about: "Search what you archived, newest first. It never uses the network.",
		sections: []helpSection{flagSection(
			helpRow{name: "--topic", args: "ID|URL", text: "only this thread"},
			helpRow{name: "--author", args: "NAME", text: "only posts by this user"},
			helpRow{name: "--op", text: "only posts by the thread starter"},
			helpRow{name: "--limit", args: "N", text: "how many results", note: "(default 20)"},
			helpRow{name: "--", text: "end of flags, for text that starts with a dash"},
		)},
	},
	"watch": {
		usage: []string{
			"ghk watch [flags]",
			"ghk watch add <url|topic-id> [--op] [flags]",
			"ghk watch list | remove <url|topic-id> [flags]",
		},
		about: "Follow threads. 'ghk watch' checks each of them once and exits.",
		sections: []helpSection{flagSection(
			helpRow{name: "--op", text: "with add: only report posts by the thread starter"},
		)},
	},
	"new": {
		usage: []string{"ghk new [--board gb|ic] [flags]"},
		about: "List the threads created since the last check, newest first, and exit.",
		sections: []helpSection{flagSection(
			helpRow{name: "--board", args: "gb|ic", text: "only Group Buys or Interest Checks", note: "(default both)"},
		)},
	},
	"version": {
		usage:    []string{"ghk version [flags]"},
		about:    "Print the version.",
		sections: []helpSection{{"Flags:", []helpRow{jsonRow, noColorRow}}},
	},
}

func printHelp(w io.Writer, st ui.Style, page helpPage) {
	var b strings.Builder
	fmt.Fprintf(&b, "%s - unofficial, read-only Geekhack archiver\n\n", st.Paint("ghk", ui.Bold))
	for i, usage := range page.usage {
		label := st.Paint("Usage:", ui.Bold)
		if i > 0 {
			label = "      "
		}
		fmt.Fprintf(&b, "%s %s\n", label, usage)
	}
	if page.about != "" {
		fmt.Fprintf(&b, "\n%s\n", page.about)
	}
	for _, section := range page.sections {
		fmt.Fprintf(&b, "\n%s\n", st.Paint(section.heading, ui.Bold))
		width := 0
		for _, r := range section.rows {
			width = max(width, len(r.left()))
		}
		for _, r := range section.rows {
			// Pad by the plain length: color codes take no room.
			pad := strings.Repeat(" ", width-len(r.left())+2)
			fmt.Fprintf(&b, "  %s%s%s%s", st.Paint(r.name, ui.Cyan), strings.TrimPrefix(r.left(), r.name), pad, r.text)
			if r.note != "" {
				b.WriteString(" " + st.Paint(r.note, ui.Dim))
			}
			b.WriteString("\n")
		}
	}
	if page.footer != "" {
		fmt.Fprintf(&b, "\n%s\n", page.footer)
	}
	io.WriteString(w, b.String())
}

func (r helpRow) left() string {
	if r.args == "" {
		return r.name
	}
	return r.name + " " + r.args
}
