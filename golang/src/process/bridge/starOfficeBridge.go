/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package bridge

import (
	"context"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"ditto-golang/src/common/adapter"
)

const (
	starOfficeScanRadius           = 24
	starOfficeScanConcurrency      = 6
	starOfficeDetectCacheHitTTLMS  = 20_000
	starOfficeDetectCacheMissTTLMS = 1_500
	starOfficeDefaultTimeoutMS     = 1_000
	starOfficeMinScanPort          = 1_024
	starOfficeMaxScanPort          = 65_535
)

var (
	starOfficeStatusMarkers = []string{
		"idle",
		"writing",
		"researching",
		"executing",
		"syncing",
		"error",
	}
	starOfficeDetectCache   *starOfficeDetectCacheEntry
	starOfficeDetectCacheMu sync.RWMutex
)

type starOfficeDetectCacheEntry struct {
	URL *string
	TS  int64
}

type starOfficeDetectURLRequest struct {
	PreferredURL *string `json:"preferredUrl,omitempty"`
	Force        *bool   `json:"force,omitempty"`
	TimeoutMS    *int    `json:"timeoutMs,omitempty"`
}

type starOfficeDetectURLData struct {
	URL *string `json:"url,omitempty"`
}

type starOfficeDetectURLResponse struct {
	Success bool                     `json:"success"`
	Data    *starOfficeDetectURLData `json:"data,omitempty"`
	Msg     *string                  `json:"msg,omitempty"`
}

type starOfficeFetchResult struct {
	OK          bool
	ContentType string
	Text        string
}

// InitStarOfficeBridge mirrors src/process/bridge/starOfficeBridge.ts.
func InitStarOfficeBridge() {
	fsBridgeRegisterMirrorProvider[starOfficeDetectURLRequest, starOfficeDetectURLResponse](
		adapter.StarOffice.DetectURL,
		func(request starOfficeDetectURLRequest) (response starOfficeDetectURLResponse, err error) {
			defer func() {
				if recovered := recover(); recovered != nil {
					message := starOfficeRecoveredMessage(recovered)
					response = starOfficeDetectURLResponse{
						Success: false,
						Msg:     &message,
					}
					err = nil
				}
			}()

			timeoutMS := starOfficeDefaultTimeoutMS
			if request.TimeoutMS != nil {
				timeoutMS = *request.TimeoutMS
			}

			force := request.Force != nil && *request.Force
			url := starOfficeDetectURL(request.PreferredURL, timeoutMS, force)

			return starOfficeDetectURLResponse{
				Success: true,
				Data: &starOfficeDetectURLData{
					URL: url,
				},
			}, nil
		},
	)
}

func starOfficeToLocalPort(rawURL *string) *int {
	if rawURL == nil {
		return nil
	}

	trimmed := strings.TrimSpace(*rawURL)
	if trimmed == "" {
		return nil
	}

	parsed, err := neturl.Parse(trimmed)
	if err != nil {
		return nil
	}
	if !parsed.IsAbs() {
		return nil
	}

	host := strings.ToLower(parsed.Hostname())
	if host != "127.0.0.1" && host != "localhost" {
		return nil
	}

	if parsed.Port() != "" {
		port, err := strconv.Atoi(parsed.Port())
		if err != nil || port <= 0 {
			return nil
		}
		return &port
	}

	port := 80
	if strings.EqualFold(parsed.Scheme, "https") {
		port = 443
	}

	return &port
}

func starOfficeToLocalURL(port int) string {
	return "http://127.0.0.1:" + strconv.Itoa(port)
}

func starOfficeBuildCandidates(preferredURL *string) []string {
	knownPorts := make([]int, 0, 3)
	seenKnownPorts := make(map[int]struct{}, 3)

	for _, portPointer := range []*int{
		starOfficeToLocalPort(preferredURL),
		starOfficeIntPointer(19000),
		starOfficeIntPointer(18791),
	} {
		if portPointer == nil {
			continue
		}

		port := *portPointer
		if _, exists := seenKnownPorts[port]; exists {
			continue
		}

		seenKnownPorts[port] = struct{}{}
		knownPorts = append(knownPorts, port)
	}

	rangedPorts := make([]int, 0, len(knownPorts)*starOfficeScanRadius*2)
	for _, basePort := range knownPorts {
		for offset := 1; offset <= starOfficeScanRadius; offset++ {
			up := basePort + offset
			down := basePort - offset

			if up <= starOfficeMaxScanPort {
				rangedPorts = append(rangedPorts, up)
			}
			if down >= starOfficeMinScanPort {
				rangedPorts = append(rangedPorts, down)
			}
		}
	}

	ports := make([]int, 0, len(knownPorts)+len(rangedPorts))
	ports = append(ports, knownPorts...)
	ports = append(ports, rangedPorts...)

	candidates := make([]string, 0, len(ports))
	seenPorts := make(map[int]struct{}, len(ports))
	for _, port := range ports {
		if _, exists := seenPorts[port]; exists {
			continue
		}

		seenPorts[port] = struct{}{}
		candidates = append(candidates, starOfficeToLocalURL(port))
	}

	return candidates
}

