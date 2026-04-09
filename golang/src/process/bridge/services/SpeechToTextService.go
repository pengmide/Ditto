/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package services

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	adapter "ditto-golang/src/common/adapter"
	commontypes "ditto-golang/src/common/types"
	processutils "ditto-golang/src/process/utils"
)

const (
	defaultOpenAIBaseURL   = "https://api.openai.com/v1"
	defaultOpenAIModel     = "whisper-1"
	defaultDeepgramBaseURL = "https://api.deepgram.com/v1/listen"
	defaultDeepgramModel   = "nova-2"
	speechToTextLogTag     = "[SpeechToText]"
	speechToTextUnknownErr = "STT_UNKNOWN"
)

type speechToTextServiceNamespace struct{}

type openAITranscriptionResponse struct {
	Language *string `json:"language,omitempty"`
	Text     *string `json:"text,omitempty"`
}

type deepgramTranscriptionResponse struct {
	Results *deepgramTranscriptionResults `json:"results,omitempty"`
}

type deepgramTranscriptionResults struct {
	Channels []deepgramTranscriptionChannel `json:"channels,omitempty"`
}

type deepgramTranscriptionChannel struct {
	Alternatives     []deepgramAlternative `json:"alternatives,omitempty"`
	DetectedLanguage *string               `json:"detected_language,omitempty"`
}

type deepgramAlternative struct {
	Transcript *string `json:"transcript,omitempty"`
}

type speechToTextErrorPayload struct {
	Error *struct {
		Message *string `json:"message,omitempty"`
	} `json:"error,omitempty"`
	ErrMsg *string `json:"err_msg,omitempty"`
}

// SpeechToTextService mirrors src/process/bridge/services/SpeechToTextService.ts.
var SpeechToTextService = speechToTextServiceNamespace{}

// Transcribe mirrors SpeechToTextService.transcribe().
func Transcribe(request adapter.SpeechToTextRequest) (adapter.SpeechToTextResult, error) {
	return SpeechToTextService.Transcribe(request)
}

// Transcribe mirrors SpeechToTextService.transcribe().
func (speechToTextServiceNamespace) Transcribe(
	request adapter.SpeechToTextRequest,
) (result adapter.SpeechToTextResult, err error) {
	requestID := createSpeechToTextRequestID()
	startedAt := time.Now()

	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("%v", recovered)
		}

		if err != nil {
			log.Printf(
				"%s Transcription failed %#v",
				speechToTextLogTag,
				map[string]any{
					"requestId":  requestID,
					"durationMs": time.Since(startedAt).Milliseconds(),
					"errorCode":  getSpeechToTextErrorCode(err),
					"message":    getSpeechToTextErrorMessage(err),
				},
			)
		}
	}()

	requestLogMeta, err := getSpeechToTextRequestLogMeta(request)
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	requestedLogMeta := map[string]any{
		"requestId": requestID,
	}
	for key, value := range requestLogMeta {
		requestedLogMeta[key] = value
	}

	log.Printf("%s Transcription requested %#v", speechToTextLogTag, requestedLogMeta)

	config, err := resolveSpeechToTextConfig()
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	log.Printf(
		"%s Resolved speech-to-text provider %#v",
		speechToTextLogTag,
		map[string]any{
			"requestId": requestID,
			"provider":  config.Provider,
			"model":     getSpeechToTextProviderModel(config),
		},
	)

	if config.Provider == commontypes.SpeechToTextProviderOpenAI {
		result, err = transcribeWithOpenAI(config, request)
	} else {
		result, err = transcribeWithDeepgram(config, request)
	}
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	log.Printf(
		"%s Transcription completed %#v",
		speechToTextLogTag,
		map[string]any{
			"requestId":  requestID,
			"durationMs": time.Since(startedAt).Milliseconds(),
			"language":   result.Language,
			"model":      result.Model,
			"provider":   result.Provider,
			"textLength": len(result.Text),
		},
	)

	return result, nil
}

