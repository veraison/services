// Copyright 2022-2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package verification

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang/mock/gomock"
	"github.com/google/uuid"
	"github.com/moogar0880/problems"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/veraison/cmw"
	"github.com/veraison/services/pkg/api/common"
	"github.com/veraison/services/pkg/api/verification/session"
	"github.com/veraison/services/pkg/log"
	"github.com/veraison/services/pkg/vts"
)

const (
	sessionURIRegexp = `^session/[0-9a-fA-F]{8}-([0-9a-fA-F]{4}-){3}[0-9a-fA-F]{12}$`
	maxPayloadSize   = int64(99999)
)

var (
	testSupportedMediaTypeA = `application/eat_cwt; profile="http://arm.com/psa/2.0.0"`
	testSupportedMediaTypeB = `application/eat_cwt; profile="PSA_IOT_PROFILE_1"`
	testSupportedMediaTypeC = `application/psa-attestation-token`
	testSupportedMediaTypes = []string{
		testSupportedMediaTypeA,
		testSupportedMediaTypeB,
		testSupportedMediaTypeC,
	}
	testSupportedMediaTypesString = strings.Join(testSupportedMediaTypes, ", ")
	testUnsupportedMediaType      = "application/unknown-evidence-format+json"
	testJSONBody                  = `{ "k": "v" }`
	testSession                   = `{
	"status": "waiting",
	"nonce": "mVubqtg3Wa5GSrx3L_2B99cQU2bMQFVYUI9aTmDYi64",
	"expiry": "2099-07-13T13:50:24.520525+01:00",
	"accept": [
		"application/eat_cwt;profile=\"http://arm.com/psa/2.0.0\"",
		"application/eat_cwt;profile=\"PSA_IOT_PROFILE_1\"",
		"application/psa-attestation-token"
	]
}`
	testFailedProblem = `{
	"type": "about:blank",
	"title": "Internal Server Error",
	"status": 500,
	"detail": "error encountered while processing evidence"
}`
	testProcessingSession = `{
	"status": "processing",
	"nonce": "mVubqtg3Wa5GSrx3L_2B99cQU2bMQFVYUI9aTmDYi64",
	"expiry": "2099-07-13T13:50:24.520525+01:00",
	"accept": [
		"application/eat_cwt;profile=\"http://arm.com/psa/2.0.0\"",
		"application/eat_cwt;profile=\"PSA_IOT_PROFILE_1\"",
		"application/psa-attestation-token"
	],
	"evidence": {
		"type":"application/eat_cwt; profile=\"http://arm.com/psa/2.0.0\"",
		"value":"eyAiayI6ICJ2IiB9"
	}
}`
	testCompleteSession = `{
	"status": "complete",
	"nonce": "mVubqtg3Wa5GSrx3L_2B99cQU2bMQFVYUI9aTmDYi64",
	"expiry": "2099-07-13T13:50:24.520525+01:00",
	"accept": [
		"application/eat_cwt;profile=\"http://arm.com/psa/2.0.0\"",
		"application/eat_cwt;profile=\"PSA_IOT_PROFILE_1\"",
		"application/psa-attestation-token"
	],
	"evidence": {
		"type":"application/eat_cwt; profile=\"http://arm.com/psa/2.0.0\"",
		"value":"eyAiayI6ICJ2IiB9"
	},
	"result": "{}"
}`
	testUUIDString     = "5c5bd88b-c922-482b-ad9f-097e187b42a1"
	testUUID           = uuid.MustParse(testUUIDString)
	testResult         = `{}`
	testNewSessionURL  = "/challenge-response/v1/newSession"
	testSessionBaseURL = "/challenge-response/v1/session"
	testNonce          = []byte{0x99, 0x5b, 0x9b, 0xaa, 0xd8, 0x37, 0x59, 0xae,
		0x46, 0x4a, 0xbc, 0x77, 0x2f, 0xfd, 0x81, 0xf7,
		0xd7, 0x10, 0x53, 0x66, 0xcc, 0x40, 0x55, 0x58,
		0x50, 0x8f, 0x5a, 0x4e, 0x60, 0xd8, 0x8b, 0xae}

	testGoodServiceState = vts.State{
		Version: "3.2",
		VerificationMediaTypes: []string{
			"application/eat_cwt;profile=\"http://arm.com/psa/2.0.0\"",
			"application/eat_cwt;profile=\"PSA_IOT_PROFILE_1\"",
			"application/psa-attestation-token",
		},
		EarSigningPublicKey: testKeyJSON,
	}

	testKeyJSON = `{
		"kty": "EC",
		"alg": "ES256",
		"crv": "P-256",
		"x": "usWxHK2PmfnHKwXPS54m0kTcGJ90UiglWiGahtagnv8",
		"y": "IBOL-C3BttVivg-lSreASjpkttcsz-1rb7btKLv8EX4",
		"d": "V8kgd2ZBRuh2dgyVINBUqpPDr7BOMGcF22CQMIUHtNM"
	}`
)

