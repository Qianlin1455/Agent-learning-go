package minicall

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	BaseURL string
	APIKey  string
	Model   string
}

func LoadConfigFromEnv() (Config, error) {
	cfg := Config{
		BaseURL: strings.TrimRight(os.Getenv("LLM_BASE_URL"), "/"),
		APIKey:  os.Getenv("LLM_API_KEY"),
		Model:   os.Getenv("LLM_MODEL"),
	}

	if cfg.BaseURL == "" || cfg.APIKey == "" || cfg.Model == "" {
		return Config{}, fmt.Errorf("环境变量不完整")
	}
	return cfg, nil
}
