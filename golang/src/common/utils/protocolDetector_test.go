package utils

import "testing"

func TestParseAPIKeys(t *testing.T) {
	t.Run("returns empty slice for empty input", func(t *testing.T) {
		keys := ParseAPIKeys("")
		if len(keys) != 0 {
			t.Fatalf("expected empty result, got %v", keys)
		}
	})

	t.Run("splits comma and newline separated values", func(t *testing.T) {
		keys := ParseAPIKeys(" key-1,\nkey-2\r\n,key-3 ,, \n\nkey-4 ")
		expected := []string{"key-1", "key-2", "key-3", "key-4"}

		assertStringSliceEqual(t, keys, expected)
	})
}

func TestMaskAPIKey(t *testing.T) {
	t.Run("masks short keys as stars only", func(t *testing.T) {
		if masked := MaskAPIKey("12345678"); masked != "***" {
			t.Fatalf("expected *** for short key, got %q", masked)
		}
	})

	t.Run("keeps the first and last four characters for longer keys", func(t *testing.T) {
		if masked := MaskAPIKey("sk-abcdefghijklmnopqrstuvwxyz"); masked != "sk-a...wxyz" {
			t.Fatalf("unexpected masked value %q", masked)
		}
	})
}

func TestNormalizeBaseURL(t *testing.T) {
	t.Run("returns empty string for empty input", func(t *testing.T) {
		if normalized := NormalizeBaseURL(""); normalized != "" {
			t.Fatalf("expected empty string, got %q", normalized)
		}
	})

	t.Run("trims spaces and trailing slashes", func(t *testing.T) {
		if normalized := NormalizeBaseURL("  https://api.example.com/v1///  "); normalized != "https://api.example.com/v1" {
			t.Fatalf("unexpected normalized url %q", normalized)
		}
	})
}

func TestRemoveAPIPathSuffix(t *testing.T) {
	t.Run("prefers the longest matching suffix", func(t *testing.T) {
		trimmed := RemoveAPIPathSuffix("https://api.example.com/v1/chat/completions")
		if trimmed == nil {
			t.Fatal("expected trimmed url, got nil")
		}

		if *trimmed != "https://api.example.com" {
			t.Fatalf("unexpected trimmed url %q", *trimmed)
		}
	})

	t.Run("returns nil when no known suffix matches", func(t *testing.T) {
		if trimmed := RemoveAPIPathSuffix("https://api.example.com/custom/path"); trimmed != nil {
			t.Fatalf("expected nil result, got %q", *trimmed)
		}
	})
}

func TestGuessProtocolFromURL(t *testing.T) {
	tests := []struct {
		name     string
		baseURL  string
		expected *ProtocolType
	}{
		{
			name:     "matches gemini hosts",
			baseURL:  "https://generativelanguage.googleapis.com",
			expected: protocolPtr(ProtocolTypeGemini),
		},
		{
			name:     "matches openai compatible hosts",
			baseURL:  "https://api.openai.com/v1",
			expected: protocolPtr(ProtocolTypeOpenAI),
		},
		{
			name:     "matches anthropic hosts",
			baseURL:  "https://api.anthropic.com",
			expected: protocolPtr(ProtocolTypeAnthropic),
		},
		{
			name:     "returns nil for unknown hosts",
			baseURL:  "https://example.com",
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := GuessProtocolFromURL(tt.baseURL)
			assertProtocolPtrEqual(t, actual, tt.expected)
		})
	}
}

func TestGuessProtocolFromKey(t *testing.T) {
	tests := []struct {
		name     string
		apiKey   string
		expected *ProtocolType
	}{
		{
			name:     "matches standard openai keys",
			apiKey:   "sk-abcdefghijklmnopqrstuvwx",
			expected: protocolPtr(ProtocolTypeOpenAI),
		},
		{
			name:     "matches gemini keys",
			apiKey:   "AIza12345678901234567890123456789012345",
			expected: protocolPtr(ProtocolTypeGemini),
		},
		{
			name:     "prefers the first matching signature when key patterns overlap",
			apiKey:   "sk-ant-abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzab",
			expected: protocolPtr(ProtocolTypeOpenAI),
		},
		{
			name:     "matches groq compatible keys",
			apiKey:   "gsk_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ",
			expected: protocolPtr(ProtocolTypeOpenAI),
		},
		{
			name:     "returns nil for unknown key formats",
			apiKey:   "not-a-real-key",
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := GuessProtocolFromKey(tt.apiKey)
			assertProtocolPtrEqual(t, actual, tt.expected)
		})
	}
}

func TestIdentifyProviderFromKey(t *testing.T) {
	tests := []struct {
		name     string
		apiKey   string
		expected *string
	}{
		{
			name:     "identifies groq keys",
			apiKey:   "gsk_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ",
			expected: stringPtr("Groq"),
		},
		{
			name:     "identifies perplexity keys",
			apiKey:   "pplx-abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUV",
			expected: stringPtr("Perplexity"),
		},
		{
			name:     "identifies deepseek and moonshot style keys",
			apiKey:   "1234567890abcdef1234567890ABCDEF",
			expected: stringPtr("DeepSeek/Moonshot"),
		},
		{
			name:     "returns nil for unknown formats",
			apiKey:   "invalid",
			expected: nil,
		},
		{
			name:     "preserves first match precedence for overlapping patterns",
			apiKey:   "sk-ant-abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzab",
			expected: stringPtr("OpenAI/Compatible"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := IdentifyProviderFromKey(tt.apiKey)
			assertStringPtrEqual(t, actual, tt.expected)
		})
	}
}

