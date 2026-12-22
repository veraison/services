// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0

package accept

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitList(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		expected []string
	}{
		{"empty", "", []string{""}},
		{"plain", "a, b,c", []string{"a", " b", "c"}},
		{"comma in quotes", `a; p="x,y", b`, []string{`a; p="x,y"`, ` b`}},
		{"escaped quote", `a; p="x\",y", b`, []string{`a; p="x\",y"`, ` b`}},
		{"escaped backslash", `a; p="x\\", b`, []string{`a; p="x\\"`, ` b`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, SplitList(tt.in))
		})
	}
}

func TestParse(t *testing.T) {
	ranges := Parse(`application/a; profile="tag:x.com,2026:p#1"; q=0.5, application/b;profile=2.999.1, */*;q=0`)
	require.Len(t, ranges, 3)

	assert.Equal(t, "application/a", ranges[0].Type)
	assert.Equal(t, "tag:x.com,2026:p#1", ranges[0].Params["profile"])
	assert.InDelta(t, 0.5, ranges[0].Q, 0)
	assert.NotContains(t, ranges[0].Params, "q")

	assert.Equal(t, "2.999.1", ranges[1].Params["profile"])
	assert.InDelta(t, 1.0, ranges[1].Q, 0)

	assert.InDelta(t, 0.0, ranges[2].Q, 0)
}

func TestParse_empty(t *testing.T) {
	assert.Empty(t, Parse(""))
	assert.Empty(t, Parse(" , ,"))
}

func TestParse_skips_bad_entries(t *testing.T) {
	for _, in := range []string{"not a media type", "a/b; q=abc", "a/b; q=-1", "a/b; q=1.5"} {
		t.Run(in, func(t *testing.T) {
			assert.Empty(t, Parse(in))

			// the bad entry is dropped, the good one is kept
			ranges := Parse(in + ", c/d")
			require.Len(t, ranges, 1)
			assert.Equal(t, "c/d", ranges[0].Type)
		})
	}
}

func TestMediaRange_Matches(t *testing.T) {
	assert.True(t, MediaRange{Type: "*/*"}.Matches("application/x"))
	assert.True(t, MediaRange{Type: "application/*"}.Matches("application/x"))
	assert.False(t, MediaRange{Type: "text/*"}.Matches("application/x"))
	assert.True(t, MediaRange{Type: "application/x"}.Matches("application/x"))
	assert.False(t, MediaRange{Type: "application/y"}.Matches("application/x"))
}

func TestSortByQuality_stable(t *testing.T) {
	ranges := Parse("a/a;q=0.5, b/b, c/c;q=0.5, d/d")
	SortByQuality(ranges)

	got := make([]string, 0, len(ranges))
	for _, r := range ranges {
		got = append(got, r.Type)
	}

	assert.Equal(t, []string{"b/b", "d/d", "a/a", "c/c"}, got)
}
