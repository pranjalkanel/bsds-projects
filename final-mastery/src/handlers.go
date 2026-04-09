package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	pipelinedUploadThresholdBytes int64 = 64 * 1024 * 1024
	largeMultipartPartSizeBytes   int64 = 8 * 1024 * 1024
	perUploadMultipartWorkers           = 6
	maxGlobalMultipartPartUploads       = 32
)

func (a *App) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (a *App) putAlbum(c *gin.Context) {
	albumID := c.Param("album_id")
	var album Album
	if err := c.ShouldBindJSON(&album); err != nil {
		writeError(c, http.StatusBadRequest, "invalid request")
		return
	}
	if album.AlbumID == "" {
		album.AlbumID = albumID
	}
	if album.AlbumID != albumID {
		writeError(c, http.StatusBadRequest, "album_id mismatch")
		return
	}

	if err := a.store.PutAlbum(c.Request.Context(), album); err != nil {
		log.Printf("put album failed album_id=%s err=%v %s", albumID, err, a.store.PoolStats())
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}

	c.JSON(http.StatusOK, album)
}

func (a *App) getAlbum(c *gin.Context) {
	albumID := c.Param("album_id")
	album, ok, err := a.store.GetAlbum(c.Request.Context(), albumID)
	if err != nil {
		log.Printf("get album failed album_id=%s err=%v", albumID, err)
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}
	if !ok {
		writeError(c, http.StatusNotFound, "not found")
		return
	}
	c.JSON(http.StatusOK, album)
}

func (a *App) listAlbums(c *gin.Context) {
	albums, err := a.store.ListAlbums(c.Request.Context())
	if err != nil {
		log.Printf("list albums failed err=%v", err)
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}
	c.JSON(http.StatusOK, albums)
}

