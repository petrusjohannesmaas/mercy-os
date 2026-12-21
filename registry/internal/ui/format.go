package ui

import (
	"fmt"
	"html"
	"html/template"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/opencontainers/go-digest"
)

// humanSize writes a byte count in metric units, such as 1.5 GB.
func humanSize(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	value := float64(n)
	for _, unit := range []string{"kB", "MB", "GB", "TB", "PB"} {
		value /= 1000
		if value < 1000 || unit == "PB" {
			return strings.Replace(fmt.Sprintf("%.1f", value), ".0", "", 1) + " " + unit
		}
	}
	return ""
}

// sizeHTML shows the size in human units, with the exact byte count as a tooltip.
func sizeHTML(n int64) template.HTML {
	return template.HTML(fmt.Sprintf(`<span title="%d bytes">%s</span>`, n, humanSize(n)))
}

// whenHTML shows a time as "15 December 2026, 22:40" inside a <time> element.
func whenHTML(t time.Time) template.HTML {
	if t.IsZero() {
		return "none"
	}
	return template.HTML(fmt.Sprintf(`<time datetime="%s">%s</time>`,
		html.EscapeString(t.Format(time.RFC3339)), html.EscapeString(t.Format("2 January 2006, 15:04"))))
}

// shortDigest keeps the algorithm and the first 12 characters, such as sha256:1a2b3c4d5e6f.
func shortDigest(d digest.Digest) string {
	hex := d.Encoded()
	if len(hex) > 12 {
		hex = hex[:12]
	}
	return d.Algorithm().String() + ":" + hex
}

var (
	hostRE     = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]{1,5})?$`)
	hostIPv6RE = regexp.MustCompile(`^\[[0-9A-Fa-f:.]+\](:[0-9]{1,5})?$`)
)

// safeHost returns the request's Host when it is safe to paste into a shell command.
// Anything else becomes a placeholder, because the header is chosen by the client.
func safeHost(host string) string {
	if hostRE.MatchString(host) || hostIPv6RE.MatchString(host) {
		return host
	}
	return "REGISTRY"
}

const maxFileName = 200

// downloadName turns an annotation title into a file name that cannot point anywhere else.
// The title is client input, so only its last path element is kept. It returns the short
// digest hex when nothing usable is left.
func downloadName(title string, d digest.Digest) string {
	name := path.Base(strings.ReplaceAll(strings.ToValidUTF8(title, ""), `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	for len(name) > maxFileName {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	if name == "" || name == "." || name == ".." {
		return strings.TrimPrefix(shortDigest(d), d.Algorithm().String()+":")
	}
	return name
}
