package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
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
	if album.AlbumID == "" || album.Title == "" || album.Description == "" || album.Owner == "" {
		writeError(c, http.StatusBadRequest, "invalid request")
		return
	}
	if album.AlbumID != albumID {
		writeError(c, http.StatusBadRequest, "album_id mismatch")
		return
	}

	if err := a.store.PutAlbum(c.Request.Context(), album); err != nil {
		log.Printf("put album failed album_id=%s err=%v", albumID, err)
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

	seq, err := a.store.NextPhotoSeq(c.Request.Context(), albumID)
	if err != nil {
		log.Printf("next photo seq failed album_id=%s err=%v", albumID, err)
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}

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
		log.Printf("put processing photo failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}

	if err := a.storage.Upload(c.Request.Context(), key, body, contentType); err != nil {
		log.Printf("s3 upload failed album_id=%s photo_id=%s key=%s err=%v", albumID, photoID, key, err)
		_ = a.store.MarkPhotoFailed(context.Background(), albumID, photoID, "upload failed")
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}

	if _, ok, err := a.store.GetPhoto(c.Request.Context(), albumID, photoID); err != nil {
		log.Printf("post-upload photo lookup failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
	} else if !ok {
		_ = a.storage.Delete(context.Background(), key)
		c.JSON(http.StatusAccepted, PhotoAccepted{PhotoID: photoID, Seq: seq, Status: statusProcessing})
		return
	}

	if err := a.queue.SendPhotoJob(c.Request.Context(), PhotoJob{AlbumID: albumID, PhotoID: photoID, S3Key: key}); err != nil {
		log.Printf("enqueue photo job failed; completing inline album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		if completeErr := a.store.MarkPhotoCompleted(context.Background(), albumID, photoID); completeErr != nil {
			log.Printf("inline completion failed album_id=%s photo_id=%s err=%v", albumID, photoID, completeErr)
			_ = a.store.MarkPhotoFailed(context.Background(), albumID, photoID, "queue failed")
		}
	}

	c.JSON(http.StatusAccepted, PhotoAccepted{PhotoID: photoID, Seq: seq, Status: statusProcessing})
}

func (a *App) getPhoto(c *gin.Context) {
	albumID := c.Param("album_id")
	photoID := c.Param("photo_id")

	photo, ok, err := a.store.GetPhoto(c.Request.Context(), albumID, photoID)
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

	photo, ok, err := a.store.GetPhoto(ctx, albumID, photoID)
	if err != nil {
		log.Printf("delete photo lookup failed album_id=%s photo_id=%s err=%v", albumID, photoID, err)
		writeError(c, http.StatusInternalServerError, "internal error")
		return
	}
	if !ok {
		c.Status(http.StatusNoContent)
		return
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