func responseNonce(t *testing.T, response []byte) string {
	t.Helper()

	var body struct {
		Nonce string `json:"nonce"`
	}
	require.NoError(t, json.Unmarshal(response, &body))

	return body.Nonce
}

func TestHandler_NewChallengeResponse_UnsupportedAccept(t *testing.T) {
	h := &Handler{logger: log.Named("test")}

	expectedCode := http.StatusNotAcceptable
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Not Acceptable",
		Status: http.StatusNotAcceptable,
		Detail: fmt.Sprintf("the only supported output format is %s", ChallengeResponseSessionMediaType),
	}

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, "/challenge-response/v1/newSession", http.NoBody)
	req.Header.Set("Accept", "application/unsupported+ber")

	router := SetupRouter(gin.Default(), h)
	router.ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func testHandler_NewChallengeResponse_BadNonce(t *testing.T, queryParams url.Values, expectedErr string) {
	h := &Handler{logger: log.Named("test"), AllowClientNonce: true}

	expectedCode := http.StatusBadRequest
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Bad Request",
		Status: http.StatusBadRequest,
		Detail: expectedErr,
	}

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, "/challenge-response/v1/newSession", http.NoBody)
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.URL.RawQuery = queryParams.Encode()

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_NewChallengeResponse_AmbiguousQueryParameters(t *testing.T) {
	q := url.Values{}
	q.Add("nonce", "n")
	q.Add("nonceSize", "1")

	expectedErr := "failed handling nonce request: nonce and nonceSize are mutually exclusive"

	testHandler_NewChallengeResponse_BadNonce(t, q, expectedErr)
}

func TestHandler_NewChallengeResponse_NonceSizeTooBig(t *testing.T) {
	q := url.Values{}
	q.Add("nonceSize", "88")

	expectedErr := "failed handling nonce request: nonceSize must be in range 8..64"

	testHandler_NewChallengeResponse_BadNonce(t, q, expectedErr)
}

func TestHandler_NewChallengeResponse_NonceSizeTooSmall(t *testing.T) {
	q := url.Values{}
	q.Add("nonceSize", "6")

	expectedErr := "failed handling nonce request: nonceSize must be in range 8..64"

	testHandler_NewChallengeResponse_BadNonce(t, q, expectedErr)
}

func TestHandler_NewChallengeResponse_NonceInvalidB64(t *testing.T) {
	q := url.Values{}
	q.Add("nonce", "^^^^")

	expectedErr := "failed handling nonce request: nonce must be valid base64"

	testHandler_NewChallengeResponse_BadNonce(t, q, expectedErr)
}

func TestHandler_NewChallengeResponse_NoNonceParameters(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		SetSession(gomock.Any(), tenantID, gomock.Any(), ConfigSessionTTL).
		Return(nil)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		SupportedMediaTypes().
		Return(testSupportedMediaTypes, nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	expectedCode := http.StatusCreated
	expectedType := ChallengeResponseSessionMediaType
	expectedLocationRE := sessionURIRegexp
	expectedSessionStatus := session.StatusWaiting

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, "/challenge-response/v1/newSession", http.NoBody)
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body session.Session
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Regexp(t, expectedLocationRE, w.Result().Header.Get("Location"))
	assert.Len(t, body.Nonce, int(ConfigNonceSize))
	assert.Nil(t, body.Evidence)
	assert.Nil(t, body.Result)
	assert.Equal(t, expectedSessionStatus, body.Status)
}

