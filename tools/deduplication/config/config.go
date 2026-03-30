package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	StorageGranularity string `yaml:"storage_granularity"`
	ChunkingMethod     string `yaml:"chunking_method"`
	ChunkSize          int    `yaml:"chunk_size"`

	ContainerDataSize int `yaml:"container_data_size"`
	MetaReservedSize  int `yaml:"meta_reserved_size"`

	// === 缓存设置 ===
	CacheSize      int `yaml:"cache_size"`       // 容器缓存数量
	BlockCacheSize int `yaml:"block_cache_size"` // 块缓存数量

	// === 存储模式设置 ===
	SingleFileMode bool `yaml:"single_file_mode"` // true: 单文件合并存储, false: 多文件独立存储

	PersistData       bool   `yaml:"persist_data"`
	LoadPreviousIndex bool   `yaml:"load_previous_index"`
	StoragePath       string `yaml:"storage_path"`
	MetaPath          string `yaml:"meta_path"`
	RecipePath        string `yaml:"recipe_path"`
}

func LoadConfigFromFile(path string) (Config, error) {
	var cfg Config
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return cfg, fmt.Errorf("config file not found: %s", path)
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return cfg, fmt.Errorf("failed to read config: %v", err)
	}
	if err := yaml.Unmarshal(bytes, &cfg); err != nil {
		return cfg, fmt.Errorf("failed to parse yaml: %v", err)
	}
	return cfg, nil
}
