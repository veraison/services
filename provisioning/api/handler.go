// Copyright 2022-2026 Contributors to the Veraison project.
// SPDX-License-Identifier: Apache-2.0
package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	corimstore "github.com/veraison/corim-store/pkg/store"
	"github.com/veraison/services/capability"
	"github.com/veraison/services/provisioning/provisioner"
	"github.com/veraison/services/vtsclient"
	"go.uber.org/zap"
)

var (
	tenantID           = "0"
	defaultCacheMaxAge = 60 * time.Second
)

type IHandler interface {
	Submit(c *gin.Context)
	SetActive(setActive bool) gin.HandlerFunc
	GetWellKnownProvisioningInfo(c *gin.Context)
}

type Handler struct {
	Provisioner provisioner.IProvisioner

	WkCacheMaxAge    time.Duration
	MaxPayloadSize   int64
	ActivateOnSubmit bool
	logger           *zap.SugaredLogger
}

func NewHandler(
	p provisioner.IProvisioner,
	logger *zap.SugaredLogger,
	wkCacheMaxAge string,
	maxPayloadSize int64,
	activateOnSubmit bool,
) IHandler {
	return &Handler{
		Provisioner:      p,
		logger:           logger,
		WkCacheMaxAge:    capability.ParseCacheMaxAge(wkCacheMaxAge, defaultCacheMaxAge, logger),
		MaxPayloadSize:   maxPayloadSize,
		ActivateOnSubmit: activateOnSubmit,
	}
}

type ProvisioningSession struct {
	Status        string  `json:"status"`
	Expiry        string  `json:"expiry"`
	FailureReason *string `json:"failure-reason,omitempty"`
}

const (
	ProvisioningSessionMediaType = "application/vnd.veraison.provisioning-session+json"
	ELMQueryMediaType            = "application/vnd.veraison.elm-v1+cbor"
)

func (o *Handler) Submit(c *gin.Context) {
	// read the accept header and make sure that it's compatible with what we
	// support
	offered := c.NegotiateFormat(ProvisioningSessionMediaType)
	if offered != ProvisioningSessionMediaType {
		ReportProblem(c,
			http.StatusNotAcceptable,
			fmt.Sprintf("the only supported output format is %s", ProvisioningSessionMediaType),
		)
		return
	}

	// read media type
	mediaType := c.Request.Header.Get("Content-Type")

	isSupported, err := o.Provisioner.IsSupportedMediaType(mediaType)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Unwrap(err) == provisioner.ErrInputParam {
			status = http.StatusBadRequest
		}

		ReportProblem(c, status, fmt.Sprintf("could not check media type with provisioner: %v", err))
		return
	}

	if !isSupported {
		supportedMediaTypes, err := o.Provisioner.SupportedMediaTypes()
		if err != nil {
			ReportProblem(c,
				http.StatusInternalServerError,
				fmt.Sprintf("could not get supported media types from provisioner: %v",
					err),
			)
			return
		}

		c.Header("Accept", strings.Join(supportedMediaTypes, ", "))
		ReportProblem(c,
			http.StatusUnsupportedMediaType,
			fmt.Sprintf("no active plugin found for %s", mediaType),
		)
		return
	}

	// read body
	payload, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, o.MaxPayloadSize))
	if err != nil {
		ReportProblem(c,
			http.StatusBadRequest,
			fmt.Sprintf("error reading body: %s", err),
		)
		return
	}

	if len(payload) == 0 {
		ReportProblem(c,
			http.StatusBadRequest,
			"empty body",
		)
		return
	}

	setActive := o.ActivateOnSubmit
	// read `activate` query parameter if it's present
	if val, ok := c.GetQuery("activate"); ok {
		parsedQuery, err := strconv.ParseBool(val)
		if err != nil {
			ReportProblem(c,
				http.StatusBadRequest,
				"query parameter `activate` must be a boolean",
			)
			return
		}

		setActive = parsedQuery
	}

	err = o.Provisioner.SubmitEndorsements(tenantID, payload, mediaType, setActive)
	if err != nil {
		o.logger.Errorw("submit endorsement failed", "error", err)

		if _, ok := errors.AsType[vtsclient.NoConnectionError](err); ok {
			ReportProblem(c,
				http.StatusInternalServerError,
				"something went wrong on our side, please try again",
			)
			return
		}

		sendFailedProvisioningSession(
			c,
			fmt.Sprintf("submit endorsement returned error: %s", err),
		)
		return
	}

	sendSuccessfulProvisioningSession(c)
}

