/**
 * @license
 * Copyright 2025 AionUi (aionui.com)
 * SPDX-License-Identifier: Apache-2.0
 */

package types

type SpeechToTextProvider string

const (
	SpeechToTextProviderOpenAI   SpeechToTextProvider = "openai"
	SpeechToTextProviderDeepgram SpeechToTextProvider = "deepgram"
)

type OpenAISpeechToTextConfig struct {
	APIKey      string   `json:"apiKey"`
	BaseURL     *string  `json:"baseUrl,omitempty"`
	Language    *string  `json:"language,omitempty"`
	Model       string   `json:"model"`
	Prompt      *string  `json:"prompt,omitempty"`
	Temperature *float64 `json:"temperature,omitempty"`
}

type DeepgramSpeechToTextConfig struct {
	APIKey         string  `json:"apiKey"`
	BaseURL        *string `json:"baseUrl,omitempty"`
	DetectLanguage *bool   `json:"detectLanguage,omitempty"`
	Language       *string `json:"language,omitempty"`
	Model          string  `json:"model"`
	Punctuate      *bool   `json:"punctuate,omitempty"`
	SmartFormat    *bool   `json:"smartFormat,omitempty"`
}

type SpeechToTextConfig struct {
	AutoSend *bool                       `json:"autoSend,omitempty"`
	Enabled  bool                        `json:"enabled"`
	Provider SpeechToTextProvider        `json:"provider"`
	Deepgram *DeepgramSpeechToTextConfig `json:"deepgram,omitempty"`
	OpenAI   *OpenAISpeechToTextConfig   `json:"openai,omitempty"`
}

// TODO(refactor-go): Add variant-aware runtime decoding if this union starts
// being unmarshaled from raw JSON in Go.
type SpeechToTextAudioBuffer interface {
	isSpeechToTextAudioBuffer()
}

// SpeechToTextByteBuffer mirrors the Uint8Array branch of the TS union.
type SpeechToTextByteBuffer []byte

// SpeechToTextNumberArray mirrors the number[] branch of the TS union.
type SpeechToTextNumberArray []int

// SpeechToTextNumberRecord mirrors the Record<string, number> branch of the TS union.
type SpeechToTextNumberRecord map[string]int

func (SpeechToTextByteBuffer) isSpeechToTextAudioBuffer()   {}
func (SpeechToTextNumberArray) isSpeechToTextAudioBuffer()  {}
func (SpeechToTextNumberRecord) isSpeechToTextAudioBuffer() {}

type SpeechToTextRequest struct {
	AudioBuffer  SpeechToTextAudioBuffer `json:"audioBuffer"`
	FileName     string                  `json:"fileName"`
	LanguageHint *string                 `json:"languageHint,omitempty"`
	MimeType     string                  `json:"mimeType"`
}

type SpeechToTextResult struct {
	Language *string              `json:"language,omitempty"`
	Model    string               `json:"model"`
	Provider SpeechToTextProvider `json:"provider"`
	Text     string               `json:"text"`
}