func transcribeWithOpenAI(
	config commontypes.SpeechToTextConfig,
	request adapter.SpeechToTextRequest,
) (adapter.SpeechToTextResult, error) {
	apiKey, err := resolveSpeechToTextProviderAPIKey(commontypes.SpeechToTextProviderOpenAI, config)
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	audioBuffer, err := normalizeSpeechToTextAudioBuffer(request.AudioBuffer)
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	requestBody := bytes.NewBuffer(nil)
	writer := multipart.NewWriter(requestBody)

	filePartHeaders := textproto.MIMEHeader{}
	filePartHeaders.Set(
		"Content-Disposition",
		fmt.Sprintf(`form-data; name="file"; filename="%s"`, escapeSpeechToTextFileName(request.FileName)),
	)
	filePartHeaders.Set("Content-Type", getSpeechToTextMimeType(request.MimeType))

	filePart, err := writer.CreatePart(filePartHeaders)
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}
	if _, err := filePart.Write(audioBuffer); err != nil {
		return adapter.SpeechToTextResult{}, err
	}
	if err := writer.WriteField("model", getOpenAIModel(config.OpenAI)); err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	if language := getOpenAIRequestLanguage(config.OpenAI, request.LanguageHint); language != nil {
		if err := writer.WriteField("language", *language); err != nil {
			return adapter.SpeechToTextResult{}, err
		}
	}
	if config.OpenAI != nil && config.OpenAI.Prompt != nil && *config.OpenAI.Prompt != "" {
		if err := writer.WriteField("prompt", *config.OpenAI.Prompt); err != nil {
			return adapter.SpeechToTextResult{}, err
		}
	}
	if config.OpenAI != nil && config.OpenAI.Temperature != nil {
		if err := writer.WriteField("temperature", strconv.FormatFloat(*config.OpenAI.Temperature, 'f', -1, 64)); err != nil {
			return adapter.SpeechToTextResult{}, err
		}
	}
	if err := writer.Close(); err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	httpRequest, err := http.NewRequest(http.MethodPost, buildOpenAIURL(config.OpenAI), requestBody)
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+apiKey)
	httpRequest.Header.Set("Content-Type", writer.FormDataContentType())

	response, err := http.DefaultClient.Do(httpRequest)
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return adapter.SpeechToTextResult{}, fmt.Errorf(
			"STT_REQUEST_FAILED:%s",
			toSpeechToTextErrorMessage(response),
		)
	}

	var payload openAITranscriptionResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	return adapter.SpeechToTextResult{
		Language: firstNonEmptySpeechToTextString(payload.Language, getOpenAIRequestLanguage(config.OpenAI, request.LanguageHint)),
		Model:    getOpenAIModel(config.OpenAI),
		Provider: commontypes.SpeechToTextProviderOpenAI,
		Text:     strings.TrimSpace(derefSpeechToTextString(payload.Text)),
	}, nil
}

func transcribeWithDeepgram(
	config commontypes.SpeechToTextConfig,
	request adapter.SpeechToTextRequest,
) (adapter.SpeechToTextResult, error) {
	apiKey, err := resolveSpeechToTextProviderAPIKey(commontypes.SpeechToTextProviderDeepgram, config)
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	audioBuffer, err := normalizeSpeechToTextAudioBuffer(request.AudioBuffer)
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	deepgramURL, err := buildDeepgramURL(config.Deepgram, request.LanguageHint)
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	httpRequest, err := http.NewRequest(http.MethodPost, deepgramURL, bytes.NewReader(audioBuffer))
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}
	httpRequest.Header.Set("Authorization", "Token "+apiKey)
	httpRequest.Header.Set("Content-Type", getSpeechToTextMimeType(request.MimeType))

	response, err := http.DefaultClient.Do(httpRequest)
	if err != nil {
		return adapter.SpeechToTextResult{}, err
	}
	defer response.Body.Close()

	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return adapter.SpeechToTextResult{}, fmt.Errorf(
			"STT_REQUEST_FAILED:%s",
			toSpeechToTextErrorMessage(response),
		)
	}

	var payload deepgramTranscriptionResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return adapter.SpeechToTextResult{}, err
	}

	var channel *deepgramTranscriptionChannel
	if payload.Results != nil && len(payload.Results.Channels) > 0 {
		channel = &payload.Results.Channels[0]
	}

	var transcript string
	if channel != nil && len(channel.Alternatives) > 0 {
		transcript = strings.TrimSpace(derefSpeechToTextString(channel.Alternatives[0].Transcript))
	}

	return adapter.SpeechToTextResult{
		Language: firstNonEmptySpeechToTextString(
			request.LanguageHint,
			getDeepgramLanguage(config.Deepgram),
			getDeepgramDetectedLanguage(channel),
		),
		Model:    getDeepgramModel(config.Deepgram),
		Provider: commontypes.SpeechToTextProviderDeepgram,
		Text:     transcript,
	}, nil
}

