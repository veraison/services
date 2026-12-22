// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0

package coserv

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_negotiateMediaType(t *testing.T) {
	const profile = "tag:arm.com,2025:cca_platform#1.0.0"

	cbor := `application/coserv+cbor; profile="` + profile + `"`
	cose := `application/coserv+cose; profile="` + profile + `"`

	tests := []struct {
		name     string
		accept   string
		profile  string
		expected string // empty means a 406 is expected
	}{
		{"no accept", "", profile, cbor},
		{"blank accept", "  ", profile, cbor},
		{"exact type", "application/coserv+cose", profile, cose},
		{"wildcard", "*/*", profile, cbor},
		{"type wildcard", "application/*", profile, cbor},
		{"q-values", "application/coserv+cbor;q=0.4, application/coserv+cose;q=0.9", profile, cose},
		{"equal q: header order", "application/coserv+cose, application/coserv+cbor", profile, cose},
		{"q=0 excluded", "application/coserv+cbor;q=0, application/coserv+cose;q=0.1", profile, cose},
		{"only q=0", "application/coserv+cbor;q=0, application/coserv+cose;q=0", profile, ""},
		{"unsupported type", "application/json", profile, ""},
		{"accept profile matches", `application/coserv+cose; profile="` + profile + `"`, profile, cose},
		{"accept profile other", `application/coserv+cose; profile="tag:other.com,2025:p"`, profile, ""},
		{
			"falls through to later entry",
			`application/coserv+cose; profile="tag:other.com,2025:p", application/coserv+cbor;q=0.5`,
			profile, cbor,
		},
		{"escaped quote in other profile", `application/coserv+cose; profile="a\",b", */*;q=0.1`, profile, cbor},
		{"malformed entry skipped", "bogus, application/coserv+cose", profile, cose},
		{"malformed entry only", "bogus", profile, ""},
		{"bad q skipped", "application/coserv+cose;q=2", profile, ""},
		{
			// the query's profile is a query parameter, not a negotiation input
			"unknown query profile", "", "tag:unknown.com,2026:p",
			`application/coserv+cbor; profile="tag:unknown.com,2026:p"`,
		},
		{"oid profile unquoted", "application/coserv+cbor; profile=2.999.1", "2.999.1",
			"application/coserv+cbor; profile=2.999.1"},
	}

	offered := []string{"application/coserv+cbor", "application/coserv+cose"}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := negotiateMediaType(tt.accept, offered, tt.profile)
			if tt.expected == "" {
				assert.Error(t, err)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tt.expected, got)
		})
	}
}