func TestGetProtocolDisplayName(t *testing.T) {
	tests := []struct {
		protocol ProtocolType
		expected string
	}{
		{protocol: ProtocolTypeOpenAI, expected: "OpenAI"},
		{protocol: ProtocolTypeGemini, expected: "Gemini"},
		{protocol: ProtocolTypeAnthropic, expected: "Anthropic"},
		{protocol: ProtocolTypeUnknown, expected: "Unknown"},
		{protocol: ProtocolType("custom"), expected: "custom"},
	}

	for _, tt := range tests {
		t.Run(string(tt.protocol), func(t *testing.T) {
			if actual := GetProtocolDisplayName(tt.protocol); actual != tt.expected {
				t.Fatalf("expected %q, got %q", tt.expected, actual)
			}
		})
	}
}

func TestGetRecommendedPlatform(t *testing.T) {
	tests := []struct {
		name     string
		protocol ProtocolType
		expected *string
	}{
		{
			name:     "returns nil for openai",
			protocol: ProtocolTypeOpenAI,
			expected: nil,
		},
		{
			name:     "returns gemini platform",
			protocol: ProtocolTypeGemini,
			expected: stringPtr("gemini"),
		},
		{
			name:     "returns anthropic platform",
			protocol: ProtocolTypeAnthropic,
			expected: stringPtr("Anthropic"),
		},
		{
			name:     "returns nil for unknown",
			protocol: ProtocolTypeUnknown,
			expected: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := GetRecommendedPlatform(tt.protocol)
			assertStringPtrEqual(t, actual, tt.expected)
		})
	}
}

func TestProtocolSignatures(t *testing.T) {
	if len(ProtocolSignatures) != 3 {
		t.Fatalf("expected 3 protocol signatures, got %d", len(ProtocolSignatures))
	}

	for _, signature := range ProtocolSignatures {
		if len(signature.Endpoints) == 0 {
			t.Fatalf("expected protocol %s to include at least one endpoint", signature.Protocol)
		}
	}

	anthropic := findProtocolSignature(t, ProtocolTypeAnthropic)
	if anthropic.Endpoints[0].Method != ProtocolEndpointMethodPost {
		t.Fatalf("expected anthropic endpoint method POST, got %s", anthropic.Endpoints[0].Method)
	}

	if !anthropic.Endpoints[0].Validator(nil, 200) {
		t.Fatal("expected anthropic validator to accept 200")
	}

	if !anthropic.Endpoints[0].Validator(nil, 400) {
		t.Fatal("expected anthropic validator to accept 400")
	}

	if anthropic.Endpoints[0].Validator(nil, 401) {
		t.Fatal("expected anthropic validator to reject 401")
	}
}

func TestProtocolValidatorsRequireExpectedArrayFields(t *testing.T) {
	gemini := findProtocolSignature(t, ProtocolTypeGemini)
	if !gemini.Endpoints[0].Validator(map[string]any{"models": []string{"gemini-2.5"}}, 200) {
		t.Fatal("expected gemini validator to accept response with models array")
	}

	if gemini.Endpoints[0].Validator(map[string]any{"models": "not-an-array"}, 200) {
		t.Fatal("expected gemini validator to reject non-array models field")
	}

	openai := findProtocolSignature(t, ProtocolTypeOpenAI)
	if !openai.Endpoints[0].Validator(map[string]any{"data": []map[string]any{{"id": "gpt-4o"}}}, 200) {
		t.Fatal("expected openai validator to accept response with data array")
	}

	if openai.Endpoints[0].Validator(map[string]any{"data": []any{}}, 500) {
		t.Fatal("expected openai validator to reject non-200 responses")
	}
}

func findProtocolSignature(t *testing.T, protocol ProtocolType) ProtocolSignature {
	t.Helper()

	for _, signature := range ProtocolSignatures {
		if signature.Protocol == protocol {
			return signature
		}
	}

	t.Fatalf("protocol signature %s not found", protocol)
	return ProtocolSignature{}
}

func assertProtocolPtrEqual(t *testing.T, actual *ProtocolType, expected *ProtocolType) {
	t.Helper()

	if actual == nil || expected == nil {
		if actual != expected {
			t.Fatalf("expected %v, got %v", expected, actual)
		}
		return
	}

	if *actual != *expected {
		t.Fatalf("expected %s, got %s", *expected, *actual)
	}
}

func assertStringPtrEqual(t *testing.T, actual *string, expected *string) {
	t.Helper()

	if actual == nil || expected == nil {
		if actual != expected {
			t.Fatalf("expected %v, got %v", expected, actual)
		}
		return
	}

	if *actual != *expected {
		t.Fatalf("expected %q, got %q", *expected, *actual)
	}
}

func assertStringSliceEqual(t *testing.T, actual []string, expected []string) {
	t.Helper()

	if len(actual) != len(expected) {
		t.Fatalf("expected %v, got %v", expected, actual)
	}

	for index := range expected {
		if actual[index] != expected[index] {
			t.Fatalf("expected %v, got %v", expected, actual)
		}
	}
}
