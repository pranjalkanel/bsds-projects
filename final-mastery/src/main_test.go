package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestHealthBodyIsStrictLowercaseOK(t *testing.T) {
	env := newTestEnv(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)

	env.app.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want %d", rec.Code, http.StatusOK)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("body=%q, want strict ok JSON", rec.Body.String())
	}
}

func TestAlbumCreateReadAndList(t *testing.T) {
	env := newTestEnv(t)
	router := env.app.Router()

	body := `{"album_id":"album-1","title":"Trip","description":"Cancun","owner":"student@northeastern.edu"}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/albums/album-1", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/albums/album-1", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"album_id":"album-1"`) {
		t.Fatalf("get body missing album: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/albums", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.HasPrefix(strings.TrimSpace(rec.Body.String()), "[") {
		t.Fatalf("list should be a bare array, got %s", rec.Body.String())
	}
}

func TestAlbumCreateAllowsMissingBodyFields(t *testing.T) {
	env := newTestEnv(t)
	router := env.app.Router()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/albums/album-2", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.TrimSpace(rec.Body.String()) != `{"album_id":"album-2","title":"","description":"","owner":""}` {
		t.Fatalf("unexpected put body: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/albums/album-2", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.TrimSpace(rec.Body.String()) != `{"album_id":"album-2","title":"","description":"","owner":""}` {
		t.Fatalf("unexpected get body: %s", rec.Body.String())
	}
}

func TestPhotoUploadStatusAndDelete(t *testing.T) {
	env := newTestEnv(t)
	router := env.app.Router()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("photo", "tiny.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("fake-image")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/albums/album-1/photos", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("upload status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"seq":1`) || !strings.Contains(rec.Body.String(), `"status":"processing"`) {
		t.Fatalf("unexpected upload body: %s", rec.Body.String())
	}

	var accepted PhotoAccepted
	if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("unmarshal accepted response: %v", err)
	}
	photoID := accepted.PhotoID
	if photoID == "" {
		t.Fatal("photo_id missing from accepted response")
	}

	env.app.WaitBackground()

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/albums/album-1/photos/"+photoID, nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("photo get status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"url":"https://example.test/`) {
		t.Fatalf("completed photo missing URL: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/albums/album-1/photos/"+photoID, nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/albums/album-1/photos/"+photoID, nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("after delete get status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestDeleteBeforeAsyncUploadCompletes(t *testing.T) {
	env := newTestEnv(t)
	router := env.app.Router()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("photo", "tiny.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("fake-image")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/albums/album-1/photos", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("upload status=%d body=%s", rec.Code, rec.Body.String())
	}

	var accepted PhotoAccepted
	if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil {
		t.Fatalf("unmarshal accepted response: %v", err)
	}
	photoID := accepted.PhotoID
	if photoID == "" {
		t.Fatal("photo_id missing from accepted response")
	}

	env.app.WaitBackground()

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/albums/album-1/photos/"+photoID, nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/albums/album-1/photos/"+photoID, nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("after delete get status=%d body=%s", rec.Code, rec.Body.String())
	}

	exists, err := env.storage.Exists(context.Background(), photoObjectKey("album-1", photoID))
	if err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatalf("photo object should have been cleaned up after delete")
	}
}

type testEnv struct {
	app     *App
	store   *inMemoryStore
	storage *inMemoryStorage
	queue   *manualPhotoQueue
}

func newTestEnv(t *testing.T) testEnv {
	t.Helper()

	store := &inMemoryStore{
		albums: map[string]Album{},
		photos: map[string]Photo{},
		seq:    map[string]int64{},
	}
	storage := &inMemoryStorage{
		objects:     map[string][]byte{},
		uploadParts: map[string]map[int32][]byte{},
		uploadKeys:  map[string]string{},
	}
	queue := &manualPhotoQueue{
		store:   store,
		storage: storage,
	}
	app := NewApp(store, storage, queue)
	return testEnv{
		app:     app,
		store:   store,
		storage: storage,
		queue:   queue,
	}
}

type inMemoryStore struct {
	mu     sync.Mutex
	albums map[string]Album
	photos map[string]Photo
	seq    map[string]int64
}

func (s *inMemoryStore) PutAlbum(_ context.Context, album Album) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.albums[album.AlbumID] = album
	return nil
}

func (s *inMemoryStore) GetAlbum(_ context.Context, albumID string) (Album, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	album, ok := s.albums[albumID]
	return album, ok, nil
}

func (s *inMemoryStore) ListAlbums(_ context.Context) ([]Album, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	albums := make([]Album, 0, len(s.albums))
	for _, album := range s.albums {
		albums = append(albums, album)
	}
	return albums, nil
}

func (s *inMemoryStore) NextPhotoSeq(_ context.Context, albumID string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq[albumID]++
	return s.seq[albumID], nil
}

func (s *inMemoryStore) PutPhotoProcessing(_ context.Context, photo Photo) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	photo.Status = statusProcessing
	photo.UploadID = ""
	s.photos[photo.AlbumID+"/"+photo.PhotoID] = photo
	return nil
}

func (s *inMemoryStore) SetPhotoUploadID(_ context.Context, albumID, photoID, uploadID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	photo, ok := s.photos[albumID+"/"+photoID]
	if !ok || photo.Status != statusProcessing {
		return false, nil
	}
	photo.UploadID = uploadID
	s.photos[albumID+"/"+photoID] = photo
	return true, nil
}

func (s *inMemoryStore) LookupPhoto(_ context.Context, albumID, photoID string) (Photo, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	photo, ok := s.photos[albumID+"/"+photoID]
	return photo, ok, nil
}

