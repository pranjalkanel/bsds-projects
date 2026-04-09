package main

import (
	"context"
	"log"
	"sync"
	"time"
)

type Worker struct {
	store       Store
	storage     PhotoStorage
	queue       PhotoQueue
	batchSize   int32
	waitSeconds int32
}

func NewWorker(store Store, storage PhotoStorage, queue PhotoQueue, batchSize int32, waitSeconds int32) *Worker {
	if batchSize <= 0 || batchSize > 10 {
		batchSize = defaultWorkerBatchSize
	}
	if waitSeconds <= 0 || waitSeconds > 20 {
		waitSeconds = defaultWorkerWaitSeconds
	}
	return &Worker{store: store, storage: storage, queue: queue, batchSize: batchSize, waitSeconds: waitSeconds}
}

func (w *Worker) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		jobs, err := w.queue.ReceivePhotoJobs(ctx, w.batchSize, w.waitSeconds)
		if err != nil {
			log.Printf("receive photo jobs failed: %v", err)
			time.Sleep(1 * time.Second)
			continue
		}

		var wg sync.WaitGroup
		for _, queued := range jobs {
			if queued.DecodeErr != nil {
				log.Printf("dropping invalid photo job receipt_handle=%s err=%v", queued.ReceiptHandle, queued.DecodeErr)
				_ = w.queue.DeletePhotoJob(ctx, queued.ReceiptHandle)
				continue
			}
			wg.Add(1)
			go func(q QueuedPhotoJob) {
				defer wg.Done()
				if err := w.process(ctx, q.Job); err != nil {
					log.Printf("process photo job failed album_id=%s photo_id=%s err=%v", q.Job.AlbumID, q.Job.PhotoID, err)
					return
				}
				if err := w.queue.DeletePhotoJob(ctx, q.ReceiptHandle); err != nil {
					log.Printf("delete photo job failed receipt_handle=%s err=%v", q.ReceiptHandle, err)
				}
			}(queued)
		}
		wg.Wait()
	}
}

func (w *Worker) process(ctx context.Context, job PhotoJob) error {
	if job.AlbumID == "" || job.PhotoID == "" {
		return nil
	}

	photo, ok, err := w.store.GetPhoto(ctx, job.AlbumID, job.PhotoID)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if photo.Status != statusProcessing {
		return nil
	}

	return w.store.MarkPhotoCompleted(ctx, job.AlbumID, job.PhotoID)
}
