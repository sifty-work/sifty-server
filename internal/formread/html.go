package formread

import (
	"bytes"
	"cmp"
	"maps"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

func parseHTML(body []byte) (any, bool) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, false
	}
	elements := []any{}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || (n.Data != "input" && n.Data != "select" && n.Data != "textarea") {
			continue
		}
		name, _ := attr(n, "name")
		if name == "" {
			continue
		}
		value, _ := attr(n, "value")
		_, required := attr(n, "required")
		kind, _ := attr(n, "type")
		e := map[string]any{"name": name, "value": value, "required": required, "type": cmp.Or(strings.ToLower(kind), "text")}
		switch n.Data {
		case "textarea":
			e["type"], e["value"] = n.Data, text(textOf(n))
		case "select":
			e["type"], e["options"] = n.Data, options(n)
		}
		elements = append(elements, e)
	}
	return map[string]any{"elements": elements}, len(elements) > 0
}

func options(sel *html.Node) []any {
	out := []any{}
	for n := range sel.Descendants() {
		value, has := attr(n, "value")
		if label := text(textOf(n)); n.Type == html.ElementNode && n.Data == "option" && label != "" && (!has || value != "") {
			out = append(out, map[string]any{"label": label, "value": value})
		}
	}
	return out
}

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func textOf(n *html.Node) string {
	var b strings.Builder
	for c := range n.Descendants() {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

func named(root any, re *regexp.Regexp) any {
	doc, _ := root.(map[string]any)
	items, _ := doc["elements"].([]any)
	picked := []any{}
	for _, item := range items {
		e, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := text(e["name"])
		m := re.FindStringSubmatch(name)
		if m == nil {
			continue
		}
		e = maps.Clone(e)
		e["label"] = name
		if len(m) > 1 && m[1] != "" {
			e["label"] = m[1]
		}
		picked = append(picked, e)
	}
	return map[string]any{"elements": picked}
}
