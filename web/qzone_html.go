package web

import (
	"encoding/json"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// QzoneFeedContent is the structured portion extracted from a legacy HTML
// friend-feed entry. Nil means the template did not expose a trustworthy value.
type QzoneFeedContent struct {
	TID             *string  `json:"tid"`
	Content         *string  `json:"content"`
	ContentComplete *bool    `json:"content_complete"`
	Images          []string `json:"images"`
	LikeCount       *int64   `json:"like_count"`
	CommentCount    *int64   `json:"comment_count"`
}

type htmlNode struct {
	tag      string
	text     string
	attrs    map[string]string
	children []*htmlNode
	parent   *htmlNode
	isText   bool
}

func newHTMLRoot() *htmlNode { return &htmlNode{tag: "#document", attrs: map[string]string{}} }

var voidHTMLElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true,
	"img": true, "input": true, "link": true, "meta": true, "param": true, "source": true,
	"track": true, "wbr": true,
}

func parseHTMLTag(source string) (name string, attrs map[string]string, selfClosing bool, consumed int) {
	attrs = map[string]string{}
	i := 1
	for i < len(source) && (source[i] == ' ' || source[i] == '\t' || source[i] == '\r' || source[i] == '\n') {
		i++
	}
	start := i
	for i < len(source) {
		ch := source[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == ':' {
			i++
		} else {
			break
		}
	}
	if start == i {
		return "", nil, false, 1
	}
	name = strings.ToLower(source[start:i])
	for i < len(source) {
		for i < len(source) && (source[i] == ' ' || source[i] == '\t' || source[i] == '\r' || source[i] == '\n') {
			i++
		}
		if i >= len(source) {
			return name, attrs, selfClosing, i
		}
		if source[i] == '>' {
			return name, attrs, selfClosing, i + 1
		}
		if source[i] == '/' && i+1 < len(source) && source[i+1] == '>' {
			return name, attrs, true, i + 2
		}
		if source[i] == '/' {
			i++
			continue
		}
		keyStart := i
		for i < len(source) && source[i] != '=' && source[i] != '>' && source[i] != '/' && source[i] != ' ' && source[i] != '\t' && source[i] != '\r' && source[i] != '\n' {
			i++
		}
		if keyStart == i {
			i++
			continue
		}
		key := strings.ToLower(source[keyStart:i])
		for i < len(source) && (source[i] == ' ' || source[i] == '\t' || source[i] == '\r' || source[i] == '\n') {
			i++
		}
		value := ""
		if i < len(source) && source[i] == '=' {
			i++
			for i < len(source) && (source[i] == ' ' || source[i] == '\t' || source[i] == '\r' || source[i] == '\n') {
				i++
			}
			if i < len(source) && (source[i] == '\'' || source[i] == '"') {
				quote := source[i]
				i++
				valueStart := i
				for i < len(source) && source[i] != quote {
					i++
				}
				value = source[valueStart:i]
				if i < len(source) {
					i++
				}
			} else {
				valueStart := i
				for i < len(source) && source[i] != '>' && source[i] != ' ' && source[i] != '\t' && source[i] != '\r' && source[i] != '\n' {
					i++
				}
				value = strings.TrimSuffix(source[valueStart:i], "/")
				if strings.HasSuffix(source[valueStart:i], "/") {
					selfClosing = true
				}
			}
		}
		attrs[key] = html.UnescapeString(value)
	}
	return name, attrs, selfClosing, i
}

func parseHTMLDocument(source string) *htmlNode {
	root := newHTMLRoot()
	current := root
	lower := strings.ToLower(source)
	for pos := 0; pos < len(source); {
		if source[pos] != '<' {
			next := strings.IndexByte(source[pos:], '<')
			if next < 0 {
				next = len(source) - pos
			}
			text := source[pos : pos+next]
			if text != "" {
				current.children = append(current.children, &htmlNode{isText: true, text: html.UnescapeString(text), parent: current})
			}
			pos += next
			continue
		}
		if strings.HasPrefix(source[pos:], "<!--") {
			end := strings.Index(source[pos+4:], "-->")
			if end < 0 {
				break
			}
			pos += 4 + end + 3
			continue
		}
		if strings.HasPrefix(source[pos:], "</") {
			end := strings.IndexByte(source[pos:], '>')
			if end < 0 {
				break
			}
			name := strings.ToLower(strings.TrimSpace(source[pos+2 : pos+end]))
			if space := strings.IndexAny(name, " \t\r\n"); space >= 0 {
				name = name[:space]
			}
			for node := current; node != root; node = node.parent {
				if node.tag == name {
					current = node.parent
					break
				}
			}
			pos += end + 1
			continue
		}
		if strings.HasPrefix(source[pos:], "<!") || strings.HasPrefix(source[pos:], "<?") {
			end := strings.IndexByte(source[pos:], '>')
			if end < 0 {
				break
			}
			pos += end + 1
			continue
		}
		name, attrs, selfClosing, consumed := parseHTMLTag(source[pos:])
		if name == "" {
			current.children = append(current.children, &htmlNode{isText: true, text: "<", parent: current})
			pos++
			continue
		}
		if name == "li" {
			for node := current; node != root; node = node.parent {
				if node.tag == "li" {
					current = node.parent
					break
				}
			}
		}
		node := &htmlNode{tag: name, attrs: attrs, parent: current}
		current.children = append(current.children, node)
		pos += consumed
		if name == "script" || name == "style" {
			closing := "</" + name
			end := strings.Index(lower[pos:], closing)
			if end < 0 {
				break
			}
			pos += end
			closeEnd := strings.IndexByte(source[pos:], '>')
			if closeEnd < 0 {
				break
			}
			pos += closeEnd + 1
			continue
		}
		if !selfClosing && !voidHTMLElements[name] {
			current = node
		}
	}
	return root
}

func htmlDescendants(root *htmlNode) []*htmlNode {
	var result []*htmlNode
	var walk func(*htmlNode)
	walk = func(node *htmlNode) {
		for _, child := range node.children {
			if !child.isText {
				result = append(result, child)
				walk(child)
			}
		}
	}
	walk(root)
	return result
}

func hasHTMLClass(node *htmlNode, class string) bool {
	if node == nil {
		return false
	}
	for _, candidate := range strings.Fields(node.attrs["class"]) {
		if candidate == class {
			return true
		}
	}
	return false
}

var htmlWhitespace = regexp.MustCompile(`\s+`)
var htmlNewlineSpaces = regexp.MustCompile(` *\n *`)
var htmlManyNewlines = regexp.MustCompile(`\n{3,}`)

func htmlNodeText(root *htmlNode) string {
	var out strings.Builder
	var walk func(*htmlNode)
	walk = func(node *htmlNode) {
		for _, child := range node.children {
			if child.isText {
				out.WriteString(htmlWhitespace.ReplaceAllString(child.text, " "))
				continue
			}
			if child.attrs["data-cmd"] == "qz_toggle" || hasHTMLClass(child, "load_img") || child.tag == "script" || child.tag == "style" {
				continue
			}
			switch child.tag {
			case "br":
				out.WriteByte('\n')
			case "img":
				out.WriteString(child.attrs["alt"])
			default:
				block := child.tag == "div" || child.tag == "p" || child.tag == "li"
				if block {
					out.WriteByte('\n')
				}
				walk(child)
				if block {
					out.WriteByte('\n')
				}
			}
		}
	}
	walk(root)
	text := htmlNewlineSpaces.ReplaceAllString(out.String(), "\n")
	text = htmlManyNewlines.ReplaceAllString(text, "\n\n")
	return strings.TrimSpace(text)
}

func feedContentNode(node, body *htmlNode) bool {
	for parent := node.parent; parent != nil && parent != body; parent = parent.parent {
		if hasHTMLClass(parent, "mod-comments") || hasHTMLClass(parent, "comments-list") || hasHTMLClass(parent, "f-item-passive") || hasHTMLClass(parent, "f-ct-video") {
			return false
		}
	}
	return true
}

func feedCount(value any) *int64 {
	if value == nil {
		return nil
	}
	var number int64
	var ok bool
	switch v := value.(type) {
	case string:
		if v != "" && strings.Trim(v, "0123456789") == "" {
			number, ok = int64Value(json.Number(v))
		}
	case json.Number:
		number, ok = nonNegativeSafeInteger(v)
	case int:
		number, ok = int64(v), v >= 0
	case int64:
		number, ok = v, v >= 0
	case uint64:
		if v <= 9007199254740991 {
			number, ok = int64(v), true
		}
	}
	if !ok || number < 0 {
		return nil
	}
	return &number
}

func validFeedImage(value string) *string {
	if value == "" {
		return nil
	}
	if strings.HasPrefix(value, "//") {
		value = "https:" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil
	}
	result := parsed.String()
	return &result
}

// ParseQzoneFeedContent parses HTML as inert data and extracts only the post's
// own content, excluding comments, avatars, nested reposts and video covers.
func ParseQzoneFeedContent(document, key string, uin, appid int64, likeCount, commentCount any) QzoneFeedContent {
	root := parseHTMLDocument(document)
	result := QzoneFeedContent{LikeCount: feedCount(likeCount), CommentCount: feedCount(commentCount)}
	var body *htmlNode
	for _, node := range htmlDescendants(root) {
		if hasHTMLClass(node, "f-item") && node.attrs["data-key"] == key {
			body = node
			break
		}
	}
	if body == nil {
		return result
	}
	contentRoot := body
	for parent := body.parent; parent != nil; parent = parent.parent {
		if hasHTMLClass(parent, "f-single") {
			contentRoot = parent
			break
		}
	}
	bodyElements := htmlDescendants(body)
	for _, node := range bodyElements {
		if !feedContentNode(node, body) {
			continue
		}
		if appid == 311 && node.attrs["name"] == "feed_data" && node.attrs["data-uin"] == strconv.FormatInt(uin, 10) && node.attrs["data-fkey"] == key {
			if tid := node.attrs["data-tid"]; tid != "" {
				result.TID = &tid
			}
		}
	}
	var excerpt, complete *htmlNode
	for _, node := range bodyElements {
		if !feedContentNode(node, body) || !hasHTMLClass(node, "f-info") {
			continue
		}
		if hasHTMLClass(node, "qz_info_complete") {
			if htmlNodeText(node) != "" {
				complete = node
			}
		} else if excerpt == nil {
			excerpt = node
		}
	}
	contentNode := excerpt
	if complete != nil {
		contentNode = complete
	}
	if contentNode != nil {
		text := htmlNodeText(contentNode)
		result.Content = &text
		isComplete := complete != nil
		if !isComplete {
			isComplete = true
			for _, node := range htmlDescendants(contentNode) {
				if node.attrs["data-cmd"] == "qz_toggle" {
					isComplete = false
					break
				}
			}
		}
		result.ContentComplete = &isComplete
	}
	images := []string{}
	seen := map[string]bool{}
	for _, item := range bodyElements {
		if !feedContentNode(item, body) || !hasHTMLClass(item, "img-item") || item.attrs["data-v_itemid"] != "" || item.attrs["data-videotype"] != "" {
			continue
		}
		origin, exists := item.attrs["data-originurl"]
		if !exists {
			origin = item.attrs["data-url3"]
		}
		if full := validFeedImage(origin); full != nil {
			if !seen[*full] {
				seen[*full] = true
				images = append(images, *full)
			}
			continue
		}
		for _, image := range htmlDescendants(item) {
			if image.tag != "img" {
				continue
			}
			source, exists := image.attrs["truesrc"]
			if !exists {
				source = image.attrs["src"]
			}
			if full := validFeedImage(source); full != nil && !seen[*full] {
				seen[*full] = true
				images = append(images, *full)
			}
		}
	}
	result.Images = images
	if result.LikeCount == nil {
		for _, node := range htmlDescendants(contentRoot) {
			if hasHTMLClass(node, "qz_like_btn_v3") && feedContentNode(node, contentRoot) {
				result.LikeCount = feedCount(node.attrs["data-likecnt"])
				break
			}
		}
	}
	return result
}
