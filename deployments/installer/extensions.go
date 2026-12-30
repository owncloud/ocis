package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"time"
)

// Whether a stable release supports installing web extensions from the App
// Store. The release's source is checked, so nothing has to change here once
// a stable release has them.
const (
	SupportYes     = "yes"
	SupportNo      = "no"
	SupportUnknown = "unknown" // offline, GitHub not reachable, ...
	SupportSkip    = ""        // nothing to tell
)

const (
	extensionsEnvKey = "WEB_EXTENSIONS_INSTALL_ENABLED"
	// the file of a release that defines extensionsEnvKey
	extensionsSourceURL = "https://raw.githubusercontent.com/owncloud/ocis/v%s/services/web/pkg/config/config.go"
	extensionsCheckTime = 15 * time.Second
)

// fetchExtensionsSource is replaced in tests.
var fetchExtensionsSource = func(ctx context.Context, version string) ([]byte, error) {
	resp, err := httpGet(ctx, fmt.Sprintf(extensionsSourceURL, version))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

// installState is what the extensions check needs to know about the
// installation as it was before this run. It is a copy, so the check can run
// while Apply changes the installation.
type installState struct {
	existing  bool
	channel   string // channel of the existing installation
	installed string // oCIS version running now, "" if none
}

func (inst *Installation) state() installState {
	return installState{existing: inst.Existing, channel: inst.Settings.Channel, installed: installedVersion(inst.Env)}
}

// stableExtensionsSupport reports whether the stable version this
// installation will run supports App Store extensions, and which version
// that is. Like resolveVersion it keeps the exact version of an existing
// stable installation and leaves custom images alone. SupportSkip means there
// is nothing to tell: a custom image, no stable version to move to, or the
// user cancelled.
func (inst *Installation) stableExtensionsSupport(ctx context.Context, st installState, s *Settings) (support, version string) {
	if s.Runtime == RuntimeDocker && s.OcisImage != stableImage && s.OcisImage != rollingImage {
		return SupportSkip, ""
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, extensionsCheckTime)
	defer cancel()
	failed := func(version string) (string, string) {
		if parent.Err() != nil {
			return SupportSkip, ""
		}
		return SupportUnknown, version
	}
	current := s.OcisTag
	if s.Runtime == RuntimeBinary {
		current = s.OcisVersion
	}
	if _, exact := parseVersion(current); exact && st.existing && st.channel == ChannelStable {
		version = current // apply keeps it until 'update'
	} else {
		releases, err := inst.stableReleases(ctx)
		if err != nil {
			return failed("")
		}
		if version, err = pickVersion(releases, ChannelStable, st.installed); err != nil {
			return SupportSkip, "" // e.g. a development build runs, apply explains it
		}
	}
	src, err := fetchExtensionsSource(ctx, version)
	if err != nil {
		return failed(version)
	}
	if bytes.Contains(src, []byte(extensionsEnvKey)) {
		return SupportYes, version
	}
	return SupportNo, version
}

// extensionsNote explains what App Store extensions do with the stable
// version; "" if there is nothing to say. latest tells how to get the
// 'latest' version where it is an option, "" without Docker.
func extensionsNote(support, version, latest string) string {
	switch support {
	case SupportNo:
		return fmt.Sprintf("Note: stable oCIS %s does not include App Store extensions. The setting is saved and takes effect once oCIS runs a version that has them. 'update' stays on the same major version, see \"oCIS versions\" in the README.%s", version, latest)
	case SupportUnknown:
		return "Note: could not check whether stable oCIS includes App Store extensions." + latest
	}
	return ""
}

// extensionsCheckMsg is shown while the check runs; it can take a while offline.
const extensionsCheckMsg = "Checking whether stable oCIS includes App Store extensions..."
