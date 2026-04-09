package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultRegion            = "us-west-2"
	defaultPort              = "8080"
	defaultPresignTTLSeconds = 86400
)

func loadRuntimeConfig() RuntimeConfig {
	return RuntimeConfig{
		Region:       getenv("AWS_REGION", getenv("AWS_DEFAULT_REGION", defaultRegion)),
		Port:         strings.TrimPrefix(getenv("PORT", defaultPort), ":"),
		DatabaseURL:  os.Getenv("DATABASE_URL"),
		PhotosBucket: os.Getenv("PHOTOS_BUCKET"),
		PresignTTL:   time.Duration(getenvInt("PRESIGN_TTL_SECONDS", defaultPresignTTLSeconds)) * time.Second,
	}
}

func (c RuntimeConfig) validate() error {
	missing := make([]string, 0, 2)
	if c.DatabaseURL == "" {
		missing = append(missing, "DATABASE_URL")
	}
	if c.PhotosBucket == "" {
		missing = append(missing, "PHOTOS_BUCKET")
	}
	if len(missing) > 0 {
		return configError("missing required environment variables: " + strings.Join(missing, ", "))
	}
	return nil
}

type configError string

func (e configError) Error() string {
	return string(e)
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getenvInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(v)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}
