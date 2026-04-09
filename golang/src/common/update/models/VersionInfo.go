/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package models

import (
	"errors"
	"fmt"
)

type VersionUpdateType string

const (
	VersionUpdateTypeMajor VersionUpdateType = "major"
	VersionUpdateTypeMinor VersionUpdateType = "minor"
	VersionUpdateTypePatch VersionUpdateType = "patch"
	VersionUpdateTypeNone  VersionUpdateType = "none"
)

type VersionInfoJSON struct {
	Current         string  `json:"current"`
	Latest          string  `json:"latest"`
	MinimumRequired *string `json:"minimumRequired,omitempty"`
	ReleaseNotes    *string `json:"releaseNotes,omitempty"`
}

type VersionInfo struct {
	Current         string  `json:"current"`
	Latest          string  `json:"latest"`
	MinimumRequired *string `json:"minimumRequired,omitempty"`
	ReleaseNotes    *string `json:"releaseNotes,omitempty"`
}

type versionInfoField string

const (
	versionInfoFieldCurrent         versionInfoField = "current"
	versionInfoFieldLatest          versionInfoField = "latest"
	versionInfoFieldMinimumRequired versionInfoField = "minimum required"
	versionInfoSemverTODOMessage                     = "TODO(refactor-go): wire semver runtime for src/common/update/models/VersionInfo.ts"
	versionGapUpToDate                               = "Up to date"
)

type versionInfoSemverRuntime interface {
	Valid(version string) *string
	GT(a string, b string) bool
	LT(a string, b string) bool
	GTE(a string, b string) bool
	Compare(a string, b string) int
	Diff(a string, b string) *string
}

// TODO(refactor-go): Wire this runtime from the concrete Go mirror of the
// semver dependency used by src/common/update/models/VersionInfo.ts.
// This file intentionally preserves direct semver calls and does not provide a
// local fallback implementation.
var versionInfoSemver versionInfoSemverRuntime

func newVersionInfo(data VersionInfoJSON) *VersionInfo {
	return &VersionInfo{
		Current:         data.Current,
		Latest:          data.Latest,
		MinimumRequired: cloneOptionalString(data.MinimumRequired),
		ReleaseNotes:    cloneOptionalString(data.ReleaseNotes),
	}
}

func CreateVersionInfo(input VersionInfoJSON) (*VersionInfo, error) {
	current, err := assertValidVersion(input.Current, versionInfoFieldCurrent)
	if err != nil {
		return nil, err
	}

	latest, err := assertValidVersion(input.Latest, versionInfoFieldLatest)
	if err != nil {
		return nil, err
	}

	var minimumRequired *string
	if input.MinimumRequired != nil {
		validMinimumRequired, minimumRequiredErr := assertValidVersion(*input.MinimumRequired, versionInfoFieldMinimumRequired)
		if minimumRequiredErr != nil {
			return nil, minimumRequiredErr
		}

		minimumRequired = stringPtr(validMinimumRequired)
	}

	return newVersionInfo(VersionInfoJSON{
		Current:         current,
		Latest:          latest,
		MinimumRequired: minimumRequired,
		ReleaseNotes:    input.ReleaseNotes,
	}), nil
}

func FromJSON(json VersionInfoJSON) (*VersionInfo, error) {
	return CreateVersionInfo(json)
}

func (v *VersionInfo) ToJSON() VersionInfoJSON {
	return VersionInfoJSON{
		Current:         v.Current,
		Latest:          v.Latest,
		MinimumRequired: cloneOptionalString(v.MinimumRequired),
		ReleaseNotes:    cloneOptionalString(v.ReleaseNotes),
	}
}

func (v *VersionInfo) Equals(other *VersionInfo) bool {
	return v.Current == other.Current &&
		v.Latest == other.Latest &&
		optionalStringEqual(v.MinimumRequired, other.MinimumRequired) &&
		optionalStringEqual(v.ReleaseNotes, other.ReleaseNotes)
}

func (v *VersionInfo) IsUpdateAvailable() bool {
	return mustVersionInfoSemverRuntime().GT(v.Latest, v.Current)
}

func (v *VersionInfo) IsForced() bool {
	if v.MinimumRequired == nil {
		return false
	}

	return mustVersionInfoSemverRuntime().LT(v.Current, *v.MinimumRequired)
}