func (a *App) uploadPhoto(c *gin.Context) {
	albumID := c.Param("album_id")

	body, contentType, err := findPhotoPart(c.Request)
	if err != nil {
		writeError(c, http.StatusBadRequest, "invalid request")
		return
	}

	defer body.Close()

	photoID, err := newUUID()
	if err != nil {
		log.Printf("generate photo id failed: %v", err)
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}

	tSeqStart := time.Now()
	seq, err := a.store.NextPhotoSeq(c.Request.Context(), albumID)
	if err != nil {
		log.Printf("next photo seq failed album_id=%s err=%v %s", albumID, err, a.store.PoolStats())
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}
	tSeqEnd := time.Now()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	key := photoObjectKey(albumID, photoID)
	photo := Photo{
		PhotoID:   photoID,
		AlbumID:   albumID,
		Seq:       seq,
		Status:    statusProcessing,
		S3Key:     key,
		CreatedAt: now,
		UpdatedAt: now,
	}

	if err := a.store.PutPhotoProcessing(c.Request.Context(), photo); err != nil {
		log.Printf("put processing photo failed album_id=%s photo_id=%s err=%v %s", albumID, photoID, err, a.store.PoolStats())
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}
	tInsertEnd := time.Now()

	if !shouldPipelineUpload(c.Request.ContentLength) {
		data, err := io.ReadAll(body)
		if err != nil {
			log.Printf("read photo body failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
			_ = a.store.MarkPhotoFailed(context.Background(), albumID, photoID, "upload failed")
			writeError(c, http.StatusBadRequest, "invalid request")
			return
		}

		log.Printf("sync_timing photo_id=%s seq_ms=%d insert_ms=%d read_bytes=%d",
			photoID, tSeqEnd.Sub(tSeqStart).Milliseconds(), tInsertEnd.Sub(tSeqEnd).Milliseconds(), len(data))

		c.JSON(http.StatusAccepted, PhotoAccepted{PhotoID: photoID, Seq: seq, Status: statusProcessing})

		a.wg.Add(1)
		go a.uploadAndComplete(albumID, photoID, key, contentType, data)
		return
	}

	reader, writer := io.Pipe()

	a.wg.Add(1)
	go a.processLargeUploadStream(albumID, photoID, key, contentType, reader)

	if _, err := io.Copy(writer, body); err != nil {
		_ = writer.CloseWithError(err)
		log.Printf("stream request to uploader failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		_ = a.store.MarkPhotoFailed(context.Background(), albumID, photoID, "upload failed")
		writeError(c, http.StatusBadRequest, "invalid request")
		return
	}
	if err := writer.Close(); err != nil {
		log.Printf("close upload writer failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		_ = a.store.MarkPhotoFailed(context.Background(), albumID, photoID, "upload failed")
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}

	c.JSON(http.StatusAccepted, PhotoAccepted{PhotoID: photoID, Seq: seq, Status: statusProcessing})
}

func shouldPipelineUpload(contentLength int64) bool {
	return contentLength < 0 || contentLength >= pipelinedUploadThresholdBytes
}

func (a *App) uploadAndComplete(albumID, photoID, key, contentType string, data []byte) {
	defer a.wg.Done()
	ctx := context.Background()

	t0 := time.Now()
	if err := a.storage.PutDirect(ctx, key, data, contentType); err != nil {
		log.Printf("async s3 upload failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		a.asyncMarkPhotoFailedUnlessDeleted(ctx, albumID, photoID, "upload failed")
		return
	}
	t1 := time.Now()

	updated, err := a.asyncStore.MarkPhotoCompleted(ctx, albumID, photoID)
	t2 := time.Now()
	if err != nil {
		log.Printf("mark completed failed album_id=%s photo_id=%s err=%v %s", albumID, photoID, err, a.asyncStore.PoolStats())
		return
	}
	if !updated {
		_ = a.storage.Delete(ctx, key)
	}

	log.Printf("upload_timing photo_id=%s size=%d s3_upload=%dms db_complete=%dms total=%dms",
		photoID, len(data), t1.Sub(t0).Milliseconds(), t2.Sub(t1).Milliseconds(), t2.Sub(t0).Milliseconds())
}

func (a *App) processLargeUploadStream(albumID, photoID, key, contentType string, body *io.PipeReader) {
	defer a.wg.Done()
	defer body.Close()

	ctx := context.Background()

	uploadID, err := a.storage.StartMultipartUpload(ctx, key, contentType)
	if err != nil {
		log.Printf("start multipart upload failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		a.asyncMarkPhotoFailedUnlessDeleted(ctx, albumID, photoID, "upload failed")
		return
	}

	updated, err := a.asyncStore.SetPhotoUploadID(ctx, albumID, photoID, uploadID)
	if err != nil {
		log.Printf("persist upload id failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		_ = a.storage.AbortMultipartUpload(ctx, key, uploadID)
		a.asyncMarkPhotoFailedUnlessDeleted(ctx, albumID, photoID, "upload failed")
		return
	}
	if !updated {
		_ = a.storage.AbortMultipartUpload(ctx, key, uploadID)
		return
	}

	parts, err := a.uploadMultipartParts(ctx, key, uploadID, body)
	if err != nil {
		if !isMultipartUploadGone(err) {
			log.Printf("multipart part upload failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		}
		_ = a.storage.AbortMultipartUpload(ctx, key, uploadID)
		a.asyncMarkPhotoFailedUnlessDeleted(ctx, albumID, photoID, "upload failed")
		return
	}

	latest, ok, err := a.asyncStore.LookupPhoto(ctx, albumID, photoID)
	if err != nil {
		log.Printf("lookup before multipart completion failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		_ = a.storage.AbortMultipartUpload(ctx, key, uploadID)
		a.asyncMarkPhotoFailedUnlessDeleted(ctx, albumID, photoID, "upload failed")
		return
	}
	if !ok || latest.Status == statusDeleted {
		_ = a.storage.AbortMultipartUpload(ctx, key, uploadID)
		return
	}

	if err := a.storage.CompleteMultipartUpload(ctx, key, uploadID, parts); err != nil {
		latest, ok, lookupErr := a.asyncStore.LookupPhoto(ctx, albumID, photoID)
		if lookupErr == nil && (!ok || latest.Status == statusDeleted) && isMultipartUploadGone(err) {
			return
		}
		log.Printf("complete multipart upload failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		_ = a.storage.AbortMultipartUpload(ctx, key, uploadID)
		a.asyncMarkPhotoFailedUnlessDeleted(ctx, albumID, photoID, "upload failed")
		return
	}

	latest, ok, err = a.asyncStore.LookupPhoto(ctx, albumID, photoID)
	if err != nil {
		log.Printf("lookup photo after multipart completion failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		return
	}
	if !ok || latest.Status == statusDeleted {
		if err := a.storage.Delete(ctx, key); err != nil {
			log.Printf("cleanup completed object failed album_id=%s photo_id=%s key=%s err=%v", albumID, photoID, key, err)
		}
		return
	}

	if _, err := a.asyncStore.MarkPhotoCompleted(ctx, albumID, photoID); err != nil {
		log.Printf("bg mark completed failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
	}
}

func (a *App) uploadMultipartParts(ctx context.Context, key, uploadID string, body io.Reader) ([]UploadedPart, error) {
	type partJob struct {
		number int32
		data   []byte
	}

	jobs := make(chan partJob, perUploadMultipartWorkers)

	var (
		wg            sync.WaitGroup
		mu            sync.Mutex
		parts         []UploadedPart
		firstErr      error
		partsProduced int
	)

	for i := 0; i < perUploadMultipartWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				a.partUploadSlots <- struct{}{}
				part, err := a.storage.UploadMultipartPart(ctx, key, uploadID, job.number, bytes.NewReader(job.data))
				<-a.partUploadSlots

				mu.Lock()
				if err != nil && firstErr == nil {
					firstErr = err
				}
				if err == nil {
					parts = append(parts, part)
				}
				mu.Unlock()
			}
		}()
	}

	partNumber := int32(1)
	for {
		buf := make([]byte, largeMultipartPartSizeBytes)
		n, err := io.ReadFull(body, buf)
		if errors.Is(err, io.EOF) {
			break
		}
		if errors.Is(err, io.ErrUnexpectedEOF) {
			if n > 0 {
				jobs <- partJob{number: partNumber, data: buf[:n]}
				partsProduced++
			}
			break
		}
		if err != nil {
			close(jobs)
			wg.Wait()
			return nil, err
		}

		jobs <- partJob{number: partNumber, data: buf[:n]}
		partsProduced++
		partNumber++
	}

	close(jobs)
	wg.Wait()

	if partsProduced == 0 {
		return nil, errors.New("empty upload body")
	}

	mu.Lock()
	defer mu.Unlock()
	if firstErr != nil {
		return nil, firstErr
	}
	if len(parts) != partsProduced {
		return nil, errors.New("multipart upload produced incomplete parts")
	}

	sort.Slice(parts, func(i, j int) bool {
		return parts[i].PartNumber < parts[j].PartNumber
	})
	return parts, nil
}

func (a *App) markPhotoFailedUnlessDeleted(ctx context.Context, albumID, photoID, reason string) {
	photo, ok, err := a.store.LookupPhoto(ctx, albumID, photoID)
	if err != nil {
		log.Printf("lookup before marking failed failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
	}
	if ok && photo.Status == statusDeleted {
		return
	}
	if err := a.store.MarkPhotoFailed(ctx, albumID, photoID, reason); err != nil {
		log.Printf("mark failed failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
	}
}

func (a *App) asyncMarkPhotoFailedUnlessDeleted(ctx context.Context, albumID, photoID, reason string) {
	photo, ok, err := a.asyncStore.LookupPhoto(ctx, albumID, photoID)
	if err != nil {
		log.Printf("lookup before marking failed failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
	}
	if ok && photo.Status == statusDeleted {
		return
	}
	if err := a.asyncStore.MarkPhotoFailed(ctx, albumID, photoID, reason); err != nil {
		log.Printf("mark failed failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
	}
}

func (a *App) getPhoto(c *gin.Context) {
	albumID := c.Param("album_id")
	photoID := c.Param("photo_id")

	photo, ok, err := a.store.GetPhoto(c.Request.Context(), albumID, photoID)
	if err == nil && ok {
		log.Printf("poll photo_id=%s status=%s", photoID, photo.Status)
	}
	if err != nil {
		log.Printf("get photo failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}
	if !ok {
		writeError(c, http.StatusNotFound, "not found")
		return
	}

	if photo.Status == statusCompleted {
		url, err := a.storage.PresignGet(c.Request.Context(), photo.S3Key)
		if err != nil {
			log.Printf("presign failed album_id=%s photo_id=%s key=%s err=%v", albumID, photoID, photo.S3Key, err)
			writeError(c, http.StatusInternalServerError, "internal error")
			return
		}
		photo.URL = url
	}

	c.JSON(http.StatusOK, photo)
}

func (a *App) deletePhoto(c *gin.Context) {
	albumID := c.Param("album_id")
	photoID := c.Param("photo_id")

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	photo, ok, err := a.store.MarkPhotoDeleted(ctx, albumID, photoID)
	if err != nil {
		log.Printf("mark photo deleted failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}
	if !ok {
		c.Status(http.StatusNoContent)
		return
	}

	if photo.UploadID != "" {
		if err := a.storage.AbortMultipartUpload(ctx, photo.S3Key, photo.UploadID); err != nil {
			log.Printf("abort multipart upload failed album_id=%s photo_id=%s upload_id=%s err=%v", albumID, photoID, photo.UploadID, err)
		}
	}

	if photo.S3Key != "" {
		if err := a.storage.Delete(ctx, photo.S3Key); err != nil {
			log.Printf("s3 delete failed album_id=%s photo_id=%s key=%s err=%v", albumID, photoID, photo.S3Key, err)
			writeError(c, http.StatusInternalServerError, "internal error")
			return
		}
	}

	if err := a.store.DeletePhotoRecord(ctx, albumID, photoID); err != nil {
		log.Printf("delete photo record failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}

	c.Status(http.StatusNoContent)
}

func findPhotoPart(r *http.Request) (io.ReadCloser, string, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, "", err
	}

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, "", errors.New("missing photo field")
		}
		if err != nil {
			return nil, "", err
		}
		if part.FormName() != "photo" {
			_ = part.Close()
			continue
		}

		contentType := part.Header.Get("Content-Type")
		if strings.TrimSpace(contentType) == "" {
			contentType = "application/octet-stream"
		}
		return part, contentType, nil
	}
}

func photoObjectKey(albumID, photoID string) string {
	return fmt.Sprintf("albums/%s/photos/%s/original", albumID, photoID)
}

func writeError(c *gin.Context, status int, message string) {
	c.JSON(status, ErrorResponse{Error: message})
}
