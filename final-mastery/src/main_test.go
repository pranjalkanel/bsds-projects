package main

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestHealthBodyIsStrictLowercaseOK(t *testing.T) {
	app := testApp()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)

	app.Router().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want %d", rec.Code, http.StatusOK)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("body=%q, want strict ok JSON", rec.Body.String())
	}
}

func TestAlbumCreateReadAndList(t *testing.T) {
	app := testApp()
	router := app.Router()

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

func TestPhotoUploadStatusAndDelete(t *testing.T) {
	app := testApp()
	router := app.Router()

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

	fakeStore := app.store.(*inMemoryStore)
	var photoID string
	for _, photo := range fakeStore.photos {
		photoID = photo.PhotoID
	}
	if photoID == "" {
		t.Fatal("photo was not stored")
	}

	if err := fakeStore.MarkPhotoCompleted(context.Background(), "album-1", photoID); err != nil {
		t.Fatal(err)
	}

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

func testApp() *App {
	store := &inMemoryStore{
		albums: map[string]Album{},
		photos: map[string]Photo{},
		seq:    map[string]int64{},
	}
	return NewApp(store, &inMemoryStorage{objects: map[string][]byte{}}, &inMemoryQueue{})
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
	s.photos[photo.AlbumID+"/"+photo.PhotoID] = photo
	return nil
}

func (s *inMemoryStore) GetPhoto(_ context.Context, albumID, photoID string) (Photo, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	photo, ok := s.photos[albumID+"/"+photoID]
	return photo, ok, nil
}

func (s *inMemoryStore) MarkPhotoCompleted(_ context.Context, albumID, photoID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	photo, ok := s.photos[albumID+"/"+photoID]
	if !ok {
		return nil
	}
	photo.Status = statusCompleted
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
	s.photos[albumID+"/"+photoID] = photo
	return nil
}

func (s *inMemoryStore) DeletePhotoRecord(_ context.Context, albumID, photoID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.photos, albumID+"/"+photoID)
	return nil
}

type inMemoryStorage struct {
	mu      sync.Mutex
	objects map[string][]byte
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

type inMemoryQueue struct{}

func (q *inMemoryQueue) SendPhotoJob(context.Context, PhotoJob) error {
	return nil
}

func (q *inMemoryQueue) ReceivePhotoJobs(context.Context, int32, int32) ([]QueuedPhotoJob, error) {
	return nil, nil
}

func (q *inMemoryQueue) DeletePhotoJob(context.Context, string) error {
	return nil
}
