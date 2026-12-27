// Package subfetch downloads a subscription and reads what the provider tells about it: traffic, expiry, title,
// links, how often to update. Response headers come first; `#key: value` lines at the top of the body fill in
// what the headers left out, as some providers put them there.
package subfetch

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"PorosCore/internal/httperr"
)

// MaxBody bounds a subscription: tens of thousands of servers fit, an endless stream does not.
const MaxBody = 64 << 20

// Longer header values are not metadata but noise, and a line break in one could smuggle a header.
const maxHeaderValue = 1000

// The `#key: value` scan looks only at the head of the body.
const metadataHead = 16 << 10

// maxUpdateInterval caps profile-update-interval at a year.
const maxUpdateInterval = 366 * 24 * time.Hour

// Info is what the provider said about the subscription. Zero values mean it said nothing.
type Info struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	// Total is the traffic quota in bytes; HasQuota tells a quota of 0 from no quota.
	Total    int64 `json:"total"`
	HasQuota bool  `json:"hasQuota"`
	// Expire is Unix seconds.
	Expire         int64         `json:"expire"`
	UpdateInterval time.Duration `json:"updateInterval"`
	Title          string        `json:"title"`
	WebPageURL     string        `json:"webPageUrl"`
	SupportURL     string        `json:"supportUrl"`
	Announce       string        `json:"announce"`
}

type Result struct {
	Body []byte
	Info Info
}

var (
	ErrTooLarge       = fmt.Errorf("the subscription is larger than %d MiB", MaxBody>>20)
	ErrEmpty          = errors.New("the subscription is empty")
	ErrDeviceRequired = errors.New("the provider requires a device ID")
	ErrDeviceLimit    = errors.New("the device limit has been reached")
	ErrDeviceBlocked  = errors.New("the provider blocked this device")
)

