// Package release finds container releases, downloads them and verifies their signatures. No code path outside this package
// can make a VerifiedFile, so the compiler keeps unverified downloads from being installed.
package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/studcavity/AmpliPi/os/updater/state"
)

// Release is one published release and its assets (name to URL).
type Release struct {
	Tag    string
	URL    string // the release page, for humans
	Assets map[string]string
}

// ErrRateLimited is returned when GitHub answers 403 or 429; the caller waits for the next scheduled check.
var ErrRateLimited = errors.New("rate limited by the release server")

// Source lists releases.
type Source interface {
	List(ctx context.Context) ([]Release, error)
}

// NewSource makes the source named in the settings. githubAPI is "https://api.github.com" except in tests.
func NewSource(s state.Source, version string, client *http.Client, githubAPI string) (Source, error) {
	switch s.Type {
	case "github":
		return &gitHub{repo: s.Repo, ua: "amplipi-updater/" + version, api: githubAPI, c: client}, nil
	case "index":
		return &index{url: strings.TrimRight(s.URL, "/") + "/index.json", ua: "amplipi-updater/" + version, c: client}, nil
	}
	return nil, fmt.Errorf("unknown source type %q", s.Type)
}

type gitHub struct {
	repo, ua, api string
	c             *http.Client
}

type ghRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	HTMLURL    string `json:"html_url"`
	Assets     []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func getJSON(ctx context.Context, c *http.Client, ua, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return ErrRateLimited
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(v)
}

func (g *gitHub) List(ctx context.Context) ([]Release, error) {
	var raw []ghRelease
	if err := getJSON(ctx, g.c, g.ua, g.api+"/repos/"+g.repo+"/releases?per_page=50", &raw); err != nil {
		return nil, err
	}
	var out []Release
	for _, r := range raw {
		if r.Draft || r.Prerelease {
			continue
		}
		rel := Release{Tag: r.Tag, URL: r.HTMLURL, Assets: map[string]string{}}
		for _, a := range r.Assets {
			rel.Assets[a.Name] = a.URL
		}
		out = append(out, rel)
	}
	return out, nil
}

type index struct {
	url, ua string
	c       *http.Client
}

func (i *index) List(ctx context.Context) ([]Release, error) {
	var raw []struct {
		Tag    string            `json:"tag"`
		Assets map[string]string `json:"assets"`
	}
	if err := getJSON(ctx, i.c, i.ua, i.url, &raw); err != nil {
		return nil, err
	}
	var out []Release
	for _, r := range raw {
		out = append(out, Release{Tag: r.Tag, URL: i.url, Assets: r.Assets})
	}
	return out, nil
}

var tagRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// ParseVersion returns the numeric dotted prefix of v ("1.2.3-dev" is [1 2 3]); nil if there is none.
func ParseVersion(v string) []int {
	var out []int
	for _, p := range strings.Split(v, ".") {
		end := 0
		for end < len(p) && p[end] >= '0' && p[end] <= '9' {
			end++
		}
		if end == 0 {
			break
		}
		n, err := strconv.Atoi(p[:end])
		if err != nil {
			break
		}
		out = append(out, n)
		if end != len(p) {
			break
		}
	}
	return out
}

// CompareVersions is -1, 0 or 1; a version with no numeric prefix counts as 0.
func CompareVersions(a, b string) int {
	x, y := ParseVersion(a), ParseVersion(b)
	for i := 0; i < len(x) || i < len(y); i++ {
		var p, q int
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			if p < q {
				return -1
			}
			return 1
		}
	}
	return 0
}

// AssetName is the image asset of a tag for an architecture ("amd64" or "arm64").
func AssetName(tag, arch string) string { return "amplipi-" + tag + "-" + arch + ".oci.tar" }

// AssetNameOS is the OS slot archive of a version (no "os/" prefix) for osarch, "x86_64" or "arm64" (the OS build's names).
func AssetNameOS(version, osarch string) string {
	return "amplipi-os-" + version + "-" + osarch + "-slot.tar"
}

var osTagRe = regexp.MustCompile(`^os/(\d+\.\d+\.\d+)$`)

// OSVersion is the version of an OS release tag ("os/1.2.3" is "1.2.3"; anything else comes back unchanged).
func OSVersion(tag string) string { return strings.TrimPrefix(tag, "os/") }

// CandidatesOS is Candidates for OS releases: tags os/<semver> that carry the slot archive for osarch, SHA256SUMS and its
// signature, newest first.
func CandidatesOS(rels []Release, osarch string) (out []Release, skipped map[string]string) {
	skipped = map[string]string{}
	for _, r := range rels {
		g := osTagRe.FindStringSubmatch(r.Tag)
		switch {
		case g == nil:
			continue
		case r.Assets[AssetNameOS(g[1], osarch)] == "":
			skipped[r.Tag] = "no " + AssetNameOS(g[1], osarch)
		case r.Assets["SHA256SUMS"] == "" || r.Assets["SHA256SUMS.sig"] == "":
			skipped[r.Tag] = "no SHA256SUMS or SHA256SUMS.sig"
		default:
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return CompareVersions(OSVersion(out[i].Tag), OSVersion(out[j].Tag)) > 0 })
	return out, skipped
}

// ManifestName is the small signed manifest with min_os_version.
func ManifestName(tag string) string { return "amplipi-" + tag + "-container.json" }

// Candidates keeps the container releases for arch that have the image, SHA256SUMS and its signature, newest first.
// skipped says why each other release was left out (the caller logs a reason once).
func Candidates(rels []Release, arch string) (out []Release, skipped map[string]string) {
	skipped = map[string]string{}
	for _, r := range rels {
		switch {
		case !tagRe.MatchString(r.Tag):
			continue // OS and firmware tags are not container releases
		case r.Assets[AssetName(r.Tag, arch)] == "":
			skipped[r.Tag] = "no " + AssetName(r.Tag, arch)
		case r.Assets["SHA256SUMS"] == "" || r.Assets["SHA256SUMS.sig"] == "":
			skipped[r.Tag] = "no SHA256SUMS or SHA256SUMS.sig"
		default:
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return CompareVersions(out[i].Tag, out[j].Tag) > 0 })
	return out, skipped
}

// NextCheck is when the next check runs: 5 to 15 minutes after boot for the first, then every interval plus 0 to 6 hours.
func NextCheck(first bool, interval time.Duration, rnd func(n int64) int64) time.Duration {
	if first {
		return 5*time.Minute + time.Duration(rnd(int64(10*time.Minute)))
	}
	return interval + time.Duration(rnd(int64(6*time.Hour)))
}
