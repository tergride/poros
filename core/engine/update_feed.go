package engine

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	versionNumber  = `(0|[1-9][0-9]*)`
	releaseVersion = versionNumber + `\.` + versionNumber + `\.` + versionNumber + `(?:-(alpha|beta)\.([1-9][0-9]*))?`

	// releasesFeed is the newest release of tergride/poros: GitHub redirects to it without an API limit, and it is
	// 404 until the first release.
	releasesFeed     = "https://github.com/tergride/poros/releases/latest/download/latest.json"
	releasesDownload = "https://github.com/tergride/poros/releases/download/v%s/%s"
	// releasesAtom lists the releases of tergride/poros, pre-releases too, newest first; a beta version is a
	// pre-release tagged vX.Y.Z-beta.N. Older betas used vX.Y.Z.
	releasesAtom    = "https://github.com/tergride/poros/releases.atom"
	releasesGitHub  = "https://github.com/tergride/poros/releases/"
	feedMaxBytes    = 1 << 20
	notesMaxBytes   = 64 << 10
	archiveMaxBytes = 512 << 20
	downloadTimeout = 30 * time.Minute
)

var (
	versionPattern = regexp.MustCompile(`^` + releaseVersion + `$`)
	sha256Pattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// releaseFeed is latest.json of a release.
type releaseFeed struct {
	Version string          `json:"version"`
	File    string          `json:"file"`
	Size    int64           `json:"size"`
	SHA256  string          `json:"sha256"`
	Notes   json.RawMessage `json:"notes,omitempty"`
}

// Missing or malformed notes must not prevent a verified update from installing.
func (s *UpdateState) setReady(feed releaseFeed) {
	s.State, s.Version, s.Notes = UpdateReady, feed.Version, nil
	var notes UpdateNotes
	if json.Unmarshal(feed.Notes, &notes) != nil {
		return
	}
	notes.RU, notes.EN = strings.TrimSpace(notes.RU), strings.TrimSpace(notes.EN)
	if notes.RU != "" || notes.EN != "" {
		s.Notes = &notes
	}
}

func parseFeed(data []byte) (releaseFeed, error) {
	var feed releaseFeed
	if err := json.Unmarshal(data, &feed); err != nil {
		return feed, fmt.Errorf("the update information could not be read: %w", err)
	}
	switch {
	case !versionPattern.MatchString(feed.Version):
		return feed, fmt.Errorf("the update information has no version: %q", feed.Version)
	case feed.File != "Poros-"+feed.Version+"-windows-amd64.zip":
		return feed, fmt.Errorf("the update information names an unexpected file: %q", feed.File)
	case !sha256Pattern.MatchString(feed.SHA256):
		return feed, fmt.Errorf("the update information has no SHA-256")
	case feed.Size <= 0 || feed.Size > archiveMaxBytes:
		return feed, fmt.Errorf("the update information has an unexpected size: %d", feed.Size)
	}
	if len(feed.Notes) > notesMaxBytes {
		feed.Notes = nil
	}
	return feed, nil
}

// Compare canonical decimal strings without imposing a machine word limit.
func newerVersion(candidate, current string) bool {
	a, b := versionPattern.FindStringSubmatch(candidate), versionPattern.FindStringSubmatch(current)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i <= 5; i++ {
		if a[i] == b[i] {
			continue
		}
		if i == 4 {
			// A full release follows both prerelease channels.
			return a[i] == "" || (b[i] != "" && a[i] > b[i])
		}
		if len(a[i]) != len(b[i]) {
			return len(a[i]) > len(b[i])
		}
		return a[i] > b[i]
	}
	return false
}

// An alpha is installed manually. Check the feed and persisted records too.
func offeredVersion(version string, beta bool) bool {
	match := versionPattern.FindStringSubmatch(version)
	return match != nil && (match[4] == "" || beta && match[4] == "beta")
}

// feedURL is latest.json of the release to check: the newest full one, or with beta versions the newest of all;
// "" is no release yet.
func (e *Engine) feedURL(ctx context.Context, beta bool) (string, error) {
	if !beta {
		return e.upd.feedURL, nil
	}
	version, err := e.newestRelease(ctx)
	if err != nil || version == "" {
		return "", err
	}
	if e.upd.releasesURL == releasesAtom {
		return releasesGitHub + "download/v" + version + "/latest.json", nil
	}
	base, err := url.Parse(e.upd.releasesURL)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(&url.URL{Path: "download/v" + version + "/latest.json"}).String(), nil
}

// releasesList is the part of the Atom list of releases a check reads: the page of each release, which ends with
// its tag.
type releasesList struct {
	Entries []struct {
		Links []struct {
			Href string `xml:"href,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

// newestRelease selects the highest stable or beta tag.
func (e *Engine) newestRelease(ctx context.Context) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, e.upd.releasesURL, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("User-Agent", e.userAgent)
	response, err := e.client.Do(request)
	if err != nil {
		return "", fmt.Errorf("check for updates: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return "", nil
	}
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("check for updates: %s", response.Status)
	}
	var list releasesList
	if err = xml.NewDecoder(io.LimitReader(response.Body, feedMaxBytes)).Decode(&list); err != nil {
		return "", fmt.Errorf("the list of releases could not be read: %w", err)
	}
	newest := ""
	for _, entry := range list.Entries {
		for _, link := range entry.Links {
			_, tag, found := strings.Cut(link.Href, "/releases/tag/v")
			if found && offeredVersion(tag, true) && (newest == "" || newerVersion(tag, newest)) {
				newest = tag
			}
		}
	}
	return newest, nil
}

// fetchFeed reads the latest.json at link; nil is no release yet.
func (e *Engine) fetchFeed(ctx context.Context, link string) (*releaseFeed, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", e.userAgent)
	response, err := e.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("check for updates: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("check for updates: %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, feedMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("check for updates: %w", err)
	}
	if len(data) > feedMaxBytes {
		return nil, errors.New("the update information is too large")
	}
	feed, err := parseFeed(data)
	return &feed, err
}

// archiveURL is the release's archive: on GitHub by its tag, elsewhere next to the feed at feedURL.
func archiveURL(feed releaseFeed, feedURL string) (string, error) {
	if strings.HasPrefix(feedURL, releasesGitHub) {
		return fmt.Sprintf(releasesDownload, feed.Version, feed.File), nil
	}
	base, err := url.Parse(feedURL)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(&url.URL{Path: feed.File}).String(), nil
}

// fetchArchive downloads the release into the update folder of the data, unless an earlier run left it whole, and
// checks its size and SHA-256.
func (e *Engine) fetchArchive(ctx context.Context, feed releaseFeed, feedURL string) error {
	dir := e.updateDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := checkUpdateDir(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, feed.File)
	dropOtherArchives(dir, feed.File)
	if archiveIntact(path, feed) == nil {
		return nil
	}
	e.upd.mu.Lock()
	if err := ctx.Err(); err != nil {
		e.upd.mu.Unlock()
		return err
	}
	e.setUpdates(func(s *UpdateState) { s.State, s.Version = UpdateDownloading, feed.Version })
	e.upd.mu.Unlock()

	link, err := archiveURL(feed, feedURL)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", e.userAgent)
	// No limit for the whole download, only the context's: the archive is large.
	response, err := (&http.Client{Transport: e.client.Transport}).Do(request)
	if err != nil {
		return fmt.Errorf("download the update: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download the update: %s", response.Status)
	}
	err = writeUpdateFile(path, io.LimitReader(response.Body, feed.Size+1), func(temp string) error {
		return archiveIntact(temp, feed)
	})
	if err != nil {
		return fmt.Errorf("download the update: %w", err)
	}
	return nil
}
