package parse

import (
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Text converts the HTML of a post body into plain text.
func Text(body string) string {
	return render(body, renderer{})
}

// Markdown converts the HTML of a post body into Markdown. resolve may replace
// the address of an image or link, for example with a local file.
func Markdown(body string, resolve func(url string) string) string {
	return render(body, renderer{markdown: true, resolve: resolve})
}

// SearchText is the part of a post body worth searching: what the author wrote,
// without quoted messages, images or web addresses.
func SearchText(body string) string {
	return bareURL.ReplaceAllString(render(body, renderer{search: true}), "")
}

type renderer struct {
	markdown bool
	search   bool
	resolve  func(string) string
}

var (
	bareURL     = regexp.MustCompile(`(?i)\b(?:https?://|www\.)\S+`)
	blankLines  = regexp.MustCompile(`\n[ \t]*\n(?:[ \t]*\n)+`)
	spaceRuns   = regexp.MustCompile(`[ \t\r\n\x{a0}]+`)
	mdSpecials  = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", "&lt;", "#", `\#`)
	linkEscaper = strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E")
)

func render(body string, r renderer) string {
	context := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(body), context)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, n := range nodes {
		r.node(&b, n)
	}
	lines := strings.Split(b.String(), "\n")
	for i := range lines {
		lines[i] = strings.Trim(lines[i], " ")
	}
	return strings.TrimSpace(blankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

func (r renderer) children(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		r.node(&b, c)
	}
	return b.String()
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *html.Node, class string) bool {
	for _, c := range strings.Fields(attr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

// isQuote reports whether n is part of a quoted message.
func isQuote(n *html.Node) bool {
	return n.Data == "blockquote" || hasClass(n, "quoteheader") || hasClass(n, "quotefooter")
}

// isThemeImage reports whether src is a forum icon rather than post content.
func isThemeImage(src string) bool {
	return strings.HasPrefix(src, "https://cdn.geekhack.org/Themes/")
}

func (r renderer) address(href string) string {
	u := absoluteURL(href)
	if u == "" {
		return ""
	}
	if id := attachID(u); id != 0 {
		u = AttachmentURL(firstNumber(topicParam, u), id)
	}
	if r.resolve != nil {
		u = r.resolve(u)
	}
	return linkEscaper.Replace(u)
}

func (r renderer) link(b *strings.Builder, label, target string) {
	switch {
	case target == "" || r.search:
		b.WriteString(label)
	case r.markdown:
		if label == "" {
			label = target
		}
		b.WriteString("[" + label + "](" + target + ")")
	case label == "" || strings.ReplaceAll(label, " ", "%20") == target:
		b.WriteString(target)
	default:
		b.WriteString(label + " (" + target + ")")
	}
}

func (r renderer) node(b *strings.Builder, n *html.Node) {
	if n.Type == html.TextNode {
		text := spaceRuns.ReplaceAllString(n.Data, " ")
		if r.markdown {
			text = mdSpecials.Replace(text)
		}
		b.WriteString(text)
		return
	}
	if n.Type != html.ElementNode {
		return
	}
	if r.search && isQuote(n) {
		b.WriteString("\n")
		return
	}
	switch n.Data {
	case "script", "style":
		return
	case "br":
		b.WriteString("\n")
	case "hr":
		b.WriteString("\n\n---\n\n")
	case "img":
		if isThemeImage(attr(n, "src")) || r.search && !hasClass(n, "smiley") {
			return
		}
		if hasClass(n, "smiley") {
			b.WriteString(attr(n, "alt"))
			return
		}
		if u := r.address(attr(n, "src")); u != "" {
			if r.markdown {
				b.WriteString("![](" + u + ")")
			} else {
				b.WriteString("[image: " + u + "]")
			}
		}
	case "a":
		href := attr(n, "href")
		inner := strings.TrimSpace(r.children(n))
		if attachID(absoluteURL(href)) != 0 && strings.Contains(inner, "](") || strings.HasPrefix(inner, "[image: ") {
			b.WriteString(inner) // thumbnail linking to the same file
			return
		}
		if r.markdown && strings.HasPrefix(inner, "http") {
			inner = strings.ReplaceAll(inner, `\_`, "_")
		}
		r.link(b, inner, r.address(href))
	case "blockquote":
		quoted := strings.TrimSpace(blankLines.ReplaceAllString(r.children(n), "\n\n"))
		b.WriteString("\n> " + strings.ReplaceAll(quoted, "\n", "\n> ") + "\n\n")
	case "strong", "b":
		r.wrap(b, n, "**")
	case "em", "i":
		r.wrap(b, n, "*")
	case "li":
		b.WriteString("\n- " + strings.TrimSpace(r.children(n)))
	case "tr", "ul", "ol", "table":
		b.WriteString("\n" + r.children(n) + "\n")
	case "td", "th":
		b.WriteString(r.children(n) + " ")
	case "pre", "code":
		plain := renderer{resolve: r.resolve}
		code := strings.TrimSpace(plain.children(n))
		if r.markdown {
			b.WriteString("\n```\n" + code + "\n```\n")
		} else {
			b.WriteString("\n" + code + "\n")
		}
	case "div":
		if video, ok := strings.CutPrefix(attr(n, "id"), "oh_"); ok && hasClass(n, "youtube") {
			b.WriteString("\n")
			r.link(b, "", "https://youtu.be/"+linkEscaper.Replace(video))
			b.WriteString("\n")
			return
		}
		b.WriteString("\n" + r.children(n) + "\n")
	default:
		b.WriteString(r.children(n))
	}
}

func (r renderer) wrap(b *strings.Builder, n *html.Node, mark string) {
	inner := r.children(n)
	trimmed := strings.TrimSpace(inner)
	if !r.markdown || trimmed == "" || strings.Contains(trimmed, "\n") {
		b.WriteString(inner)
		return
	}
	b.WriteString(mark + trimmed + mark)
	if strings.HasSuffix(inner, " ") {
		b.WriteString(" ")
	}
}