func TestHandler_NewChallengeResponse_NonceParameter(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		SetSession(gomock.Any(), tenantID, gomock.Any(), ConfigSessionTTL).
		Return(nil)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		SupportedMediaTypes().
		Return(testSupportedMediaTypes, nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize, WithAllowClientNonce(true))

	expectedCode := http.StatusCreated
	expectedType := ChallengeResponseSessionMediaType
	expectedLocationRE := sessionURIRegexp
	expectedSessionStatus := session.StatusWaiting
	expectedNonce := testNonce
	expectedNonceURLSafe := base64.RawURLEncoding.EncodeToString(expectedNonce)

	qParams := url.Values{}
	qParams.Add("nonce", expectedNonceURLSafe)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, testNewSessionURL, http.NoBody)
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.URL.RawQuery = qParams.Encode()

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body session.Session
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Regexp(t, expectedLocationRE, w.Result().Header.Get("Location"))
	assert.Equal(t, expectedNonceURLSafe, responseNonce(t, w.Body.Bytes()))
	assert.Equal(t, expectedNonce, []byte(body.Nonce))
	assert.Nil(t, body.Evidence)
	assert.Nil(t, body.Result)
	assert.Equal(t, expectedSessionStatus, body.Status)
}

func TestHandler_NewChallengeResponse_NonceSizeParameter(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		SetSession(gomock.Any(), tenantID, gomock.Any(), ConfigSessionTTL).
		Return(nil)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		SupportedMediaTypes().
		Return(testSupportedMediaTypes, nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	expectedCode := http.StatusCreated
	expectedType := ChallengeResponseSessionMediaType
	expectedLocationRE := sessionURIRegexp
	expectedSessionStatus := session.StatusWaiting
	expectedNonceSize := 32

	qParams := url.Values{}
	qParams.Add("nonceSize", strconv.Itoa(expectedNonceSize))

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, testNewSessionURL, http.NoBody)
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.URL.RawQuery = qParams.Encode()

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body session.Session
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Regexp(t, expectedLocationRE, w.Result().Header.Get("Location"))
	assert.Regexp(t, `^[A-Za-z0-9_-]+$`, responseNonce(t, w.Body.Bytes()))
	assert.Len(t, body.Nonce, expectedNonceSize)
	assert.Nil(t, body.Evidence)
	assert.Nil(t, body.Result)
	assert.Equal(t, expectedSessionStatus, body.Status)
}

func TestHandler_NewChallengeResponse_SetSessionFailure(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	sessionManagerError := "session manager says: doh!"

	expectedCode := http.StatusInternalServerError
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Internal Server Error",
		Status: http.StatusInternalServerError,
		Detail: sessionManagerError,
	}

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		SetSession(gomock.Any(), tenantID, gomock.Any(), ConfigSessionTTL).
		Return(errors.New(sessionManagerError))

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		SupportedMediaTypes().
		Return(testSupportedMediaTypes, nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	qParams := url.Values{}
	qParams.Add("nonceSize", "32")

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, testNewSessionURL, http.NoBody)
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.URL.RawQuery = qParams.Encode()

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func testHandler_UnsupportedAccept(t *testing.T, method string) {
	h := &Handler{logger: log.Named("test")}

	urlStr := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusNotAcceptable
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Not Acceptable",
		Status: http.StatusNotAcceptable,
		Detail: fmt.Sprintf("the only supported output format is %s", ChallengeResponseSessionMediaType),
	}

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(method, urlStr, http.NoBody)
	req.Header.Set("Accept", "application/unsupported+ber")

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_SubmitEvidence_UnsupportedAccept(t *testing.T) {
	testHandler_UnsupportedAccept(t, http.MethodPost)
}