func resolveSpeechToTextConfig() (commontypes.SpeechToTextConfig, error) {
	value, err := processutils.ProcessConfig.Get("tools.speechToText")
	if err != nil {
		return commontypes.SpeechToTextConfig{}, err
	}

	config, err := decodeSpeechToTextJSONValue[commontypes.SpeechToTextConfig](value)
	if err != nil {
		return commontypes.SpeechToTextConfig{}, err
	}
	if !config.Enabled {
		log.Printf("%s Speech-to-text request rejected because feature is disabled", speechToTextLogTag)
		return commontypes.SpeechToTextConfig{}, fmt.Errorf("STT_DISABLED")
	}

	return config, nil
}

func resolveSpeechToTextProviderAPIKey(
	provider commontypes.SpeechToTextProvider,
	config commontypes.SpeechToTextConfig,
) (string, error) {
	if provider == commontypes.SpeechToTextProviderOpenAI {
		apiKey := strings.TrimSpace(derefSpeechToTextString(nilSafeOpenAIAPIKey(config.OpenAI)))
		if apiKey == "" {
			return "", fmt.Errorf("STT_OPENAI_NOT_CONFIGURED")
		}

		return apiKey, nil
	}

	apiKey := strings.TrimSpace(derefSpeechToTextString(nilSafeDeepgramAPIKey(config.Deepgram)))
	if apiKey == "" {
		return "", fmt.Errorf("STT_DEEPGRAM_NOT_CONFIGURED")
	}

	return apiKey, nil
}

func getSpeechToTextRequestLogMeta(request adapter.SpeechToTextRequest) (map[string]any, error) {
	audioBuffer, err := normalizeSpeechToTextAudioBuffer(request.AudioBuffer)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"audioBytes":      len(audioBuffer),
		"hasLanguageHint": request.LanguageHint != nil && *request.LanguageHint != "",
		"languageHint":    request.LanguageHint,
		"mimeType":        getSpeechToTextMimeType(request.MimeType),
	}, nil
}

func createSpeechToTextRequestID() string {
	now := time.Now()
	return fmt.Sprintf("stt-%s-%06x", strconv.FormatInt(now.UnixMilli(), 36), now.UnixNano()&0xffffff)
}

func getSpeechToTextErrorMessage(errorValue any) string {
	switch typed := errorValue.(type) {
	case nil:
		return speechToTextUnknownErr
	case error:
		return typed.Error()
	case string:
		return typed
	default:
		return fmt.Sprint(typed)
	}
}

func getSpeechToTextErrorCode(errorValue any) string {
	message := getSpeechToTextErrorMessage(errorValue)
	parts := strings.SplitN(message, ":", 2)
	if len(parts) == 0 || parts[0] == "" {
		return speechToTextUnknownErr
	}

	return parts[0]
}

func normalizeSpeechToTextAudioBuffer(audioBuffer any) ([]byte, error) {
	switch typed := audioBuffer.(type) {
	case nil:
		return nil, nil
	case commontypes.SpeechToTextByteBuffer:
		return append([]byte(nil), typed...), nil
	case []byte:
		return append([]byte(nil), typed...), nil
	case commontypes.SpeechToTextNumberArray:
		return speechToTextNumbersToBytes([]int(typed)), nil
	case []int:
		return speechToTextNumbersToBytes(typed), nil
	case []any:
		result := make([]byte, 0, len(typed))
		for _, value := range typed {
			result = append(result, speechToTextAnyToByte(value))
		}
		return result, nil
	case commontypes.SpeechToTextNumberRecord:
		return speechToTextRecordToBytes(map[string]int(typed)), nil
	case map[string]int:
		return speechToTextRecordToBytes(typed), nil
	case map[string]any:
		return speechToTextAnyRecordToBytes(typed), nil
	default:
		if decoded, err := decodeSpeechToTextJSONValue[[]int](typed); err == nil && decoded != nil {
			return speechToTextNumbersToBytes(decoded), nil
		}
		if decoded, err := decodeSpeechToTextJSONValue[map[string]int](typed); err == nil && decoded != nil {
			return speechToTextRecordToBytes(decoded), nil
		}

		return nil, fmt.Errorf("STT_INVALID_AUDIO_BUFFER")
	}
}

