package jobposting

import (
	"strings"

	"golang.org/x/net/html"
)

func descriptionText(source string) (string, error) {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return "", err
	}
	var text strings.Builder
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		if node.Type == html.TextNode {
			text.WriteString(node.Data)
			return
		}
		block := false
		if node.Type == html.ElementNode {
			switch node.Data {
			case "script", "style", "template", "noscript", "iframe", "object", "head":
				return
			case "br", "p", "div", "section", "article", "ul", "ol", "li", "h1", "h2", "h3", "h4", "h5", "h6", "tr", "blockquote":
				block = true
				text.WriteByte('\n')
			case "td", "th":
				text.WriteByte(' ')
			}
			if node.Data == "li" {
				text.WriteString("- ")
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
		if block {
			text.WriteByte('\n')
		}
	}
	visit(doc)
	var lines []string
	for _, line := range strings.Split(text.String(), "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n"), nil
}
