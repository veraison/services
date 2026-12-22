// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0

package coserv

import (
	"fmt"
	"mime"
	"strings"

	"github.com/veraison/services/pkg/accept"
)

// negotiateMediaType selects the media type of the response (proactive content
// negotiation, RFC 9110, section 12.1) and returns it with the query's
// profile attached as the "profile" parameter. offered is the list of base
// media types the service can produce, in order of preference.
//
// The profile in the query is a query parameter, like the environment: a
// profile the service knows nothing about is not an error here, and results in
// an empty result set. The profile only takes part in negotiation if the
// client names one in the Accept header, in which case it must be the same as
// the profile in the query, since that is the only profile the response can
// carry.
//
// An error means that no acceptable representation exists, and must be
// reported as 406 Not Acceptable.
func negotiateMediaType(acceptHeader string, offered []string, queryProfile string) (string, error) {
	if strings.TrimSpace(acceptHeader) == "" {
		// RFC 9110, section 12.5.1: no Accept header means any media type
		// is acceptable.
		return coservMediaType(offered[0], queryProfile)
	}

	// Entries that cannot be parsed are skipped
	ranges := accept.Parse(acceptHeader)

	// Highest q-value first. Between equal q-values the spec does not say
	// which one to choose, so the order in the header is used.
	accept.SortByQuality(ranges)

	for _, r := range ranges {
		// q=0 means "not acceptable" (RFC 9110, section 12.4.2). Malformed
		// and out-of-range q-values are already rejected by the parser.
		if r.Q == 0 {
			continue
		}

		if p, ok := r.Params["profile"]; ok && p != queryProfile {
			continue
		}

		for _, mt := range offered {
			if r.Matches(mt) {
				return coservMediaType(mt, queryProfile)
			}
		}
	}

	return "", fmt.Errorf("no acceptable representation for profile %q; supported media types: %s",
		queryProfile, strings.Join(offered, ", "))
}

// coservMediaType formats a media type carrying the given CoSERV profile,
// quoting and escaping the value as required by RFC 9110.
func coservMediaType(mediaType, profile string) (string, error) {
	mt := mime.FormatMediaType(mediaType, map[string]string{"profile": profile})
	if mt == "" {
		return "", fmt.Errorf("cannot format media type %q with profile %q", mediaType, profile)
	}

	return mt, nil
}