func normalizeSpeechToTextBaseURL(baseURL *string, fallback string) string {
	trimmed := strings.TrimSpace(derefSpeechToTextString(baseURL))
	if trimmed == "" {
		return fallback
	}

	return strings.TrimRight(trimmed, "/")
}

func toSpeechToTextErrorMessage(response *http.Response) string {
	if response == nil {
		return ""
	}

	fallback := response.Status
	if fallback == "" {
		fallback = fmt.Sprintf("%d %s", response.StatusCode, http.StatusText(response.StatusCode))
	}

	body, err := io.ReadAll(response.Body)
	if err != nil || len(body) == 0 {
		return fallback
	}

	var payload speechToTextErrorPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return fallback
	}
	if payload.Error != nil && payload.Error.Message != nil && *payload.Error.Message != "" {
		return *payload.Error.Message
	}
	if payload.ErrMsg != nil && *payload.ErrMsg != "" {
		return *payload.ErrMsg
	}

	return fallback
}

func buildOpenAIURL(config *commontypes.OpenAISpeechToTextConfig) string {
	normalized := normalizeSpeechToTextBaseURL(nilSafeOpenAIBaseURL(config), defaultOpenAIBaseURL)
	if strings.HasSuffix(normalized, "/audio/transcriptions") {
		return normalized
	}

	return normalized + "/audio/transcriptions"
}

func buildDeepgramURL(
	config *commontypes.DeepgramSpeechToTextConfig,
	languageHint *string,
) (string, error) {
	normalized := normalizeSpeechToTextBaseURL(nilSafeDeepgramBaseURL(config), defaultDeepgramBaseURL)
	parsedURL, err := url.Parse(normalized)
	if err != nil {
		return "", err
	}

	query := parsedURL.Query()
	query.Set("model", getDeepgramModel(config))
	query.Set("punctuate", strconv.FormatBool(getDeepgramPunctuate(config)))
	query.Set("smart_format", strconv.FormatBool(getDeepgramSmartFormat(config)))

	effectiveLanguage := firstNonEmptySpeechToTextString(languageHint, getDeepgramLanguage(config))
	if effectiveLanguage != nil {
		query.Set("language", *effectiveLanguage)
	} else if getDeepgramDetectLanguage(config) {
		query.Set("detect_language", "true")
	}

	parsedURL.RawQuery = query.Encode()
	return parsedURL.String(), nil
}

func getSpeechToTextProviderModel(config commontypes.SpeechToTextConfig) string {
	if config.Provider == commontypes.SpeechToTextProviderOpenAI {
		return getOpenAIModel(config.OpenAI)
	}

	return getDeepgramModel(config.Deepgram)
}

func getOpenAIModel(config *commontypes.OpenAISpeechToTextConfig) string {
	if config != nil && config.Model != "" {
		return config.Model
	}

	return defaultOpenAIModel
}

func getDeepgramModel(config *commontypes.DeepgramSpeechToTextConfig) string {
	if config != nil && config.Model != "" {
		return config.Model
	}

	return defaultDeepgramModel
}

func getSpeechToTextMimeType(mimeType string) string {
	if mimeType != "" {
		return mimeType
	}

	return "application/octet-stream"
}

func getOpenAIRequestLanguage(
	config *commontypes.OpenAISpeechToTextConfig,
	languageHint *string,
) *string {
	language := firstNonEmptySpeechToTextString(languageHint, getOpenAILanguage(config))
	if language == nil {
		return nil
	}

	parts := strings.SplitN(*language, "-", 2)
	normalized := strings.ToLower(parts[0])
	return &normalized
}

func getOpenAILanguage(config *commontypes.OpenAISpeechToTextConfig) *string {
	if config == nil {
		return nil
	}

	return config.Language
}

func getDeepgramLanguage(config *commontypes.DeepgramSpeechToTextConfig) *string {
	if config == nil {
		return nil
	}

	return config.Language
}

