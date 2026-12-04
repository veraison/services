# Copyright 2026 Contributors to the Veraison project.
# SPDX-License-Identifier: Apache-2.0

TOPDIR ?= $(CURDIR)

LINT_TAGS_FLAG = $(if $(BUILD_TAGS_CSV), --build-tags=$(BUILD_TAGS_CSV))
GOLINT_ARGS = run $(LINT_TAGS_FLAG)
GOMODS = $(TOPDIR)/pkg/... $(TOPDIR)/cmd/... $(TOPDIR)/plugins/...

include $(TOPDIR)/mk/lint.mk

lint-hook-pre: $(MOCKGEN)
	go generate $(TOPDIR)/pkg/... $(TOPDIR)/plugins/...


