package main

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Version channels.
const (
	ChannelStable = "stable" // newest tested release, stays on its major version
	ChannelLatest = "latest" // daily development build of the main branch (Docker only)
)

// Docker images of the channels.
const (
	stableImage  = "owncloud/ocis"
	rollingImage = "owncloud/ocis-rolling" // built daily from master
)

const ocisReleasesAPI = "https://api.github.com/repos/owncloud/ocis/releases?per_page=100&page="

// releasePages limits how far back the release list is read; older majors
// keep getting patch releases, so one page is not enough.
const releasePages = 5

// release is one oCIS release on GitHub.
type release struct {
	Version    string
	Prerelease bool
}

// fetchReleases is replaced in tests.
var fetchReleases = func(ctx context.Context) ([]release, error) {
	var out []release
	for page := 1; page <= releasePages; page++ {
		rs, n, err := fetchReleasePage(ctx, page)
		if err != nil {
			return nil, err
		}
		out = append(out, rs...)
		if n < 100 {
			break
		}
	}
	return out, nil
}

// fetchReleasePage reads one page of releases; n counts all entries on it.
func fetchReleasePage(ctx context.Context, page int) (out []release, n int, err error) {
	resp, err := httpGet(ctx, ocisReleasesAPI+strconv.Itoa(page))
	if err != nil {
		return nil, 0, fmt.Errorf("looking up oCIS versions: %w", err)
	}
	defer resp.Body.Close()
	var raw []struct {
		Tag        string `json:"tag_name"`
		Prerelease bool   `json:"prerelease"`
		Draft      bool   `json:"draft"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return nil, 0, fmt.Errorf("looking up oCIS versions: unexpected answer from GitHub")
	}
	for _, r := range raw {
		if r.Draft {
			continue
		}
		v := strings.TrimPrefix(r.Tag, "v")
		if _, ok := parseVersion(v); ok {
			out = append(out, release{v, r.Prerelease})
		}
	}
	return out, len(raw), nil
}

type semver struct {
	major, minor, patch int
	pre                 string // "" for a final release, e.g. "rc.3"
}

var preRe = regexp.MustCompile(`^[0-9A-Za-z]+(\.[0-9A-Za-z-]+)*$`)

func parseVersion(v string) (semver, bool) {
	v, _, _ = strings.Cut(v, "+") // build metadata, e.g. 9.0.0+be71fb46 from a development build
	core, pre, hasPre := strings.Cut(strings.TrimPrefix(v, "v"), "-")
	if hasPre && !preRe.MatchString(pre) {
		return semver{}, false // the version ends up in a download URL
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return semver{}, false
	}
	var n [3]int
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil {
			return semver{}, false
		}
		n[i] = x
	}
	return semver{n[0], n[1], n[2], pre}, true
}

// less orders versions; a release candidate comes before its final release.
func (a semver) less(b semver) bool {
	if a.major != b.major {
		return a.major < b.major
	}
	if a.minor != b.minor {
		return a.minor < b.minor
	}
	if a.patch != b.patch {
		return a.patch < b.patch
	}
	switch {
	case a.pre == b.pre:
		return false
	case a.pre == "":
		return false
	case b.pre == "":
		return true
	}
	return comparePre(a.pre, b.pre) < 0
}

// comparePre compares "rc.2" and "rc.10" numerically where possible.
func comparePre(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		ai, aerr := strconv.Atoi(as[i])
		bi, berr := strconv.Atoi(bs[i])
		switch {
		case aerr == nil && berr == nil && ai != bi:
			if ai < bi {
				return -1
			}
			return 1
		case (aerr != nil || berr != nil) && as[i] != bs[i]:
			return strings.Compare(as[i], bs[i])
		}
	}
	return len(as) - len(bs)
}

// pickVersion chooses the stable oCIS version. installed is the version
// running now ("" for a new installation): stable stays on its major version
// and never goes back to an older version.
func pickVersion(releases []release, channel, installed string) (string, error) {
	cur, hasCur := parseVersion(installed)
	var best string
	var bestV semver
	consider := func(r release) {
		v, _ := parseVersion(r.Version)
		if best == "" || bestV.less(v) {
			best, bestV = r.Version, v
		}
	}
	switch channel {
	case ChannelStable:
		major := -1
		if hasCur && cur.pre == "" {
			major = cur.major
		}
		if hasCur && cur.pre != "" {
			// a release candidate moves to its final release, but not past
			// its major version when that major has stable releases
			for _, r := range releases {
				if v, _ := parseVersion(r.Version); !r.Prerelease && v.major == cur.major {
					major = cur.major
				}
			}
		}
		if major < 0 { // new installation: the major of the newest stable release
			for _, r := range releases {
				if !r.Prerelease {
					consider(r)
				}
			}
			if best == "" {
				return "", fmt.Errorf("no stable oCIS release found")
			}
			major, best = bestV.major, ""
		}
		for _, r := range releases {
			if v, _ := parseVersion(r.Version); !r.Prerelease && v.major == major {
				consider(r)
			}
		}
	default:
		return "", fmt.Errorf("unknown version channel %q", channel)
	}
	if best == "" && hasCur {
		// e.g. a development build of 9.0 while the newest stable release is 8.x
		newest := ""
		var newestV semver
		for _, r := range releases {
			if v, _ := parseVersion(r.Version); !r.Prerelease && (newest == "" || newestV.less(v)) {
				newest, newestV = r.Version, v
			}
		}
		if newest != "" && cur.less(newestV) {
			return "", fmt.Errorf("no stable release of oCIS %d.x found (this installation runs %s, the newest release is %s) - run 'ocis-installer update' again later, or move to %s by hand after reading its release notes", cur.major, installed, newest, newest)
		}
		return "", fmt.Errorf("this installation runs oCIS %s, which is newer than the newest stable release %s. oCIS cannot go back to an older version - keep 'latest' until a stable release of version %d.%d is out", installed, newest, cur.major, cur.minor)
	}
	if best == "" {
		return "", fmt.Errorf("no oCIS release found for %q", channel)
	}
	if hasCur && bestV.less(cur) {
		if channel == ChannelStable {
			return "", fmt.Errorf("this installation runs oCIS %s, which is newer than the newest stable release %s. oCIS cannot go back to an older version - keep 'latest' until a stable release of version %d.%d is out", installed, best, cur.major, cur.minor)
		}
		return installed, nil
	}
	return best, nil
}

// newerMajor returns the newest stable version with a higher major than
// installed, to tell users of the stable channel about it.
func newerMajor(releases []release, installed string) string {
	cur, ok := parseVersion(installed)
	if !ok {
		return ""
	}
	var best string
	var bestV semver
	for _, r := range releases {
		v, _ := parseVersion(r.Version)
		if !r.Prerelease && v.major > cur.major && (best == "" || bestV.less(v)) {
			best, bestV = r.Version, v
		}
	}
	return best
}
