// Package modelconfig manages per-user LLM and embedding provider
// configurations. API keys are encrypted at rest and never returned.
package modelconfig

import "time"

// Model kinds.
const (
	KindChat      = "chat"
	KindEmbedding = "embedding"
)

// Providers.
const (
	ProviderDeepSeek         = "deepseek"
	ProviderOpenAICompatible = "openai_compatible"
	ProviderOpenCodeGo       = "opencode_go"
)

// DefaultDeepSeekBaseURL is used when provider=deepseek omits baseUrl.
const DefaultDeepSeekBaseURL = "https://api.deepseek.com/v1"

// DefaultOpenCodeGoBaseURL is used when provider=opencode_go omits baseUrl.
const DefaultOpenCodeGoBaseURL = "https://opencode.ai/inference/go/openai/v1"

// ModelConfig maps the model_configs table (docs/database.md 2.3).
type ModelConfig struct {
	ID           int64     `gorm:"column:id;primaryKey;autoIncrement"`
	UserID       int64     `gorm:"column:user_id;not null"`
	Name         string    `gorm:"column:name;type:varchar(64);not null"`
	Kind         string    `gorm:"column:kind;type:varchar(16);not null"`
	Provider     string    `gorm:"column:provider;type:varchar(32);not null"`
	BaseURL      string    `gorm:"column:base_url;type:varchar(255);not null"`
	Model        string    `gorm:"column:model;type:varchar(128);not null"`
	APIKeyCipher string    `gorm:"column:api_key_cipher;type:varbinary(1024);not null"`
	APIKeyLast4  string    `gorm:"column:api_key_last4;type:varchar(4);not null"`
	Dimensions   *int      `gorm:"column:dimensions;type:int unsigned"`
	Extra        []byte    `gorm:"column:extra;type:json"`
	IsDefault    bool      `gorm:"column:is_default;type:tinyint(1);not null"`
	CreatedAt    time.Time `gorm:"column:created_at;type:datetime(3);not null;autoCreateTime"`
	UpdatedAt    time.Time `gorm:"column:updated_at;type:datetime(3);not null;autoUpdateTime"`
}

// TableName returns the explicit table name.
func (ModelConfig) TableName() string { return "model_configs" }