func TestHandler_SubmitEvidence_unsupported_evidence_format(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	verifierError := "no active plugin found for " + testUnsupportedMediaType

	urlStr := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusUnsupportedMediaType
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Unsupported Media Type",
		Status: http.StatusUnsupportedMediaType,
		Detail: verifierError,
	}

	sm := NewMockIManager(ctrl)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		SupportedMediaTypes().
		Return(testSupportedMediaTypes, nil)
	v.EXPECT().
		IsSupportedMediaType(testUnsupportedMediaType).
		Return(false, nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, urlStr, strings.NewReader(testJSONBody))
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testUnsupportedMediaType)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, testSupportedMediaTypesString, w.Result().Header.Get("Accept"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_SubmitEvidence_bad_session_id_url(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	badPath := path.Join(testSessionBaseURL, "1234")

	expectedCode := http.StatusBadRequest
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Bad Request",
		Status: http.StatusBadRequest,
		Detail: fmt.Sprintf("invalid session id (%s) in path segment: invalid UUID length: 4", badPath),
	}

	sm := NewMockIManager(ctrl)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		IsSupportedMediaType(testSupportedMediaTypeA).
		Return(true, nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, badPath, strings.NewReader(testJSONBody))
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testSupportedMediaTypeA)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_SubmitEvidence_session_not_found(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathNotFound := path.Join(testSessionBaseURL, testUUIDString)

	smErr := "session not found"

	expectedCode := http.StatusNotFound
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Not Found",
		Status: http.StatusNotFound,
		Detail: smErr,
	}

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		GetSession(testUUID, tenantID).
		Return(nil, errors.New(smErr))

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		IsSupportedMediaType(testSupportedMediaTypeA).
		Return(true, nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, pathNotFound, strings.NewReader(testJSONBody))
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testSupportedMediaTypeA)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_SubmitEvidence_no_body(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathNotFound := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusBadRequest
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Bad Request",
		Status: http.StatusBadRequest,
		Detail: "unable to read evidence from the request body",
	}

	sm := NewMockIManager(ctrl)
	v := NewMockIVerifier(ctrl)
	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, pathNotFound, http.NoBody)
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testSupportedMediaTypeA)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_SubmitEvidence_process_evidence_failed(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathOK := path.Join(testSessionBaseURL, testUUIDString)

	vmErr := "enqueueing evidence failed"

	expectedCode := http.StatusInternalServerError
	expectedType := "application/problem+json"
	expectedBody := testFailedProblem

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		GetSession(testUUID, tenantID).
		Return([]byte(testSession), nil)
	// we cannot assert on the serialised session object (=> gomock.Any()), but
	// it's not a problem because this is going to be checked anyway when
	// matching the response body
	sm.EXPECT().
		SetSession(testUUID, tenantID, gomock.Any(), ConfigSessionTTL).
		Return(nil)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		IsSupportedMediaType(testSupportedMediaTypeA).
		Return(true, nil)
	v.EXPECT().
		ProcessEvidence(tenantID, testNonce, []byte(testJSONBody), testSupportedMediaTypeA).
		Return(nil, errors.New(vmErr))

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, pathOK, strings.NewReader(testJSONBody))
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testSupportedMediaTypeA)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	body := w.Body.Bytes()

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.JSONEq(t, expectedBody, string(body))
}

func TestHandler_SubmitEvidence_process_ok_sync(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathOK := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusOK
	expectedType := ChallengeResponseSessionMediaType
	expectedBody := testCompleteSession

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		GetSession(testUUID, tenantID).
		Return([]byte(testSession), nil)
	sm.EXPECT().
		SetSession(testUUID, tenantID, gomock.Any(), ConfigSessionTTL).
		Return(nil)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		IsSupportedMediaType(testSupportedMediaTypeA).
		Return(true, nil)
	v.EXPECT().
		ProcessEvidence(tenantID, testNonce, []byte(testJSONBody), testSupportedMediaTypeA).
		Return([]byte(testResult), nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, pathOK, strings.NewReader(testJSONBody))
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testSupportedMediaTypeA)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	body := w.Body.Bytes()

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.JSONEq(t, expectedBody, string(body))
}

func TestHandler_SubmitEvidence_process_ok_async(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathOK := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusAccepted
	expectedType := ChallengeResponseSessionMediaType
	expectedBody := testProcessingSession

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		GetSession(testUUID, tenantID).
		Return([]byte(testSession), nil)
	sm.EXPECT().
		SetSession(testUUID, tenantID, gomock.Any(), ConfigSessionTTL).
		Return(nil)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		IsSupportedMediaType(testSupportedMediaTypeA).
		Return(true, nil)
	v.EXPECT().
		ProcessEvidence(tenantID, testNonce, []byte(testJSONBody), testSupportedMediaTypeA).
		Return(nil, nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, pathOK, strings.NewReader(testJSONBody))
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testSupportedMediaTypeA)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	body := w.Body.Bytes()

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.JSONEq(t, expectedBody, string(body))
}

func TestHandler_GetSession_UnsupportedAccept(t *testing.T) {
	testHandler_UnsupportedAccept(t, http.MethodGet)
}

