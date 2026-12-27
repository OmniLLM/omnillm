package providermodels_test

import (
	"omnillm/internal/providers/providermodels"
	"testing"
)

func TestUpstreamAPI(t *testing.T) {
	tests := []struct {
		provider string
		model    string
		want     providermodels.APIShape
	}{
		{"github-copilot", "opaque", providermodels.Dynamic},

		// Azure OpenAI — always responses
		{"azure-openai", "gpt-4o", providermodels.Responses},
		{"azure-openai", "gpt-4o-mini", providermodels.Responses},
		{"azure-openai", "gpt-5.4", providermodels.Responses},

		// Alibaba — always chat completions
		{"alibaba", "qwen3.6-plus", providermodels.ChatCompletions},
		{"alibaba", "deepseek-v4-flash", providermodels.ChatCompletions},
		{"alibaba", "qwq-32b", providermodels.ChatCompletions},

		// ModelScope — always chat completions
		{"alibaba-modelscope", "deepseek-ai/DeepSeek-V4-Flash", providermodels.ChatCompletions},
		{"alibaba-modelscope", "Qwen/Qwen3-32B", providermodels.ChatCompletions},

		// Kimi — always chat completions
		{"kimi", "moonshot-v1-8k", providermodels.ChatCompletions},

		// openai-compatible — default chat completions
		{"openai-compatible", "llama3", providermodels.ChatCompletions},
		{"openai-compatible", "mistral-7b", providermodels.ChatCompletions},

		// Unknown provider — falls back to chat completions
		{"unknown-provider", "some-model", providermodels.ChatCompletions},
	}

	for _, tc := range tests {
		got := providermodels.UpstreamAPI(tc.provider, tc.model)
		if got != tc.want {
			t.Errorf("UpstreamAPI(%q, %q) = %q, want %q", tc.provider, tc.model, got, tc.want)
		}
	}
}

func TestPredicates(t *testing.T) {
	if !providermodels.IsChatCompletions("alibaba", "qwen3.6-plus") {
		t.Error("IsChatCompletions(alibaba, qwen3.6-plus) should be true")
	}
	if providermodels.IsChatCompletions("github-copilot", "opaque") || providermodels.IsResponses("github-copilot", "opaque") {
		t.Error("Copilot protocol requires the account catalog")
	}
	if !providermodels.IsResponses("azure-openai", "gpt-4o") {
		t.Error("IsResponses(azure-openai, gpt-4o) should be true")
	}
}
