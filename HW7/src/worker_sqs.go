package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

// SQSOrder mirrors the Order payload sent via SNS/SQS so the worker can unmarshal it.
type SQSOrder struct {
	OrderID    string    `json:"order_id"`
	CustomerID int       `json:"customer_id"`
	Status     string    `json:"status"`
	Items      []Item    `json:"items"`
	CreatedAt  time.Time `json:"created_at"`
}

// startSQSProcessor runs a continuous poll loop against the given SQS queue URL.
// It uses the same paymentSemaphore / processPayment logic as the sync handler.
func startSQSProcessor(ctx context.Context, queueURL string) error {
	if queueURL == "" {
		return nil
	}

	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return err
	}
	client := sqs.NewFromConfig(cfg)

	workerCount := cap(paymentSemaphore)
	if workerCount <= 0 {
		workerCount = 1
	}

	maxBatchSize := int32(workerCount)
	if maxBatchSize > 10 {
		maxBatchSize = 10
	}
	if maxBatchSize < 1 {
		maxBatchSize = 1
	}

	// Keep job queue bounded so ReceiveMessage cannot outrun processing forever.
	jobs := make(chan types.Message, workerCount*2)
	for i := 0; i < workerCount; i++ {
		go runSQSWorker(ctx, client, queueURL, jobs, i+1)
	}

	log.Printf("sqs worker starting queue_url=%s workers=%d max_batch=%d", queueURL, workerCount, maxBatchSize)

	for {
		select {
		case <-ctx.Done():
			log.Println("sqs worker shutting down: context cancelled")
			close(jobs)
			return ctx.Err()
		default:
		}

		// Long poll for up to 20 seconds, up to 10 messages at a time.
		resp, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl:            &queueURL,
			MaxNumberOfMessages: maxBatchSize,
			WaitTimeSeconds:     20,
		})
		if err != nil {
			log.Printf("sqs receive error: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}

		if len(resp.Messages) == 0 {
			continue
		}

		log.Printf("sqs worker received messages count=%d", len(resp.Messages))

		for _, m := range resp.Messages {
			select {
			case jobs <- m:
			case <-ctx.Done():
				close(jobs)
				return ctx.Err()
			}
		}
	}
}

func runSQSWorker(ctx context.Context, client *sqs.Client, queueURL string, jobs <-chan types.Message, workerID int) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-jobs:
			if !ok {
				return
			}
			msgCopy := msg
			if err := handleSQSMessage(ctx, client, queueURL, &msgCopy); err != nil {
				log.Printf("sqs worker[%d] failed to handle message: %v", workerID, err)
			}
		}
	}
}

func handleSQSMessage(ctx context.Context, client *sqs.Client, queueURL string, msg *types.Message) error {
	if msg.Body == nil {
		return nil
	}

	order, err := parseSQSOrder(*msg.Body)
	if err != nil {
		log.Printf("sqs worker: failed to unmarshal order: %v", err)
		// Even if we can't parse, delete to avoid poison messages for this homework.
		return deleteSQSMessage(ctx, client, queueURL, msg)
	}

	start := time.Now()
	if err := processPayment(ctx, &Order{
		OrderID:    order.OrderID,
		CustomerID: order.CustomerID,
		Status:     order.Status,
		Items:      order.Items,
		CreatedAt:  order.CreatedAt,
	}); err != nil {
		log.Printf("sqs worker: payment failed order_id=%s err=%v", order.OrderID, err)
		return err
	}

	latency := time.Since(start)
	log.Printf("sqs worker: processed order order_id=%s customer_id=%d latency_ms=%d",
		order.OrderID, order.CustomerID, latency.Milliseconds())

	return deleteSQSMessage(ctx, client, queueURL, msg)
}

func deleteSQSMessage(ctx context.Context, client *sqs.Client, queueURL string, msg *types.Message) error {
	if msg.ReceiptHandle == nil {
		return nil
	}
	_, err := client.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl:      &queueURL,
		ReceiptHandle: msg.ReceiptHandle,
	})
	if err != nil {
		log.Printf("sqs worker: failed to delete message: %v", err)
	}
	return err
}

func parseSQSOrder(body string) (SQSOrder, error) {
	var direct SQSOrder
	if err := json.Unmarshal([]byte(body), &direct); err == nil {
		if direct.OrderID != "" || direct.CustomerID > 0 || len(direct.Items) > 0 {
			return direct, nil
		}
	}

	// When SNS->SQS raw delivery is disabled, SQS body is an SNS envelope
	// and the real payload lives in the Message field.
	var envelope struct {
		Message string `json:"Message"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		return SQSOrder{}, err
	}
	if envelope.Message == "" {
		return SQSOrder{}, errors.New("missing message field in SQS body")
	}

	var order SQSOrder
	if err := json.Unmarshal([]byte(envelope.Message), &order); err != nil {
		return SQSOrder{}, fmt.Errorf("failed to decode SNS message payload: %w", err)
	}

	return order, nil
}