func TestHandler_GetSession_bad_session_id_url(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	badPath := path.Join(testSessionBaseURL, "1234")

	expectedCode := http.StatusBadRequest
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Bad Request",
		Status: http.StatusBadRequest,
		Detail: fmt.Sprintf("invalid session id (%s) in path segment: invalid UUID length: 4", badPath),
	}

	sm := NewMockIManager(ctrl)
	v := NewMockIVerifier(ctrl)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodGet, badPath, http.NoBody)
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testSupportedMediaTypeA)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_GetSession_session_not_found(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathNotFound := path.Join(testSessionBaseURL, testUUIDString)

	smErr := "session not found"

	expectedCode := http.StatusNotFound
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Not Found",
		Status: http.StatusNotFound,
		Detail: smErr,
	}

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		GetSession(testUUID, tenantID).
		Return(nil, errors.New(smErr))

	v := NewMockIVerifier(ctrl)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodGet, pathNotFound, http.NoBody)
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testSupportedMediaTypeA)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_GetSession_ok(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathOK := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusOK
	expectedType := ChallengeResponseSessionMediaType
	expectedBody := testCompleteSession

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		GetSession(testUUID, tenantID).
		Return([]byte(testCompleteSession), nil)

	v := NewMockIVerifier(ctrl)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodGet, pathOK, http.NoBody)
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testSupportedMediaTypeA)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	body := w.Body.Bytes()

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.JSONEq(t, expectedBody, string(body))
}

func TestHandler_DelSession_ok(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathOK := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusNoContent

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		DelSession(testUUID, tenantID).
		Return(nil)

	v := NewMockIVerifier(ctrl)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodDelete, pathOK, http.NoBody)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	assert.Equal(t, expectedCode, w.Code)
}

func TestHandler_DelSession_bad_session_id(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	badPath := path.Join(testSessionBaseURL, "1234")

	expectedCode := http.StatusBadRequest
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Bad Request",
		Status: http.StatusBadRequest,
		Detail: fmt.Sprintf("invalid session id (%s) in path segment: invalid UUID length: 4", badPath),
	}

	sm := NewMockIManager(ctrl)
	v := NewMockIVerifier(ctrl)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodDelete, badPath, http.NoBody)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_DelSession_session_id_does_not_exist(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathOK := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusInternalServerError
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Internal Server Error",
		Status: http.StatusInternalServerError,
		Detail: fmt.Sprintf("session id (%s) does not exist", testUUIDString),
	}

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		DelSession(testUUID, tenantID).
		Return(errors.New(`session id (` + testUUIDString + `) does not exist`))

	v := NewMockIVerifier(ctrl)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodDelete, pathOK, http.NoBody)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_GetWellKnownVerificationInfo_ok(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	sm := NewMockIManager(ctrl)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		ServerState().
		Return(&testGoodServiceState, nil)

	expectedCode := http.StatusOK
	expectedType := common.WellKnownMediaType
	expectedBody := common.WellKnownInfo{
		MediaTypes:   testGoodServiceState.VerificationMediaTypes,
		Version:      testGoodServiceState.Version,
		ApiEndpoints: publicApiMap,
	}

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodGet, "/.well-known/veraison/verification", http.NoBody)
	req.Header.Add("Accept", expectedType)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body common.WellKnownInfo
	bytesBody := w.Body.Bytes()
	_ = json.Unmarshal(bytesBody, &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_GetWellKnownVerificationInfo_GetPublicKey_failure(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	sm := NewMockIManager(ctrl)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		ServerState().
		Return(nil, errors.New("blah"))

	expectedCode := http.StatusInternalServerError
	expectedType := "application/problem+json"
	expectedErrorTitle := "Internal Server Error"

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodGet, "/.well-known/veraison/verification", http.NoBody)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedErrorTitle, body.Title)
}

func TestHandler_GetWellKnownVerificationInfo_Get_SupportedMediaTypes_fail(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	sm := NewMockIManager(ctrl)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		ServerState().
		Return(nil, errors.New("blah"))

	expectedCode := http.StatusInternalServerError
	expectedType := "application/problem+json"
	expectedErrorTitle := "Internal Server Error"

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodGet, "/.well-known/veraison/verification", http.NoBody)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedErrorTitle, body.Title)
}

