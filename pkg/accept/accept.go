// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0

// Package accept parses HTTP Accept headers (RFC 9110, section 12.5.1) and
// selects a media type from them.
//
// The standard library has no Accept parser, and splitting the header on ","
// is not enough: parameter values may be quoted strings, which can contain
// commas and escaped quotes. This matters for profile-carrying media types,
// e.g. application/eat+cwt; eat_profile="tag:example.com,2026:profile" (RFC
// 9782, section 3), where the profile is an absolute URI (sent as a quoted
// string) or an OID (sent as a bare token).
package accept

import (
	"fmt"
	"mime"
	"sort"
	"strconv"
	"strings"
)

// MediaRange is one entry of an Accept header.
type MediaRange struct {
	// Type is the lower-cased "type/subtype", which may contain wildcards
	// (e.g. "*/*", "application/*").
	Type string
	// Params holds the media type parameters, with the "q" parameter removed.
	// Names are lower-cased.
	Params map[string]string
	// Q is the quality value in the range [0, 1]; 1 if not given.
	Q float64
}

// Parse splits an Accept header into its media ranges, in header order. An
// empty header yields no ranges.
//
// Entries that cannot be parsed are skipped. Accept is advisory, so an entry
// the server cannot understand is no different from one it cannot satisfy.
func Parse(header string) []MediaRange {
	var ranges []MediaRange

	for _, item := range SplitList(header) {
		item = strings.TrimSpace(item)
		if item == "" {
			// empty list elements are allowed, see RFC 9110, section 5.6.1.2
			continue
		}

		r, err := parseRange(item)
		if err != nil {
			continue
		}

		ranges = append(ranges, r)
	}

	return ranges
}

func parseRange(s string) (MediaRange, error) {
	t, params, err := mime.ParseMediaType(s)
	if err != nil {
		return MediaRange{}, fmt.Errorf("bad media range %q: %w", s, err)
	}

	r := MediaRange{Type: t, Params: params, Q: 1}

	if qs, ok := params["q"]; ok {
		q, err := strconv.ParseFloat(qs, 64)
		if err != nil || q < 0 || q > 1 {
			return MediaRange{}, fmt.Errorf("bad q-value %q in %q", qs, s)
		}

		r.Q = q

		delete(r.Params, "q")
	}

	return r, nil
}

// SplitList splits a comma-separated HTTP header value into its elements.
// Commas inside a quoted string do not separate elements, and a backslash
// inside a quoted string escapes the next character (RFC 9110, section 5.6.4),
// so \" does not end the string.
func SplitList(h string) []string {
	var out []string

	start := 0
	inQuote := false

	for i := 0; i < len(h); i++ {
		switch h[i] {
		case '\\':
			if inQuote {
				i++ // skip the escaped character
			}
		case '"':
			inQuote = !inQuote
		case ',':
			if !inQuote {
				out = append(out, h[start:i])
				start = i + 1
			}
		}
	}

	return append(out, h[start:])
}

// Matches reports whether the range covers the given concrete "type/subtype".
func (o MediaRange) Matches(mediaType string) bool {
	switch {
	case o.Type == "*/*", o.Type == mediaType:
		return true
	case strings.HasSuffix(o.Type, "/*"):
		return strings.HasPrefix(mediaType, strings.TrimSuffix(o.Type, "*"))
	}

	return false
}

// SortByQuality orders the ranges by decreasing q-value. Ranges with equal
// q-values keep their header order: RFC 9110 leaves the choice between them to
// the server, and honouring the client's ordering is the least surprising.
func SortByQuality(ranges []MediaRange) {
	sort.SliceStable(ranges, func(i, j int) bool { return ranges[i].Q > ranges[j].Q })
}