func (o *Handler) SetActive(setActive bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		// read media type
		mediaType := c.Request.Header.Get("Content-Type")
		if mediaType != ELMQueryMediaType {
			ReportConciseProblem(
				c,
				http.StatusUnsupportedMediaType,
				fmt.Sprintf("unknown media type: %v, expected: %v", mediaType, ELMQueryMediaType),
			)
			return
		}

		// read body
		payload, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, o.MaxPayloadSize))
		if err != nil {
			ReportConciseProblem(c,
				http.StatusBadRequest,
				fmt.Sprintf("error reading body: %s", err),
			)
			return
		}

		if len(payload) == 0 {
			ReportConciseProblem(c,
				http.StatusBadRequest,
				"empty body",
			)
			return
		}

		err = o.Provisioner.SetEndorsementsState(tenantID, payload, setActive)
		if err != nil {
			action := "deactivate"
			if setActive {
				action = "activate"
			}

			o.logger.Errorw(action+" endorsement failed", "error", err)

			if _, ok := errors.AsType[vtsclient.NoConnectionError](err); ok {
				ReportProblem(c,
					http.StatusInternalServerError,
					"something went wrong on our side, please try again",
				)
				return
			}

			// corimstore.ErrNoMatch type cannot be propagated beyond the
			// VTS gRPC boundary. So, match the error strings instead.
			if strings.Contains(err.Error(), corimstore.ErrNoMatch.Error()) {
				ReportConciseProblem(c,
					http.StatusNotFound,
					"no endorsements matched the selection",
				)
				return
			}

			ReportConciseProblem(c,
				http.StatusBadRequest,
				err.Error(),
			)
			return
		}

		c.AbortWithStatus(http.StatusNoContent)
	}
}

func sendFailedProvisioningSession(c *gin.Context, failureReason string) {
	c.Header("Content-Type", ProvisioningSessionMediaType)
	c.JSON(
		http.StatusOK,
		&ProvisioningSession{
			Status:        "failed",
			Expiry:        time.Now().Format(time.RFC3339),
			FailureReason: &failureReason,
		},
	)
}

func sendSuccessfulProvisioningSession(c *gin.Context) {
	c.Header("Content-Type", ProvisioningSessionMediaType)
	c.JSON(
		http.StatusOK,
		&ProvisioningSession{
			Status: "success",
			Expiry: time.Now().Format(time.RFC3339),
		},
	)
}

func (o *Handler) getProvisioningServerVersionAndState() (string, string, error) { // nolint:gocritic
	vtsState, err := o.Provisioner.GetVTSState()
	if err != nil {
		return "", "", err
	}
	version := vtsState.ServerVersion
	state := vtsState.Status.String()
	return version, state, nil
}

func getProvisioningEndpoints() map[string]string {
	return publicApiMap
}

func (o *Handler) GetWellKnownProvisioningInfo(c *gin.Context) {
	offered := c.NegotiateFormat(capability.WellKnownMediaType)
	if offered != capability.WellKnownMediaType && offered != gin.MIMEJSON {
		ReportProblem(c,
			http.StatusNotAcceptable,
			fmt.Sprintf("the only supported output format is %s", capability.WellKnownMediaType),
		)
		return
	}

	// Get provisioning media types
	mediaTypes, err := o.Provisioner.SupportedMediaTypes()
	if err != nil {
		ReportProblem(c,
			http.StatusInternalServerError,
			err.Error(),
		)
		return
	}

	// Get provisioning server version and state
	version, state, err := o.getProvisioningServerVersionAndState()
	if err != nil {
		ReportProblem(c,
			http.StatusInternalServerError,
			err.Error(),
		)
		return
	}

	// Get provisioning server API endpoints
	endpoints := getProvisioningEndpoints()

	// Get activate-on-submit policy info
	activateOnSubmit := o.ActivateOnSubmit

	// Get final object with well known information
	obj, err := capability.NewWellKnownInfoObj(nil, mediaTypes, nil, version, state, endpoints, &activateOnSubmit)
	if err != nil {
		ReportProblem(c,
			http.StatusInternalServerError,
			err.Error(),
		)
		return
	}

	c.Header("Cache-Control", fmt.Sprintf("max-age=%d", int64(o.WkCacheMaxAge.Seconds())))
	c.Header("Expires", time.Now().Add(o.WkCacheMaxAge).UTC().Format(time.RFC1123))
	c.Header("Content-Type", capability.WellKnownMediaType)
	c.JSON(http.StatusOK, obj)
}
