# Copyright 2021-2026 Contributors to the Veraison project.
# SPDX-License-Identifier: Apache-2.0

SHELL := /bin/bash

# Pass this to sub-make
export GO111MODULE := on
export TOPDIR := $(realpath $(dir $(lastword $(MAKEFILE_LIST)))/..)

# Used to set the ServerVersion reported by  services
VERSION_FROM_GIT := $(shell $(TOPDIR)/scripts/get-veraison-version)

comma := ,
empty :=
space := $(empty) $(empty)

BUILD_TAGS_CSV = $(subst $(space),$(comma),$(strip $(BUILD_TAGS)))

recursive_wildcard = $(foreach d,$(wildcard $(addsuffix /*,$(1))),\
              $(call recursive_wildcard,$(d),$(2)) \
              $(if $(filter $(subst *,%,$(2)),$(notdir $(d))),$(d)))