func TestHandler_GetWellKnownVerificationInfo_GetVTSState_fail(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	sm := NewMockIManager(ctrl)
	supportedMediaTypes := []string{"application/type-1", "application/type-2"}

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		ServerState().
		Return(&vts.State{
			VerificationMediaTypes: supportedMediaTypes,
		}, nil)

	expectedCode := http.StatusInternalServerError
	expectedType := "application/problem+json"
	expectedErrorTitle := "Internal Server Error"

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodGet, "/.well-known/veraison/verification", http.NoBody)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedErrorTitle, body.Title)
}

func TestHandler_GetWellKnownVerificationInfo_UnsupportedAccept(t *testing.T) {
	h := &Handler{logger: log.Named("test")}

	expectedCode := http.StatusNotAcceptable
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Not Acceptable",
		Status: http.StatusNotAcceptable,
		Detail: fmt.Sprintf("the only supported output format is %s", common.WellKnownMediaType),
	}

	w := httptest.NewRecorder()
	g, _ := gin.CreateTestContext(w)

	g.Request, _ = http.NewRequest(http.MethodGet, "/.well-known/veraison/verification", http.NoBody)
	g.Request.Header.Add("Accept", "application/unsupported+ber")

	SetupRouter(gin.Default(), h).ServeHTTP(w, g.Request)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func goodCMW(t *testing.T) []byte {
	w, err := cmw.NewMonad(testSupportedMediaTypeA, []byte(testJSONBody))
	require.NoError(t, err)
	b, err := w.MarshalJSON()
	require.NoError(t, err)
	return b
}

func TestHandler_SubmitEvidence_good_CMW(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathOK := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusOK
	expectedType := ChallengeResponseSessionMediaType

	testCMW := goodCMW(t)

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		GetSession(testUUID, tenantID).
		Return([]byte(testSession), nil)
	sm.EXPECT().
		SetSession(testUUID, tenantID, gomock.Any(), ConfigSessionTTL).
		Return(nil)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		IsSupportedMediaType(testSupportedMediaTypeA).
		Return(true, nil)
	v.EXPECT().
		ProcessEvidence(tenantID, testNonce, []byte(testJSONBody), testSupportedMediaTypeA).
		Return([]byte(testResult), nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, pathOK, bytes.NewReader(testCMW))
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", "application/vnd.veraison.cmw")

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	_ = w.Body.Bytes()

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
}

func TestHandler_SubmitEvidence_bad_CMW(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	badCMW := []byte(`["missing value"]`)

	verifierError := "could not unwrap the CMW: wrong number of entries (1) in the CMW record"

	urlStr := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusBadRequest
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Bad Request",
		Status: http.StatusBadRequest,
		Detail: verifierError,
	}

	sm := NewMockIManager(ctrl)

	v := NewMockIVerifier(ctrl)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, urlStr, bytes.NewReader(badCMW))
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", "application/vnd.veraison.cmw")

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func TestHandler_SubmitEvidence_payload_too_large(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	testCMW := goodCMW(t)

	verifierError := "payload too large"

	urlStr := path.Join(testSessionBaseURL, testUUIDString)

	expectedCode := http.StatusBadRequest
	expectedType := "application/problem+json"
	expectedBody := problems.DefaultProblem{
		Type:   "about:blank",
		Title:  "Bad Request",
		Status: http.StatusBadRequest,
		Detail: verifierError,
	}

	sm := NewMockIManager(ctrl)

	v := NewMockIVerifier(ctrl)

	h := NewHandler(sm, v, time.Hour, 1)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, urlStr, bytes.NewReader(testCMW))
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", "application/vnd.veraison.cmw")

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	_ = json.Unmarshal(w.Body.Bytes(), &body)

	assert.Equal(t, expectedCode, w.Code)
	assert.Equal(t, expectedType, w.Result().Header.Get("Content-Type"))
	assert.Equal(t, expectedBody, body)
}

func expiredSession(t *testing.T) []byte {
	t.Helper()

	sess := session.Session{
		Status: session.StatusWaiting,
		Nonce:  testNonce,
		Expiry: time.Now().Add(-time.Second),
		Accept: testSupportedMediaTypes,
	}

	b, err := json.Marshal(&sess)
	require.NoError(t, err)

	return b
}

