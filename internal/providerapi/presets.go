package providerapi

// Preset provider (BYO): katalog endpoint populer yang dikompilasi ke
// binary — satu klik di Settings mengisi form tambah. Tidak membawa
// key; user memasukkan miliknya sendiri.

// ProviderPreset satu cetak biru endpoint.
type ProviderPreset struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	BaseURL      string `json:"baseUrl"`
	Docs         string `json:"docs,omitempty"`
	DefaultModel string `json:"defaultModel,omitempty"` // prefiks isi form, user bisa ganti
	Description  string `json:"description,omitempty"`  // teks kartu opt-in
	// KeyOptional menandai server lokal tanpa auth.
	KeyOptional bool `json:"keyOptional,omitempty"`
}

// providerPresets katalog tetap. Anthropic memakai endpoint
// kompatibilitas OpenAI SDK (Bearer auth) — bukan /v1/messages native.
var providerPresets = []ProviderPreset{
	{
		ID:           "anthropic",
		Name:         "Anthropic",
		BaseURL:      "https://api.anthropic.com/v1",
		Docs:         "https://docs.anthropic.com/en/api/compatibility",
		DefaultModel: "claude-sonnet-4-5",
		Description:  "Claude — via the OpenAI-compatibility endpoint (Bearer key).",
	},
	{
		ID:          "openai",
		Name:        "OpenAI",
		BaseURL:     "https://api.openai.com/v1",
		Docs:        "https://platform.openai.com/docs/api-reference",
		Description: "GPT models from the source.",
	},
	{
		ID:           "gemini",
		Name:         "Google Gemini",
		BaseURL:      "https://generativelanguage.googleapis.com/v1beta/openai",
		Docs:         "https://ai.google.dev/gemini-api/docs/openai",
		DefaultModel: "gemini-2.5-pro",
		Description:  "Gemini via Google's OpenAI-compatible endpoint.",
	},
	{
		ID:           "xai",
		Name:         "xAI Grok",
		BaseURL:      "https://api.x.ai/v1",
		Docs:         "https://docs.x.ai",
		DefaultModel: "grok-4",
		Description:  "Grok models, OpenAI-compatible.",
	},
	{
		ID:           "mistral",
		Name:         "Mistral",
		BaseURL:      "https://api.mistral.ai/v1",
		Docs:         "https://docs.mistral.ai",
		DefaultModel: "mistral-large-latest",
		Description:  "Mistral Large & friends, natively OpenAI-compatible.",
	},
	{
		ID:          "openrouter",
		Name:        "OpenRouter",
		BaseURL:     "https://openrouter.ai/api/v1",
		Docs:        "https://openrouter.ai/docs",
		Description: "One key, hundreds of models (including free ones).",
	},
	{
		ID:          "groq",
		Name:        "Groq",
		BaseURL:     "https://api.groq.com/openai/v1",
		Docs:        "https://console.groq.com/docs/openai",
		Description: "Very fast inference for open models.",
	},
	{
		ID:          "deepseek",
		Name:        "DeepSeek",
		BaseURL:     "https://api.deepseek.com/v1",
		Docs:        "https://api-docs.deepseek.com",
		Description: "DeepSeek chat/reasoner models.",
	},
	{
		ID:          "together",
		Name:        "Together",
		BaseURL:     "https://api.together.xyz/v1",
		Docs:        "https://docs.together.ai/docs/openai-api-compatibility",
		Description: "Open models on managed infra.",
	},
	{
		ID:           "ollama",
		Name:         "Ollama (local)",
		BaseURL:      "http://localhost:11434/v1",
		Docs:         "https://github.com/ollama/ollama/blob/main/docs/openai.md",
		KeyOptional:  true,
		DefaultModel: "qwen3",
		Description:  "Local models — no key needed, runs on your machine.",
	},
	{
		ID:          "lmstudio",
		Name:        "LM Studio (local)",
		BaseURL:     "http://localhost:1234/v1",
		Docs:        "https://lmstudio.ai/docs/app/api",
		KeyOptional: true,
		Description: "Local GGUF models with an OpenAI-compatible server.",
	},
}

// ProviderPresets mengembalikan salinan katalog (urut tetap).
func ProviderPresets() []ProviderPreset {
	out := make([]ProviderPreset, len(providerPresets))
	copy(out, providerPresets)
	return out
}