func (s *inMemoryStore) GetPhoto(_ context.Context, albumID, photoID string) (Photo, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	photo, ok := s.photos[albumID+"/"+photoID]
	if ok && photo.Status == statusDeleted {
		return Photo{}, false, nil
	}
	return photo, ok, nil
}

func (s *inMemoryStore) MarkPhotoCompleted(_ context.Context, albumID, photoID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	photo, ok := s.photos[albumID+"/"+photoID]
	if !ok || photo.Status != statusProcessing {
		return nil
	}
	photo.Status = statusCompleted
	photo.UploadID = ""
	s.photos[albumID+"/"+photoID] = photo
	return nil
}

func (s *inMemoryStore) MarkPhotoFailed(_ context.Context, albumID, photoID, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	photo, ok := s.photos[albumID+"/"+photoID]
	if !ok {
		return nil
	}
	photo.Status = statusFailed
	photo.UploadID = ""
	s.photos[albumID+"/"+photoID] = photo
	return nil
}

func (s *inMemoryStore) MarkPhotoDeleted(_ context.Context, albumID, photoID string) (Photo, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	photo, ok := s.photos[albumID+"/"+photoID]
	if !ok {
		return Photo{}, false, nil
	}
	photo.Status = statusDeleted
	s.photos[albumID+"/"+photoID] = photo
	return photo, true, nil
}

func (s *inMemoryStore) DeletePhotoRecord(_ context.Context, albumID, photoID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.photos, albumID+"/"+photoID)
	return nil
}

type inMemoryStorage struct {
	mu          sync.Mutex
	objects     map[string][]byte
	uploadParts map[string]map[int32][]byte
	uploadKeys  map[string]string
	nextUpload  int64
}

func (s *inMemoryStorage) Upload(_ context.Context, key string, body io.Reader, _ string) error {
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = data
	return nil
}

func (s *inMemoryStorage) StartMultipartUpload(_ context.Context, key, _ string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextUpload++
	uploadID := fmt.Sprintf("upload-%d", s.nextUpload)
	s.uploadParts[uploadID] = map[int32][]byte{}
	s.uploadKeys[uploadID] = key
	return uploadID, nil
}

func (s *inMemoryStorage) UploadMultipartPart(_ context.Context, key, uploadID string, partNumber int32, body io.ReadSeeker) (UploadedPart, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return UploadedPart{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	parts, ok := s.uploadParts[uploadID]
	if !ok || s.uploadKeys[uploadID] != key {
		return UploadedPart{}, fmt.Errorf("NoSuchUpload")
	}
	parts[partNumber] = data
	return UploadedPart{PartNumber: partNumber, ETag: fmt.Sprintf("etag-%d", partNumber)}, nil
}

func (s *inMemoryStorage) CompleteMultipartUpload(_ context.Context, key, uploadID string, parts []UploadedPart) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	storedParts, ok := s.uploadParts[uploadID]
	if !ok || s.uploadKeys[uploadID] != key {
		return fmt.Errorf("NoSuchUpload")
	}

	combined := make([]byte, 0)
	for _, part := range parts {
		combined = append(combined, storedParts[part.PartNumber]...)
	}

	s.objects[key] = combined
	delete(s.uploadParts, uploadID)
	delete(s.uploadKeys, uploadID)
	return nil
}

func (s *inMemoryStorage) AbortMultipartUpload(_ context.Context, _ string, uploadID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.uploadParts, uploadID)
	delete(s.uploadKeys, uploadID)
	return nil
}

func (s *inMemoryStorage) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects, key)
	return nil
}

func (s *inMemoryStorage) PresignGet(_ context.Context, key string) (string, error) {
	return "https://example.test/" + key, nil
}

func (s *inMemoryStorage) Exists(_ context.Context, key string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.objects[key]
	return ok, nil
}

type manualPhotoQueue struct {
	store   Store
	storage PhotoStorage

	mu   sync.Mutex
	jobs []PhotoJob
}

func (q *manualPhotoQueue) SendPhotoJob(_ context.Context, job PhotoJob) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = append(q.jobs, job)
	return nil
}

func (q *manualPhotoQueue) ReceivePhotoJobs(_ context.Context, _ int32, _ int32) ([]QueuedPhotoJob, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]QueuedPhotoJob, 0, len(q.jobs))
	for _, job := range q.jobs {
		out = append(out, QueuedPhotoJob{Job: job, ReceiptHandle: job.PhotoID})
	}
	q.jobs = nil
	return out, nil
}

func (q *manualPhotoQueue) DeletePhotoJob(context.Context, string) error {
	return nil
}

func (q *manualPhotoQueue) RunAll(t *testing.T) {
	t.Helper()

	jobs, err := q.ReceivePhotoJobs(context.Background(), 10, 0)
	if err != nil {
		t.Fatalf("receive photo jobs failed: %v", err)
	}

	for _, queued := range jobs {
		if _, ok, err := q.store.GetPhoto(context.Background(), queued.Job.AlbumID, queued.Job.PhotoID); err != nil {
			t.Fatalf("lookup queued photo failed album_id=%s photo_id=%s err=%v", queued.Job.AlbumID, queued.Job.PhotoID, err)
		} else if !ok {
			continue
		}
		if err := q.store.MarkPhotoCompleted(context.Background(), queued.Job.AlbumID, queued.Job.PhotoID); err != nil {
			t.Fatalf("process queued photo failed album_id=%s photo_id=%s err=%v", queued.Job.AlbumID, queued.Job.PhotoID, err)
		}
	}
}
