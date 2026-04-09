package main

import "time"

const (
	statusProcessing = "processing"
	statusCompleted  = "completed"
	statusFailed     = "failed"
	statusDeleted    = "deleted"
)

type Album struct {
	AlbumID     string `json:"album_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Owner       string `json:"owner"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type Photo struct {
	PhotoID   string `json:"photo_id"`
	AlbumID   string `json:"album_id"`
	Seq       int64  `json:"seq"`
	Status    string `json:"status"`
	URL       string `json:"url,omitempty"`
	S3Key     string `json:"-"`
	UploadID  string `json:"-"`
	CreatedAt string `json:"-"`
	UpdatedAt string `json:"-"`
}

type UploadedPart struct {
	PartNumber int32
	ETag       string
}

type PhotoAccepted struct {
	PhotoID string `json:"photo_id"`
	Seq     int64  `json:"seq"`
	Status  string `json:"status"`
}

type PhotoJob struct {
	AlbumID string `json:"album_id"`
	PhotoID string `json:"photo_id"`
}

type QueuedPhotoJob struct {
	Job           PhotoJob
	ReceiptHandle string
	DecodeErr     error
}

type RuntimeConfig struct {
	Mode              string
	Region            string
	Port              string
	DatabaseURL       string
	PhotosBucket      string
	PhotoQueueURL     string
	PresignTTL        time.Duration
	WorkerBatchSize   int32
	WorkerWaitSeconds int32
}
