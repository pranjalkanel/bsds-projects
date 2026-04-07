package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

type SQSPhotoQueue struct {
	client   *sqs.Client
	queueURL string
}

func NewSQSPhotoQueue(client *sqs.Client, queueURL string) *SQSPhotoQueue {
	return &SQSPhotoQueue{client: client, queueURL: queueURL}
}

func (q *SQSPhotoQueue) SendPhotoJob(ctx context.Context, job PhotoJob) error {
	body, err := json.Marshal(job)
	if err != nil {
		return err
	}
	_, err = q.client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:    aws.String(q.queueURL),
		MessageBody: aws.String(string(body)),
	})
	return err
}

func (q *SQSPhotoQueue) ReceivePhotoJobs(ctx context.Context, maxMessages int32, waitSeconds int32) ([]QueuedPhotoJob, error) {
	out, err := q.client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(q.queueURL),
		MaxNumberOfMessages: maxMessages,
		WaitTimeSeconds:     waitSeconds,
	})
	if err != nil {
		return nil, err
	}

	jobs := make([]QueuedPhotoJob, 0, len(out.Messages))
	for _, msg := range out.Messages {
		if msg.ReceiptHandle == nil || *msg.ReceiptHandle == "" {
			continue
		}

		queued := QueuedPhotoJob{ReceiptHandle: *msg.ReceiptHandle}
		if msg.Body == nil {
			queued.DecodeErr = errors.New("missing message body")
			jobs = append(jobs, queued)
			continue
		}
		if err := json.Unmarshal([]byte(*msg.Body), &queued.Job); err != nil {
			queued.DecodeErr = err
		}
		jobs = append(jobs, queued)
	}

	return jobs, nil
}

func (q *SQSPhotoQueue) DeletePhotoJob(ctx context.Context, receiptHandle string) error {
	_, err := q.client.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl:      aws.String(q.queueURL),
		ReceiptHandle: aws.String(receiptHandle),
	})
	return err
}
