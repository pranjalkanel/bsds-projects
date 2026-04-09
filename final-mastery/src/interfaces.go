package main

import (
	"context"
	"io"
)

type Store interface {
	PutAlbum(ctx context.Context, album Album) error
	GetAlbum(ctx context.Context, albumID string) (Album, bool, error)
	ListAlbums(ctx context.Context) ([]Album, error)
	NextPhotoSeq(ctx context.Context, albumID string) (int64, error)
	PutPhotoProcessing(ctx context.Context, photo Photo) error
	SetPhotoUploadID(ctx context.Context, albumID, photoID, uploadID string) (bool, error)
	LookupPhoto(ctx context.Context, albumID, photoID string) (Photo, bool, error)
	GetPhoto(ctx context.Context, albumID, photoID string) (Photo, bool, error)
	MarkPhotoCompleted(ctx context.Context, albumID, photoID string) error
	MarkPhotoFailed(ctx context.Context, albumID, photoID, reason string) error
	MarkPhotoDeleted(ctx context.Context, albumID, photoID string) (Photo, bool, error)
	DeletePhotoRecord(ctx context.Context, albumID, photoID string) error
}

type PhotoStorage interface {
	Upload(ctx context.Context, key string, body io.Reader, contentType string) error
	StartMultipartUpload(ctx context.Context, key, contentType string) (string, error)
	UploadMultipartPart(ctx context.Context, key, uploadID string, partNumber int32, body io.ReadSeeker) (UploadedPart, error)
	CompleteMultipartUpload(ctx context.Context, key, uploadID string, parts []UploadedPart) error
	AbortMultipartUpload(ctx context.Context, key, uploadID string) error
	Delete(ctx context.Context, key string) error
	PresignGet(ctx context.Context, key string) (string, error)
	Exists(ctx context.Context, key string) (bool, error)
}

type PhotoQueue interface {
	SendPhotoJob(ctx context.Context, job PhotoJob) error
	ReceivePhotoJobs(ctx context.Context, maxMessages int32, waitSeconds int32) ([]QueuedPhotoJob, error)
	DeletePhotoJob(ctx context.Context, receiptHandle string) error
}
