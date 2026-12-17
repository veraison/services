// Copyright 2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package endorsement

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/veraison/corim/coserv"
	"github.com/veraison/services/pkg/fault"
	"github.com/veraison/services/pkg/log"
)

type fakeCoservHandler struct {
	IHandler

	res *coserv.Coserv
	err error
}

func (o fakeCoservHandler) ExecuteCoservQuery(profile, query string) (*coserv.Coserv, error) {
	return o.res, o.err
}

type fakeSigner struct {
	ISigner
}

func (o fakeSigner) Sign(c *coserv.Coserv) ([]byte, error) {
	return []byte("signed"), nil
}

func newCoservResult(t *testing.T) (res *coserv.Coserv, encoded []byte) {
	t.Helper()

	res = emptyCoserv(t)
	encoded, err := res.ToCBOR()
	require.NoError(t, err)

	return res, encoded
}

func newCoservStore(handlers map[string]IHandler, order ...string) *Store {
	return &Store{
		config:         &StoreConfig{ActivePlugins: order, Signer: fakeSigner{}},
		logger:         log.Named("test"),
		handlersByName: handlers,
	}
}

func TestStore_ExecuteCoservQuery_empty_result_set(t *testing.T) {
	errUnexpected := errors.New("unexpected error")
	found, foundCBOR := newCoservResult(t)
	empty0, empty0CBOR := newCoservResult(t)
	empty1, _ := newCoservResult(t)

	handlers := map[string]IHandler{
		"found":       fakeCoservHandler{res: found},
		"empty0":      fakeCoservHandler{res: empty0, err: fault.ErrNotFound},
		"empty1":      fakeCoservHandler{res: empty1, err: fault.ErrNotFound},
		"not-found":   fakeCoservHandler{err: fault.ErrNotFound},
		"unsupported": fakeCoservHandler{err: fault.ErrNotSupported},
		"unexpected":  fakeCoservHandler{res: empty0, err: errUnexpected},
	}

	tests := []struct {
		title      string
		order      []string
		shouldSign bool
		expected   []byte
		expectErr  error
	}{
		{
			title:    "empty result set does not stop later stores",
			order:    []string{"empty0", "not-found", "found"},
			expected: foundCBOR,
		},
		{
			title:    "first empty result set is returned if no store has results",
			order:    []string{"not-found", "empty0", "unsupported", "empty1"},
			expected: empty0CBOR,
		},
		{
			title:      "empty result set is signed on request",
			order:      []string{"empty0"},
			shouldSign: true,
			expected:   []byte("signed"),
		},
		{
			title:     "no results at all",
			order:     []string{"not-found", "unsupported"},
			expectErr: fault.ErrNotFound,
		},
		{
			title:     "unexpected error after an empty result set",
			order:     []string{"empty0", "unexpected"},
			expectErr: errUnexpected,
		},
	}

	for _, tc := range tests {
		t.Run(tc.title, func(t *testing.T) {
			store := newCoservStore(handlers, tc.order...)

			res, err := store.ExecuteCoservQuery("", "", tc.shouldSign)

			if tc.expectErr != nil {
				assert.ErrorIs(t, err, tc.expectErr)
				assert.Nil(t, res)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.expected, res)
		})
	}
}
