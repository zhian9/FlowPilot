package modelconfig

// CreateRequest is the body of POST /model-configs.
type CreateRequest struct {
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`
	Provider   string  `json:"provider"`
	BaseURL    *string `json:"baseUrl"`
	Model      string  `json:"model"`
	APIKey     string  `json:"apiKey"`
	Dimensions *int    `json:"dimensions"`
	IsDefault  bool    `json:"isDefault"`
}

// UpdateRequest is the body of PATCH /model-configs/{id}. Absent or null
// fields (including apiKey) leave the stored value unchanged.
type UpdateRequest struct {
	Name       *string `json:"name"`
	Provider   *string `json:"provider"`
	BaseURL    *string `json:"baseUrl"`
	Model      *string `json:"model"`
	APIKey     *string `json:"apiKey"`
	Dimensions *int    `json:"dimensions"`
	IsDefault  *bool   `json:"isDefault"`
}

// ModelConfigDTO is the API representation of a model config (OpenAPI
// ModelConfig schema). It never contains the plaintext API key.
type ModelConfigDTO struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	Provider     string `json:"provider"`
	BaseURL      string `json:"baseUrl"`
	Model        string `json:"model"`
	APIKeyMasked string `json:"apiKeyMasked"`
	APIKeyLast4  string `json:"apiKeyLast4"`
	Dimensions   *int   `json:"dimensions"`
	IsDefault    bool   `json:"isDefault"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

// TestResult is the body of POST /model-configs/{id}/test (OpenAPI
// ModelConfigTestResult schema).
type TestResult struct {
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	Model     string `json:"model,omitempty"`
	Error     string `json:"error,omitempty"`
}
