// Package mailhtml reads the HTML of mail messages: their text and the
// pictures they refer to.
package mailhtml

import (
	"html"
	"mime"
	"net/url"
	"regexp"
	"strings"
)

// hiddenTags hold content that is not part of the readable text.
var hiddenTags = map[string]bool{"style": true, "script": true, "title": true}

// lineTags start a new line.
var lineTags = map[string]bool{
	"br": true, "p": true, "div": true, "tr": true, "li": true, "ul": true, "ol": true, "table": true, "hr": true,
	"blockquote": true, "pre": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
}

// lineBreaks in the source are spaces; Outlook wraps its HTML in mid-sentence.
var lineBreaks = strings.NewReplacer("\r", " ", "\n", " ")

// Text returns the readable text of an HTML message, one line per paragraph.
func Text(in string) string {
	var b strings.Builder
	hidden := ""
	for in != "" {
		text, rest, found := strings.Cut(in, "<")
		if hidden == "" {
			_, _ = lineBreaks.WriteString(&b, text)
		}
		if !found {
			break
		}
		if comment, ok := strings.CutPrefix(rest, "!--"); ok {
			_, in, _ = strings.Cut(comment, "-->")
			continue
		}
		tag, after, _ := strings.Cut(rest, ">")
		in = after
		name, closing := tagName(tag)
		switch {
		case hidden != "":
			if closing && name == hidden {
				hidden = ""
			}
		case hiddenTags[name] && !closing:
			hidden = name
		case lineTags[name]:
			b.WriteByte('\n')
		case name == "td" || name == "th":
			b.WriteByte(' ')
		}
	}
	return tidyLines(html.UnescapeString(b.String()))
}

func tagName(tag string) (name string, closing bool) {
	tag, closing = strings.CutPrefix(tag, "/")
	if i := strings.IndexAny(tag, " \t\r\n/"); i >= 0 {
		tag = tag[:i]
	}
	return strings.ToLower(tag), closing
}

// tidyLines trims every line and drops the empty ones.
func tidyLines(s string) string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// pictureRef is a reference to a picture that came with the message (RFC 2392).
var pictureRef = regexp.MustCompile(`(?i)\bcid:([^"'\s<>()]+)`)

// PictureIDs returns the ids of the message's own pictures the HTML refers to,
// in the form PictureID gives them.
func PictureIDs(in string) map[string]bool {
	ids := map[string]bool{}
	for _, ref := range pictureRef.FindAllStringSubmatch(in, -1) {
		ids[PictureID(html.UnescapeString(ref[1]))] = true
	}
	return ids
}

// PictureID brings a Content-ID header or a reference to it into one form.
func PictureID(id string) string {
	id = strings.Trim(strings.TrimSpace(id), "<>")
	if plain, err := url.PathUnescape(id); err == nil {
		return plain
	}
	return id
}

// ReplacePictures replaces references by the given addresses, keyed by
// PictureID. Other references stay as they are.
func ReplacePictures(in string, addresses map[string]string) string {
	if len(addresses) == 0 {
		return in
	}
	return pictureRef.ReplaceAllStringFunc(in, func(ref string) string {
		if address, ok := addresses[PictureID(html.UnescapeString(ref[len("cid:"):]))]; ok {
			return address
		}
		return ref
	})
}

// pictureTypes are the image types a message may show. The type ends up in the
// HTML, so anything else is not accepted.
var pictureTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/jpg": true, "image/gif": true, "image/webp": true, "image/bmp": true,
}

// PictureType returns the bare media type if it is a picture that can be shown.
func PictureType(contentType string) (string, bool) {
	t, _, err := mime.ParseMediaType(contentType)
	if err != nil || !pictureTypes[t] {
		return "", false
	}
	return t, true
}