func starOfficeFetchText(targetURL string, timeoutMS int) starOfficeFetchResult {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return starOfficeFetchResult{}
	}

	request.Header.Set("Accept", "application/json, text/html;q=0.9, */*;q=0.8")

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return starOfficeFetchResult{}
	}
	defer response.Body.Close()

	content, err := io.ReadAll(response.Body)
	if err != nil {
		return starOfficeFetchResult{}
	}

	return starOfficeFetchResult{
		OK:          response.StatusCode >= http.StatusOK && response.StatusCode < http.StatusMultipleChoices,
		ContentType: response.Header.Get("content-type"),
		Text:        string(content),
	}
}

func starOfficeCheckHealth(baseURL string, timeoutMS int) bool {
	normalizedBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if normalizedBase == "" {
		return false
	}

	health := starOfficeFetchText(normalizedBase+"/health", timeoutMS)
	if !health.OK {
		return false
	}

	status := starOfficeFetchText(normalizedBase+"/status", timeoutMS)
	if status.OK {
		normalizedStatus := strings.ToLower(status.Text)
		isHTML := strings.Contains(strings.ToLower(status.ContentType), "text/html")
		hasStarOfficeState := false
		for _, marker := range starOfficeStatusMarkers {
			if strings.Contains(normalizedStatus, marker) {
				hasStarOfficeState = true
				break
			}
		}

		if !isHTML && hasStarOfficeState {
			return true
		}
	}

	root := starOfficeFetchText(normalizedBase, timeoutMS)
	if !root.OK {
		return false
	}

	normalizedRoot := strings.ToLower(root.Text)
	if strings.Contains(normalizedRoot, "openclaw control") {
		return false
	}

	return strings.Contains(normalizedRoot, "star office") ||
		strings.Contains(normalizedRoot, "decorate room") ||
		strings.Contains(normalizedRoot, "asset sidebar")
}

func starOfficeProbeCandidates(candidates []string, timeoutMS int) *string {
	if len(candidates) == 0 {
		return nil
	}

	workerCount := starOfficeScanConcurrency
	if workerCount > len(candidates) {
		workerCount = len(candidates)
	}

	var (
		cursor   int
		cursorMu sync.Mutex
		found    *string
		foundMu  sync.RWMutex
		wg       sync.WaitGroup
	)

	nextCandidate := func() (string, bool) {
		cursorMu.Lock()
		defer cursorMu.Unlock()

		if cursor >= len(candidates) {
			return "", false
		}

		target := candidates[cursor]
		cursor++
		return target, true
	}

	hasFound := func() bool {
		foundMu.RLock()
		defer foundMu.RUnlock()
		return found != nil
	}

	setFound := func(target string) {
		foundMu.Lock()
		defer foundMu.Unlock()

		if found == nil {
			found = starOfficeStringPointer(target)
		}
	}

	for index := 0; index < workerCount; index++ {
		wg.Add(1)
		go func() {
			defer wg.Done()

			for {
				if hasFound() {
					return
				}

				target, ok := nextCandidate()
				if !ok {
					return
				}

				if starOfficeCheckHealth(target, timeoutMS) {
					setFound(target)
					return
				}
			}
		}()
	}

	wg.Wait()

	foundMu.RLock()
	defer foundMu.RUnlock()
	return found
}

func starOfficeDetectURL(preferredURL *string, timeoutMS int, force bool) *string {
	if !force {
		starOfficeDetectCacheMu.RLock()
		cache := starOfficeDetectCache
		starOfficeDetectCacheMu.RUnlock()

		if cache != nil {
			ttl := int64(starOfficeDetectCacheMissTTLMS)
			if cache.URL != nil {
				ttl = starOfficeDetectCacheHitTTLMS
			}

			if time.Now().UnixMilli()-cache.TS <= ttl {
				return cache.URL
			}
		}
	}

	candidates := starOfficeBuildCandidates(preferredURL)
	found := starOfficeProbeCandidates(candidates, timeoutMS)

	starOfficeDetectCacheMu.Lock()
	starOfficeDetectCache = &starOfficeDetectCacheEntry{
		URL: found,
		TS:  time.Now().UnixMilli(),
	}
	starOfficeDetectCacheMu.Unlock()

	return found
}

func starOfficeIntPointer(value int) *int {
	return &value
}

func starOfficeStringPointer(value string) *string {
	return &value
}

func starOfficeRecoveredMessage(recovered any) string {
	switch value := recovered.(type) {
	case nil:
		return "unknown error"
	case error:
		return value.Error()
	case string:
		if strings.TrimSpace(value) == "" {
			return "unknown error"
		}
		return value
	default:
		return fmt.Sprint(value)
	}
}
