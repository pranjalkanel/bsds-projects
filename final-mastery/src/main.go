package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"time"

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

	httpClient := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        500,
			MaxIdleConnsPerHost: 500,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: 5 * time.Second,
			DialContext: (&net.Dialer{
				Timeout:   5 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
		},
	}

	ddbClient := dynamodb.NewFromConfig(awsCfg, func(o *dynamodb.Options) {
		o.HTTPClient = httpClient
	})
	s3Client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		o.HTTPClient = httpClient
	})
	sqsClient := sqs.NewFromConfig(awsCfg, func(o *sqs.Options) {
		o.HTTPClient = httpClient
	})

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
		log.Printf(
			"album-store api starting addr=%s albums_table=%s photos_table=%s bucket=%s queue_url=%s",
			addr,
			cfg.AlbumsTable,
			cfg.PhotosTable,
			cfg.PhotosBucket,
			cfg.PhotoQueueURL,
		)
		if err := app.Router().Run(addr); err != nil {
			log.Fatalf("server failed: %v", err)
		}
	}
}