func (v *VersionInfo) RequiresForceUpdate() bool {
	return v.IsForced()
}

func (v *VersionInfo) SatisfiesMinimumVersion() bool {
	if v.MinimumRequired == nil {
		return true
	}

	return mustVersionInfoSemverRuntime().GTE(v.Current, *v.MinimumRequired)
}

func (v *VersionInfo) GetUpdateType() VersionUpdateType {
	if !v.IsUpdateAvailable() {
		return VersionUpdateTypeNone
	}

	diff := mustVersionInfoSemverRuntime().Diff(v.Current, v.Latest)
	if diff == nil {
		return VersionUpdateTypeNone
	}

	switch *diff {
	case "major", "premajor":
		return VersionUpdateTypeMajor
	case "minor", "preminor":
		return VersionUpdateTypeMinor
	case "patch", "prepatch", "prerelease":
		return VersionUpdateTypePatch
	default:
		return VersionUpdateTypeNone
	}
}

func (v *VersionInfo) IsBreakingUpdate() bool {
	return v.IsForced() || v.GetUpdateType() == VersionUpdateTypeMajor
}

func (v *VersionInfo) GetVersionGap() string {
	if !v.IsUpdateAvailable() {
		return versionGapUpToDate
	}

	return fmt.Sprintf("%s -> %s", v.Current, v.Latest)
}

func (v *VersionInfo) WithLatestVersion(latest string, releaseNotes *string) (*VersionInfo, error) {
	nextLatest, err := assertValidVersion(latest, versionInfoFieldLatest)
	if err != nil {
		return nil, err
	}

	nextReleaseNotes := releaseNotes
	if nextReleaseNotes == nil {
		nextReleaseNotes = v.ReleaseNotes
	}

	return CreateVersionInfo(VersionInfoJSON{
		Current:         v.Current,
		Latest:          nextLatest,
		MinimumRequired: v.MinimumRequired,
		ReleaseNotes:    nextReleaseNotes,
	})
}

func (v *VersionInfo) AfterUpgrade(current string) (*VersionInfo, error) {
	nextCurrent, err := assertValidVersion(current, versionInfoFieldCurrent)
	if err != nil {
		return nil, err
	}

	return CreateVersionInfo(VersionInfoJSON{
		Current:         nextCurrent,
		Latest:          v.Latest,
		MinimumRequired: v.MinimumRequired,
		ReleaseNotes:    v.ReleaseNotes,
	})
}

func IsValidVersion(version string) bool {
	return mustVersionInfoSemverRuntime().Valid(version) != nil
}

func CompareVersions(a string, b string) (int, error) {
	runtime, err := versionInfoSemverRuntimeOrError()
	if err != nil {
		return 0, err
	}

	validA, err := assertValidVersion(a, versionInfoFieldCurrent)
	if err != nil {
		return 0, err
	}

	validB, err := assertValidVersion(b, versionInfoFieldLatest)
	if err != nil {
		return 0, err
	}

	return runtime.Compare(validA, validB), nil
}

func assertValidVersion(version string, field versionInfoField) (string, error) {
	runtime, err := versionInfoSemverRuntimeOrError()
	if err != nil {
		return "", err
	}

	valid := runtime.Valid(version)
	if valid != nil {
		return *valid, nil
	}

	switch field {
	case versionInfoFieldCurrent:
		return "", errors.New("Invalid current version format")
	case versionInfoFieldLatest:
		return "", errors.New("Invalid latest version format")
	case versionInfoFieldMinimumRequired:
		return "", errors.New("Invalid minimum required version format")
	default:
		return "", fmt.Errorf("unsupported version field %q", field)
	}
}

func versionInfoSemverRuntimeOrError() (versionInfoSemverRuntime, error) {
	if versionInfoSemver == nil {
		return nil, errors.New(versionInfoSemverTODOMessage)
	}

	return versionInfoSemver, nil
}

func mustVersionInfoSemverRuntime() versionInfoSemverRuntime {
	runtime, err := versionInfoSemverRuntimeOrError()
	if err != nil {
		panic(err)
	}

	return runtime
}

func cloneOptionalString(value *string) *string {
	if value == nil {
		return nil
	}

	return stringPtr(*value)
}

func optionalStringEqual(left *string, right *string) bool {
	if left == nil || right == nil {
		return left == right
	}

	return *left == *right
}

func stringPtr(value string) *string {
	return &value
}
