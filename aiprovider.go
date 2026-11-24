package main

// aiprovider.go — the AI provider layer: where the prompt goes and how the
// answer comes back.
//
// The client shipped with a local ollama server, which is the right default:
// a database tool should not require an account. A cloud provider is for the
// user who wants a stronger model, so this adds the two protocols that cover
// essentially every hosted option:
//
//	openai    POST {base}/chat/completions   (OpenAI, Azure, DeepSeek, Moonshot,
//	                                       SiliconFlow, OpenRouter, Ollama's
//	                                       OpenAI-compatible endpoint, vLLM)
//	anthropic POST {base}/v1/messages        (Claude)
//
// The API key NEVER lives in the settings file: it goes to the OS secret
// store under the profile's name, like the database and SSH passwords.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// aiProviderKind names a provider.
type aiProviderKind string

const (
	aiProviderOllama    aiProviderKind = "ollama"
	aiProviderOpenAI    aiProviderKind = "openai"
	aiProviderAnthropic aiProviderKind = "anthropic"
)

// aiProviderChoices is the provider list for the settings dialog.
func aiProviderChoices() []aiProviderKind {
	return []aiProviderKind{aiProviderOllama, aiProviderOpenAI, aiProviderAnthropic}
}

// aiProviderLabel names a provider for the UI.
func aiProviderLabel(k aiProviderKind) string {
	switch k {
	case aiProviderOpenAI:
		return tr("OpenAI 兼容（云端）")
	case aiProviderAnthropic:
		return tr("Anthropic（Claude）")
	}
	return tr("本地 ollama")
}

// providerNames renders the provider list as the strings the Select binds.
func providerNames(kinds []aiProviderKind) []string {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = string(k)
	}
	return out
}

// aiProviderNeedsKey reports whether the provider authenticates. The local
// server does not.
func aiProviderNeedsKey(k aiProviderKind) bool {
	return k == aiProviderOpenAI || k == aiProviderAnthropic
}

// aiDefaultBaseURL is the endpoint a provider uses when the user names none.
func aiDefaultBaseURL(k aiProviderKind) string {
	switch k {
	case aiProviderOpenAI:
		return "https://api.openai.com/v1"
	case aiProviderAnthropic:
		return "https://api.anthropic.com/v1"
	}
	return "http://127.0.0.1:11434"
}

// aiEndpointFor renders the request URL for a provider.
func aiEndpointFor(k aiProviderKind, base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = aiDefaultBaseURL(k)
	}
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		base = "https://" + base
	}
	switch k {
	case aiProviderOpenAI:
		if strings.HasSuffix(base, "/chat/completions") {
			return base
		}
		return base + "/chat/completions"
	case aiProviderAnthropic:
		if strings.HasSuffix(base, "/messages") {
			return base
		}
		return base + "/messages"
	}
	return base + "/api/generate"
}

// aiRequestBody builds the provider's request body.
//
// The two cloud protocols differ in more than the URL: OpenAI sends a list
// of messages and takes the answer from choices[0].message.content, while
// Anthropic separates the system prompt from the user turn and answers in
// content[0].text. Getting either shape wrong shows up as an opaque 400, so
// the bodies are built explicitly.
func aiRequestBody(k aiProviderKind, model, prompt string) ([]byte, error) {
	switch k {
	case aiProviderOpenAI:
		return json.Marshal(map[string]any{
			"model": model,
			"messages": []map[string]string{
				{"role": "user", "content": prompt},
			},
			"stream": false,
		})
	case aiProviderAnthropic:
		return json.Marshal(map[string]any{
			"model": model,
			// Anthropic takes the instruction as its own field, not as a
			// chat turn.
			"system": aiSystemInstruction,
			"messages": []map[string]string{
				{"role": "user", "content": prompt},
			},
			"max_tokens": 1024,
		})
	default:
		return json.Marshal(map[string]any{
			"model":  model,
			"prompt": prompt,
			"stream": false,
			"raw":    false,
		})
	}
}

// aiSystemInstruction is the instruction both cloud providers get. The local
// one is baked into the prompt instead, because ollama's /api/generate takes
// a single prompt.
const aiSystemInstruction = "You are a SQL expert. Answer with ONE SQL statement and nothing else: no prose, no markdown fences, no explanation."

// aiApplyAuth sets the provider's authentication header. An empty key means
// no header — some OpenAI-compatible endpoints (a local vLLM, Ollama's
// compatibility endpoint) need none.
func aiApplyAuth(req *http.Request, k aiProviderKind, key string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	switch k {
	case aiProviderOpenAI:
		req.Header.Set("Authorization", "Bearer "+key)
	case aiProviderAnthropic:
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
	}
}

