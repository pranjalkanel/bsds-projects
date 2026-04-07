package main

import (
	"context"
	"errors"
	"log"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/gin-gonic/gin"
)

func main() {
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	gin.SetMode(gin.ReleaseMode)

	cfg := loadRuntimeConfig()
	if err := cfg.validate(); err != nil {
		log.Fatal(err)
	}

	awsCfg, err := config.LoadDefaultConfig(context.Background(), config.WithRegion(cfg.Region))
	if err != nil {
		log.Fatalf("failed to load AWS config: %v", err)
	}

	ddbClient := dynamodb.NewFromConfig(awsCfg)
	s3Client := s3.NewFromConfig(awsCfg)
	sqsClient := sqs.NewFromConfig(awsCfg)

	store := NewDynamoStore(ddbClient, cfg.AlbumsTable, cfg.PhotosTable)
	storage := NewS3PhotoStorage(s3Client, cfg.PhotosBucket, cfg.PresignTTL)
	queue := NewSQSPhotoQueue(sqsClient, cfg.PhotoQueueURL)

	switch cfg.Mode {
	case "worker":
		log.Printf("album-store worker starting queue_url=%s batch_size=%d wait_seconds=%d", cfg.PhotoQueueURL, cfg.WorkerBatchSize, cfg.WorkerWaitSeconds)
		worker := NewWorker(store, storage, queue, cfg.WorkerBatchSize, cfg.WorkerWaitSeconds)
		if err := worker.Run(context.Background()); err != nil && !errors.Is(err, context.Canceled) {
			log.Fatalf("worker stopped: %v", err)
		}
	default:
		app := NewApp(store, storage, queue)
		addr := ":" + cfg.Port
		log.Printf("album-store api starting addr=%s albums_table=%s photos_table=%s bucket=%s", addr, cfg.AlbumsTable, cfg.PhotosTable, cfg.PhotosBucket)
		if err := app.Router().Run(addr); err != nil {
			log.Fatalf("server failed: %v", err)
		}
	}
}
