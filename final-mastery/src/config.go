package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultMode              = "api"
	defaultRegion            = "us-west-2"
	defaultPort              = "8080"
	defaultPresignTTLSeconds = 86400
	defaultWorkerBatchSize   = 10
	defaultWorkerWaitSeconds = 20
)

func loadRuntimeConfig() RuntimeConfig {
	return RuntimeConfig{
		Mode:              strings.ToLower(getenv("MODE", defaultMode)),
		Region:            getenv("AWS_REGION", getenv("AWS_DEFAULT_REGION", defaultRegion)),
		Port:              strings.TrimPrefix(getenv("PORT", defaultPort), ":"),
		AlbumsTable:       os.Getenv("ALBUMS_TABLE"),
		PhotosTable:       os.Getenv("PHOTOS_TABLE"),
		PhotosBucket:      os.Getenv("PHOTOS_BUCKET"),
		PhotoQueueURL:     os.Getenv("PHOTO_QUEUE_URL"),
		PresignTTL:        time.Duration(getenvInt("PRESIGN_TTL_SECONDS", defaultPresignTTLSeconds)) * time.Second,
		WorkerBatchSize:   int32(getenvInt("WORKER_BATCH_SIZE", defaultWorkerBatchSize)),
		WorkerWaitSeconds: int32(getenvInt("WORKER_WAIT_SECONDS", defaultWorkerWaitSeconds)),
	}
}

func (c RuntimeConfig) validate() error {
	missing := make([]string, 0, 4)
	if c.AlbumsTable == "" {
		missing = append(missing, "ALBUMS_TABLE")
	}
	if c.PhotosTable == "" {
		missing = append(missing, "PHOTOS_TABLE")
	}
	if c.PhotosBucket == "" {
		missing = append(missing, "PHOTOS_BUCKET")
	}
	if c.PhotoQueueURL == "" {
		missing = append(missing, "PHOTO_QUEUE_URL")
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