func getDeepgramDetectedLanguage(channel *deepgramTranscriptionChannel) *string {
	if channel == nil {
		return nil
	}

	return channel.DetectedLanguage
}

func getDeepgramPunctuate(config *commontypes.DeepgramSpeechToTextConfig) bool {
	if config == nil || config.Punctuate == nil {
		return true
	}

	return *config.Punctuate
}

func getDeepgramSmartFormat(config *commontypes.DeepgramSpeechToTextConfig) bool {
	if config == nil || config.SmartFormat == nil {
		return true
	}

	return *config.SmartFormat
}

func getDeepgramDetectLanguage(config *commontypes.DeepgramSpeechToTextConfig) bool {
	if config == nil || config.DetectLanguage == nil {
		return true
	}

	return *config.DetectLanguage
}

func nilSafeOpenAIAPIKey(config *commontypes.OpenAISpeechToTextConfig) *string {
	if config == nil {
		return nil
	}

	return &config.APIKey
}

func nilSafeDeepgramAPIKey(config *commontypes.DeepgramSpeechToTextConfig) *string {
	if config == nil {
		return nil
	}

	return &config.APIKey
}

func nilSafeOpenAIBaseURL(config *commontypes.OpenAISpeechToTextConfig) *string {
	if config == nil {
		return nil
	}

	return config.BaseURL
}

func nilSafeDeepgramBaseURL(config *commontypes.DeepgramSpeechToTextConfig) *string {
	if config == nil {
		return nil
	}

	return config.BaseURL
}

func speechToTextNumbersToBytes(values []int) []byte {
	result := make([]byte, len(values))
	for index, value := range values {
		result[index] = byte(value)
	}

	return result
}

func speechToTextRecordToBytes(values map[string]int) []byte {
	keys := make([]int, 0, len(values))
	for key := range values {
		if !isSpeechToTextNumericKey(key) {
			continue
		}

		index, err := strconv.Atoi(key)
		if err != nil {
			continue
		}
		keys = append(keys, index)
	}

	sort.Ints(keys)

	result := make([]byte, 0, len(keys))
	for _, key := range keys {
		result = append(result, byte(values[strconv.Itoa(key)]))
	}

	return result
}

func speechToTextAnyRecordToBytes(values map[string]any) []byte {
	keys := make([]int, 0, len(values))
	for key := range values {
		if !isSpeechToTextNumericKey(key) {
			continue
		}

		index, err := strconv.Atoi(key)
		if err != nil {
			continue
		}
		keys = append(keys, index)
	}

	sort.Ints(keys)

	result := make([]byte, 0, len(keys))
	for _, key := range keys {
		result = append(result, speechToTextAnyToByte(values[strconv.Itoa(key)]))
	}

	return result
}

func speechToTextAnyToByte(value any) byte {
	switch typed := value.(type) {
	case nil:
		return 0
	case uint8:
		return typed
	case int:
		return byte(typed)
	case int8:
		return byte(typed)
	case int16:
		return byte(typed)
	case int32:
		return byte(typed)
	case int64:
		return byte(typed)
	case uint:
		return byte(typed)
	case uint16:
		return byte(typed)
	case uint32:
		return byte(typed)
	case uint64:
		return byte(typed)
	case float32:
		return byte(int(typed))
	case float64:
		return byte(int(typed))
	default:
		return 0
	}
}

func isSpeechToTextNumericKey(value string) bool {
	if value == "" {
		return false
	}

	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}

	return true
}

func decodeSpeechToTextJSONValue[T any](value any) (T, error) {
	var decoded T
	if value == nil {
		return decoded, nil
	}

	if typed, ok := value.(T); ok {
		return typed, nil
	}

	raw, err := json.Marshal(value)
	if err != nil {
		return decoded, err
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return decoded, err
	}

	return decoded, nil
}

func firstNonEmptySpeechToTextString(values ...*string) *string {
	for _, value := range values {
		if value == nil || *value == "" {
			continue
		}

		resolved := *value
		return &resolved
	}

	return nil
}

func derefSpeechToTextString(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func escapeSpeechToTextFileName(fileName string) string {
	return strings.ReplaceAll(fileName, `"`, `\"`)
}
