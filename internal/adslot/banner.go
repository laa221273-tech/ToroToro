// Package adslot defines the public advertising payload shared by the two services.
package adslot

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Banner struct {
	Title    string `json:"title"`
	ImageURL string `json:"imageUrl"`
	LinkURL  string `json:"linkUrl"`
}

type Response struct {
	Banner *Banner `json:"banner"`
}

func (b Banner) Valid() bool {
	title := strings.TrimSpace(b.Title)
	return title != "" && title == b.Title && utf8.RuneCountInString(title) <= 120 &&
		strings.IndexFunc(title, unicode.IsControl) < 0 && validURL(b.ImageURL) && validURL(b.LinkURL)
}

func validURL(value string) bool {
	if len(value) > 2048 || strings.ContainsRune(value, '\\') ||
		strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return false
	}
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Opaque == ""
}