// Fetch downloads rawURL through client, with the extra headers the user agreed to send.
func Fetch(ctx context.Context, client *http.Client, rawURL, userAgent string, extra http.Header) (Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Result{}, httperr.Request(err)
	}
	for name, values := range extra {
		req.Header[http.CanonicalHeaderKey(name)] = values
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	// Each redirect starts with the original headers. A subscription URL can
	// contain credentials, and device details belong only to its origin.
	download := *client
	leftOrigin := false
	download.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if client.CheckRedirect != nil {
			if err := client.CheckRedirect(next, via); err != nil {
				return err
			}
		} else if len(via) >= 10 {
			return httperr.ErrRedirectLimit
		}
		next.Header.Del("Referer")
		if leftOrigin || !sameOrigin(req.URL, next.URL) {
			leftOrigin = true
			for name := range extra {
				next.Header.Del(name)
			}
		}
		return nil
	}
	resp, err := download.Do(req)
	if err != nil {
		return Result{}, httperr.Request(err)
	}
	defer resp.Body.Close()
	// A provider may return a valid placeholder profile even on a refusal.
	flag := func(name string) bool {
		for _, value := range resp.Header.Values(name) {
			if strings.EqualFold(strings.TrimSpace(value), "true") {
				return true
			}
		}
		return false
	}
	switch {
	case flag("X-Hwid-Blocked"):
		return Result{}, ErrDeviceBlocked
	case flag("X-Hwid-Max-Devices-Reached") || flag("X-Hwid-Limit"):
		return Result{}, ErrDeviceLimit
	case flag("X-Hwid-Not-Supported"):
		return Result{}, ErrDeviceRequired
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Result{}, errors.New(statusMessage(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return Result{}, httperr.Request(err)
	}
	if len(body) > MaxBody {
		return Result{}, ErrTooLarge
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return Result{}, ErrEmpty
	}
	return Result{Body: body, Info: providerInfo(resp.Header, body)}, nil
}

func statusMessage(code int) string {
	return fmt.Sprintf("the server answered %d %s", code, http.StatusText(code))
}

// SavedError also covers groups restored from a backup created by an older client.
func SavedError(message string) string {
	if message == ErrTooLarge.Error() {
		return message
	}
	var code int
	if _, err := fmt.Sscanf(message, "the server answered %d", &code); err == nil && code >= 100 && code <= 999 && message == statusMessage(code) {
		return message
	}
	return httperr.SavedMessage(message)
}

func sameOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

func providerInfo(h http.Header, body []byte) Info {
	var info Info
	seen := make(map[string]bool)
	get := func(name string) string {
		value := strings.TrimSpace(h.Get(name))
		if len(value) >= maxHeaderValue || strings.ContainsAny(value, "\r\n") {
			return ""
		}
		return value
	}
	if value := get("Subscription-Userinfo"); value != "" {
		applyUserInfo(&info, value, seen)
	}
	interval := get("Profile-Update-Interval")
	if interval == "" {
		interval = get("X-Profile-Update-Interval")
	}
	info.UpdateInterval = parseUpdateInterval(interval)
	info.Title = decodeValue(get("Profile-Title"))
	info.WebPageURL = get("Profile-Web-Page-Url")
	info.SupportURL = get("Support-Url")
	info.Announce = decodeValue(get("Announce"))
	fillFromBody(&info, body, seen)
	return info
}

var userInfoField = regexp.MustCompile(`(?i)\b(upload|download|total|expire)\s*=\s*(\d+)`)

// applyUserInfo reads "upload=1; download=2; total=3; expire=1700000000". Some providers give expire in milliseconds.
func applyUserInfo(info *Info, value string, seen map[string]bool) {
	matches := userInfoField.FindAllStringSubmatch(value, -1)
	for _, m := range matches {
		field := strings.ToLower(m[1])
		if seen[field] {
			continue
		}
		n, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil {
			continue
		}
		switch field {
		case "upload":
			info.Upload = n
		case "download":
			info.Download = n
		case "total":
			info.Total, info.HasQuota = n, true
		case "expire":
			if n >= 1_000_000_000_000 {
				n /= 1000
			}
			if n > 8_640_000_000_000 { // Maximum Unix seconds representable by a JavaScript Date.
				continue
			}
			info.Expire = n
		}
		seen[field] = true
	}
}

// parseUpdateInterval reads hours, tolerating h, d and s suffixes and quotes, between an hour and a year.
func parseUpdateInterval(raw string) time.Duration {
	s := strings.ToLower(strings.Trim(strings.TrimSpace(raw), `"'`))
	unit := time.Hour
	switch {
	case strings.HasSuffix(s, "h"):
		s = strings.TrimSuffix(s, "h")
	case strings.HasSuffix(s, "d"):
		s, unit = strings.TrimSuffix(s, "d"), 24*time.Hour
	case strings.HasSuffix(s, "s"):
		s, unit = strings.TrimSuffix(s, "s"), time.Second
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	if n > int64(maxUpdateInterval/unit) {
		return maxUpdateInterval
	}
	return max(time.Duration(n)*unit, time.Hour).Truncate(time.Hour)
}

// decodeValue reads a value that may be "base64:<text>", as providers send non-ASCII titles.
func decodeValue(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) < 7 || !strings.EqualFold(s[:7], "base64:") {
		return s
	}
	decoded, ok := decodeBase64(strings.TrimSpace(s[7:]))
	if !ok {
		return ""
	}
	return strings.TrimSpace(string(decoded))
}

// fillFromBody reads leading `#key: value` or `//key: value` lines, decoding the head first when the body is one base64 blob.
func fillFromBody(info *Info, body []byte, seen map[string]bool) {
	head := bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(body), []byte("\uFEFF")))
	cut := len(head) > metadataHead
	if cut {
		head = head[:metadataHead]
	}
	if compact := withoutSpace(head); looksLikeBase64(compact) {
		// A head cut in the middle of a quantum still decodes up to the cut.
		if cut {
			compact = compact[:len(compact)&^3]
		}
		if decoded, ok := decodeBase64(string(compact)); ok {
			head = bytes.TrimPrefix(bytes.TrimSpace(decoded), []byte("\uFEFF"))
		}
	}
	for line := range strings.Lines(string(head)) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var comment string
		switch {
		case strings.HasPrefix(line, "//"):
			comment = line[2:]
		case strings.HasPrefix(line, "#"):
			comment = line[1:]
		default:
			return
		}
		key, value, ok := strings.Cut(comment, ":")
		if !ok {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		switch {
		case strings.HasPrefix(key, "subscription-userinfo"):
			applyUserInfo(info, value, seen)
		case strings.HasPrefix(key, "profile-update-interval") && info.UpdateInterval == 0:
			info.UpdateInterval = parseUpdateInterval(value)
		case strings.HasPrefix(key, "profile-title") && info.Title == "":
			info.Title = decodeValue(value)
		case strings.HasPrefix(key, "profile-web-page-url") && info.WebPageURL == "":
			info.WebPageURL = value
		case strings.HasPrefix(key, "support-url") && info.SupportURL == "":
			info.SupportURL = value
		case (strings.HasPrefix(key, "announce") || strings.HasPrefix(key, "notice")) && info.Announce == "":
			info.Announce = decodeValue(value)
		}
	}
}

func withoutSpace(b []byte) []byte {
	return bytes.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, b)
}

func looksLikeBase64(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	for _, c := range b {
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '+', c == '/', c == '-', c == '_', c == '=':
		default:
			return false
		}
	}
	return true
}

// decodeBase64 accepts the standard and URL alphabets, with or without padding.
func decodeBase64(s string) ([]byte, bool) {
	s = strings.TrimRight(s, "=")
	for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		if decoded, err := enc.DecodeString(s); err == nil {
			return decoded, true
		}
	}
	return nil, false
}