// aiUsageWire is the union of the usage fields the three protocols report.
// Unmarshalling one struct for all of them is simpler than three bespoke
// shapes, and the provider kind decides which fields to READ — a field that
// does not exist simply stays zero.
type aiUsageWire struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	InputTokens      int `json:"input_tokens"`
	OutputTokens     int `json:"output_tokens"`
	CacheReadTokens  int `json:"cache_read_input_tokens"`
	CacheWriteTokens int `json:"cache_creation_input_tokens"`
	Details          struct {
		CachedTokens int `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

// aiUsageFromWire maps the protocol's fields onto ours. OpenAI reports
// cached input INSIDE prompt_tokens, so it counts as a subset, not an extra:
// showing it separately must not inflate the input total.
func aiUsageFromWire(k aiProviderKind, w aiUsageWire) aiUsage {
	switch k {
	case aiProviderOpenAI:
		return aiUsage{
			Input:     w.PromptTokens,
			Output:    w.CompletionTokens,
			CacheRead: w.Details.CachedTokens,
		}
	case aiProviderAnthropic:
		return aiUsage{
			Input:      w.InputTokens,
			Output:     w.OutputTokens,
			CacheRead:  w.CacheReadTokens,
			CacheWrite: w.CacheWriteTokens,
		}
	}
	// The local runtime reports no usage; zero stays invisible in the UI.
	return aiUsage{}
}

// aiParseResponse extracts the model's text and its reported token usage.
func aiParseResponse(k aiProviderKind, body []byte) (string, aiUsage, error) {
	switch k {
	case aiProviderOpenAI:
		var out struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
			Usage aiUsageWire `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return "", aiUsage{}, err
		}
		if out.Error.Message != "" {
			return "", aiUsage{}, fmt.Errorf("%s", out.Error.Message)
		}
		if len(out.Choices) == 0 {
			return "", aiUsage{}, fmt.Errorf("AI 服务没有返回候选结果")
		}
		return out.Choices[0].Message.Content, aiUsageFromWire(k, out.Usage), nil
	case aiProviderAnthropic:
		var out struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			Usage aiUsageWire `json:"usage"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return "", aiUsage{}, err
		}
		if out.Error.Message != "" {
			return "", aiUsage{}, fmt.Errorf("%s", out.Error.Message)
		}
		if len(out.Content) == 0 {
			return "", aiUsage{}, fmt.Errorf("AI 服务没有返回内容")
		}
		return out.Content[0].Text, aiUsageFromWire(k, out.Usage), nil
	default:
		var out struct {
			Response string `json:"response"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return "", aiUsage{}, err
		}
		return out.Response, aiUsage{}, nil
	}
}

// readAllLimited reads at most a couple of megabytes: an answer is a SQL
// statement, and a provider that streams an error page should not be able to
// exhaust memory.
func readAllLimited(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, 2<<20))
}

// aiAPIError is a provider error that carries its HTTP status. The typed
// status is what makes automatic retry possible: a 429 (rate limit) or a 5xx
// is worth retrying, a 400 (bad request or key) is not — and a formatted
// string cannot tell them apart.
type aiAPIError struct {
	Status int
	Msg    string
}

func (e *aiAPIError) Error() string { return e.Msg }

// aiGenerateWith calls one provider once and returns the SQL it produced.
//
// The provider's answer goes through the same extraction as the local one:
// models add prose and fences regardless of the instruction, so the SQL is
// lifted out of the text rather than trusted.
func aiGenerateWith(ctx context.Context, k aiProviderKind, base, model, apiKey, prompt string, timeout time.Duration) (aiGenerateResult, error) {
	endpoint := aiEndpointFor(k, base)
	body, err := aiRequestBody(k, model, prompt)
	if err != nil {
		return aiGenerateResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return aiGenerateResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	aiApplyAuth(req, k, apiKey)

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return aiGenerateResult{}, fmt.Errorf("无法连接 AI 服务 %s：%w", endpoint, err)
	}
	defer resp.Body.Close()
	raw, err := readAllLimited(resp.Body)
	if err != nil {
		return aiGenerateResult{}, err
	}
	if resp.StatusCode != http.StatusOK {
		// The body carries the provider's own explanation; showing it beats a
		// bare status code. The status travels on the typed error so the
		// caller can retry only what is safe to retry.
		return aiGenerateResult{}, &aiAPIError{
			Status: resp.StatusCode,
			Msg:    fmt.Sprintf("AI 服务返回 %d：%s", resp.StatusCode, firstLine(string(raw))),
		}
	}
	text, usage, err := aiParseResponse(k, raw)
	if err != nil {
		return aiGenerateResult{}, err
	}
	return aiGenerateResult{SQL: aiExtractSQL(text), Response: text, Usage: usage}, nil
}
