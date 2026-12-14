package main

import (
	"bytes"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

var postID = regexp.MustCompile("^[1-9][0-9]{0,18}$")
var telegramURI = regexp.MustCompile(`(?i)vless\\?://[^\s<>"\x{00a0}\x{200b}]+`)

func attribute(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}

	return ""
}

// Restrict extraction to message bodies attributed to the requested channel.
// A single-post preview can also contain earlier and later messages.
func telegramLinks(body []byte, s source, add func(string, string)) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return
	}
	var walk func(*html.Node, string)
	walk = func(n *html.Node, origin string) {
		if post := attribute(n, "data-post"); post != "" {
			channel, id, _ := strings.Cut(post, "/")
			if !strings.EqualFold(channel, s.channel) || !postID.MatchString(id) || (s.post != "" && s.post != id) {
				return
			}
			origin = s.name + " https://t.me/" + post
		}
		if origin != "" && slices.Contains(strings.Fields(attribute(n, "class")), "tgme_widget_message_text") {
			var text strings.Builder
			for child := range n.Descendants() {
				switch child.Type {
				case html.TextNode:
					text.WriteString(child.Data)
				case html.ElementNode:
					switch child.Data {
					case "br", "p", "div":
						text.WriteByte('\n')
					case "a":
						if href := normalizeLink(attribute(child, "href")); strings.HasPrefix(strings.ToLower(href), "vless://") {
							text.WriteByte('\n')
							text.WriteString(href)
							text.WriteByte('\n')
						}
					}
				}
			}
			for _, link := range telegramURI.FindAllString(text.String(), -1) {
				add(link, origin)
			}

			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, origin)
		}
	}

	walk(doc, "")
}
