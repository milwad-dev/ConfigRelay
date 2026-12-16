package main

import (
	"bytes"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

var postID = regexp.MustCompile("^[1-9][0-9]{0,18}$")

const telegramMessageLimit = 10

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
	posts := telegramPosts{}
	posts.read(body, s)
	posts.links(s, telegramMessageLimit, add)
}

type telegramPosts map[uint64]*html.Node

// Ignore duplicate and pinned messages when following older preview pages.
func (posts telegramPosts) read(body []byte, s source) uint64 {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return 0
	}
	var oldest uint64
	for node := range doc.Descendants() {
		channel, id, ok := strings.Cut(attribute(node, "data-post"), "/")
		if !ok || !strings.EqualFold(channel, s.channel) || !postID.MatchString(id) || (s.post != "" && s.post != id) {
			continue
		}
		number, _ := strconv.ParseUint(id, 10, 64)
		if posts[number] == nil {
			posts[number] = node
			if oldest == 0 || number < oldest {
				oldest = number
			}
		}
	}
	return oldest
}

func (posts telegramPosts) links(s source, limit int, add func(string, string)) {
	ids := make([]uint64, 0, len(posts))
	for id := range posts {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var walk func(*html.Node, string)
	walk = func(n *html.Node, origin string) {
		if attribute(n, "data-post") != "" {
			return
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

	for _, id := range ids[max(0, len(ids)-limit):] {
		post := posts[id]
		origin := s.name + " https://t.me/" + attribute(post, "data-post")
		for child := range post.ChildNodes() {
			walk(child, origin)
		}
	}
}
