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
	},
	{
		ID:      "openai",
		Name:    "OpenAI",
		BaseURL: "https://api.openai.com/v1",
		Docs:    "https://platform.openai.com/docs/api-reference",
	},
	{
		ID:      "openrouter",
		Name:    "OpenRouter",
		BaseURL: "https://openrouter.ai/api/v1",
		Docs:    "https://openrouter.ai/docs",
	},
	{
		ID:           "ollama",
		Name:         "Ollama (local)",
		BaseURL:      "http://localhost:11434/v1",
		Docs:         "https://github.com/ollama/ollama/blob/main/docs/openai.md",
		KeyOptional:  true,
		DefaultModel: "qwen3",
	},
	{
		ID:          "lmstudio",
		Name:        "LM Studio (local)",
		BaseURL:     "http://localhost:1234/v1",
		Docs:        "https://lmstudio.ai/docs/app/api",
		KeyOptional: true,
	},
	{
		ID:      "groq",
		Name:    "Groq",
		BaseURL: "https://api.groq.com/openai/v1",
		Docs:    "https://console.groq.com/docs/openai",
	},
	{
		ID:      "deepseek",
		Name:    "DeepSeek",
		BaseURL: "https://api.deepseek.com/v1",
		Docs:    "https://api-docs.deepseek.com",
	},
	{
		ID:      "together",
		Name:    "Together",
		BaseURL: "https://api.together.xyz/v1",
		Docs:    "https://docs.together.ai/docs/openai-api-compatibility",
	},
}

// ProviderPresets mengembalikan salinan katalog (urut tetap).
func ProviderPresets() []ProviderPreset {
	out := make([]ProviderPreset, len(providerPresets))
	copy(out, providerPresets)
	return out
}
