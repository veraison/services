// Copyright 2022-2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package session

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_TTLCache_SetGetDelOK(t *testing.T) {
	sm := TTLCache{}

	err := sm.Init(nil)
	defer sm.Close()

	assert.NoError(t, err)

	err = sm.SetSession(testUUID, testTenant, testSession, testTTL)
	assert.NoError(t, err)

	session, err := sm.GetSession(testUUID, testTenant)
	assert.NoError(t, err)
	assert.JSONEq(t, string(testSession), string(session))

	err = sm.DelSession(testUUID, testTenant)
	assert.NoError(t, err)

	expectedErr := fmt.Sprintf("session not found for (id, tenant)=(%s, %s)", testUUIDString, testTenant)

	_, err = sm.GetSession(testUUID, testTenant)
	assert.EqualError(t, err, expectedErr)
}

func Test_TTLCache_Eviction(t *testing.T) {
	sm := TTLCache{}

	err := sm.Init(nil)
	defer sm.Close()

	assert.NoError(t, err)

	err = sm.SetSession(testUUID, testTenant, testSession, testShortTTL)
	assert.NoError(t, err)

	// wait enough for eviction to kick in
	time.Sleep(2 * testShortTTL)

	expectedErr := fmt.Sprintf("session not found for (id, tenant)=(%s, %s)", testUUIDString, testTenant)

	// check that the previously Set session is gone
	_, err = sm.GetSession(testUUID, testTenant)
	assert.EqualError(t, err, expectedErr)
}

// Reading a session must not extend its lifetime.
func Test_TTLCache_GetDoesNotExtendTTL(t *testing.T) {
	ttl := 300 * time.Millisecond

	sm := TTLCache{}
	require.NoError(t, sm.Init(nil))
	defer sm.Close()

	require.NoError(t, sm.SetSession(testUUID, testTenant, testSession, ttl))

	deadline := time.Now().Add(2 * ttl)
	for time.Now().Before(deadline) {
		_, _ = sm.GetSession(testUUID, testTenant)
		time.Sleep(ttl / 10)
	}

	_, err := sm.GetSession(testUUID, testTenant)
	assert.Error(t, err, "session still present after TTL despite no re-store")
}