func TestHandler_SubmitEvidence_session_expired(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	pathOK := path.Join(testSessionBaseURL, testUUIDString)

	sm := NewMockIManager(ctrl)
	sm.EXPECT().
		GetSession(testUUID, tenantID).
		Return(expiredSession(t), nil)

	v := NewMockIVerifier(ctrl)
	v.EXPECT().
		IsSupportedMediaType(testSupportedMediaTypeA).
		Return(true, nil)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, pathOK, strings.NewReader(testJSONBody))
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.Header.Set("Content-Type", testSupportedMediaTypeA)

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))

	assert.Equal(t, http.StatusGone, w.Code)
	assert.Equal(t, "application/problem+json", w.Result().Header.Get("Content-Type"))
	assert.Equal(t, "session has expired", body.Detail)
}

// Regression test for GHSA-5v3v-8p4g-vg5x: keeping a session alive in the
// session store (by submitting garbage, or by reading it) must not extend the
// lifetime of its nonce.
func TestHandler_SubmitEvidence_nonce_not_kept_alive(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	origTTL := ConfigSessionTTL
	ConfigSessionTTL = 400 * time.Millisecond
	defer func() { ConfigSessionTTL = origTTL }()

	sm := &session.TTLCache{}
	require.NoError(t, sm.Init(viper.New()))
	defer sm.Close()

	v := NewMockIVerifier(ctrl)
	v.EXPECT().IsSupportedMediaType(testSupportedMediaTypeA).Return(true, nil).AnyTimes()
	v.EXPECT().SupportedMediaTypes().Return(testSupportedMediaTypes, nil).AnyTimes()
	// The "good" evidence is accepted once, while the session is still valid.
	// Keep-alive attempts return an error from the verifier (which, before the
	// fix, refreshed the TTL).
	calls := 0
	v.EXPECT().
		ProcessEvidence(tenantID, gomock.Any(), gomock.Any(), testSupportedMediaTypeA).
		DoAndReturn(func(string, []byte, []byte, string) ([]byte, error) {
			calls++
			return []byte(testResult), nil
		}).
		AnyTimes()

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)
	r := SetupRouter(gin.Default(), h)

	do := func(method, url string, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Accept", ChallengeResponseSessionMediaType)
		req.Header.Set("Content-Type", testSupportedMediaTypeA)
		r.ServeHTTP(w, req)
		return w
	}

	w := do(http.MethodPost, testNewSessionURL, "")
	require.Equal(t, http.StatusCreated, w.Code)
	sessionURL := path.Join("/challenge-response/v1", w.Header().Get("Location"))

	// keep the session alive for 4*TTL, alternating reads and submissions
	deadline := time.Now().Add(4 * ConfigSessionTTL)
	for i := 0; time.Now().Before(deadline); i++ {
		if i%2 == 0 {
			do(http.MethodGet, sessionURL, "")
		} else {
			do(http.MethodPost, sessionURL, testJSONBody)
		}
		time.Sleep(ConfigSessionTTL / 4)
	}

	callsBeforeReplay := calls

	// replay of previously captured evidence must be refused, whether the
	// session has been evicted (404) or is still stored but expired (410)
	w = do(http.MethodPost, sessionURL, testJSONBody)
	assert.Contains(t, []int{http.StatusGone, http.StatusNotFound}, w.Code)
	assert.Equal(t, callsBeforeReplay, calls, "verifier invoked after nonce expiry")
}

// Regression test for GHSA-5v3v-8p4g-vg5x: unless explicitly enabled, a caller
// must not be able to choose the session nonce, as that would let it open a
// fresh session around evidence captured earlier.
func TestHandler_NewChallengeResponse_ClientNonceNotAllowedByDefault(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	// no session is created so SetSession / SupportedMediaTypes calls are not expected
	sm := NewMockIManager(ctrl)
	v := NewMockIVerifier(ctrl)

	h := NewHandler(sm, v, time.Hour, maxPayloadSize)

	qParams := url.Values{}
	qParams.Add("nonce", base64.RawURLEncoding.EncodeToString(testNonce))

	w := httptest.NewRecorder()

	req, _ := http.NewRequest(http.MethodPost, testNewSessionURL, http.NoBody)
	req.Header.Set("Accept", ChallengeResponseSessionMediaType)
	req.URL.RawQuery = qParams.Encode()

	SetupRouter(gin.Default(), h).ServeHTTP(w, req)

	var body problems.DefaultProblem
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))

	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Equal(t, "application/problem+json", w.Result().Header.Get("Content-Type"))
	assert.Contains(t, body.Detail, "client-supplied nonces are not allowed")
}
