package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (s *PostgresStore) PoolStats() string {
	st := s.pool.Stat()
	return fmt.Sprintf("pool: total=%d acquired=%d idle=%d constructing=%d max=%d",
		st.TotalConns(), st.AcquiredConns(), st.IdleConns(), st.ConstructingConns(), st.MaxConns())
}

func (s *PostgresStore) RunMigrations(ctx context.Context) error {
	ddl := `
CREATE TABLE IF NOT EXISTS albums (
    album_id TEXT PRIMARY KEY,
    title TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    owner TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS photo_sequences (
    album_id TEXT PRIMARY KEY,
    next_seq BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS photos (
    album_id TEXT NOT NULL,
    photo_id TEXT NOT NULL,
    seq BIGINT NOT NULL,
    status TEXT NOT NULL DEFAULT 'processing',
    s3_key TEXT NOT NULL DEFAULT '',
    upload_id TEXT NOT NULL DEFAULT '',
    failure_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (album_id, photo_id)
);

ALTER TABLE photos
    ADD COLUMN IF NOT EXISTS upload_id TEXT NOT NULL DEFAULT '';`
	_, err := s.pool.Exec(ctx, ddl)
	return err
}

func (s *PostgresStore) PutAlbum(ctx context.Context, album Album) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.pool.Exec(ctx,
		`INSERT INTO albums (album_id, title, description, owner, updated_at)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (album_id) DO UPDATE SET
		     title = EXCLUDED.title,
		     description = EXCLUDED.description,
		     owner = EXCLUDED.owner,
		     updated_at = EXCLUDED.updated_at`,
		album.AlbumID, album.Title, album.Description, album.Owner, now,
	)
	return err
}

func (s *PostgresStore) GetAlbum(ctx context.Context, albumID string) (Album, bool, error) {
	var a Album
	err := s.pool.QueryRow(ctx,
		`SELECT album_id, title, description, owner FROM albums WHERE album_id = $1`,
		albumID,
	).Scan(&a.AlbumID, &a.Title, &a.Description, &a.Owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return Album{}, false, nil
	}
	if err != nil {
		return Album{}, false, err
	}
	return a, true, nil
}

func (s *PostgresStore) ListAlbums(ctx context.Context) ([]Album, error) {
	rows, err := s.pool.Query(ctx, `SELECT album_id, title, description, owner FROM albums`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	albums := make([]Album, 0)
	for rows.Next() {
		var a Album
		if err := rows.Scan(&a.AlbumID, &a.Title, &a.Description, &a.Owner); err != nil {
			return nil, err
		}
		albums = append(albums, a)
	}
	return albums, rows.Err()
}

func (s *PostgresStore) NextPhotoSeq(ctx context.Context, albumID string) (int64, error) {
	var seq int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO photo_sequences (album_id, next_seq) VALUES ($1, 1)
		 ON CONFLICT (album_id) DO UPDATE SET next_seq = photo_sequences.next_seq + 1
		 RETURNING next_seq`,
		albumID,
	).Scan(&seq)
	return seq, err
}

func (s *PostgresStore) PutPhotoProcessing(ctx context.Context, photo Photo) error {
	if photo.CreatedAt == "" {
		photo.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if photo.UpdatedAt == "" {
		photo.UpdatedAt = photo.CreatedAt
	}

	tag, err := s.pool.Exec(ctx,
		`INSERT INTO photos (album_id, photo_id, seq, status, s3_key, upload_id, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 ON CONFLICT (album_id, photo_id) DO NOTHING`,
		photo.AlbumID, photo.PhotoID, photo.Seq, statusProcessing,
		photo.S3Key, "", photo.CreatedAt, photo.UpdatedAt,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("photo %s/%s already exists", photo.AlbumID, photo.PhotoID)
	}
	return nil
}

func (s *PostgresStore) SetPhotoUploadID(ctx context.Context, albumID, photoID, uploadID string) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE photos SET upload_id = $1, updated_at = $2
		 WHERE album_id = $3 AND photo_id = $4 AND status = $5`,
		uploadID, time.Now().UTC().Format(time.RFC3339Nano),
		albumID, photoID, statusProcessing,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *PostgresStore) LookupPhoto(ctx context.Context, albumID, photoID string) (Photo, bool, error) {
	var p Photo
	var createdAt time.Time
	var updatedAt time.Time
	err := s.pool.QueryRow(ctx,
		`SELECT album_id, photo_id, seq, status, s3_key, upload_id, created_at, updated_at
		 FROM photos WHERE album_id = $1 AND photo_id = $2`,
		albumID, photoID,
	).Scan(&p.AlbumID, &p.PhotoID, &p.Seq, &p.Status, &p.S3Key, &p.UploadID, &createdAt, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Photo{}, false, nil
	}
	if err != nil {
		return Photo{}, false, err
	}
	p.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
	p.UpdatedAt = updatedAt.UTC().Format(time.RFC3339Nano)
	if p.Status == "" {
		return Photo{}, false, nil
	}
	return p, true, nil
}

func (s *PostgresStore) GetPhoto(ctx context.Context, albumID, photoID string) (Photo, bool, error) {
	photo, ok, err := s.LookupPhoto(ctx, albumID, photoID)
	if err != nil {
		return Photo{}, false, err
	}
	if !ok || photo.Status == statusDeleted {
		return Photo{}, false, nil
	}
	return photo, true, nil
}

func (s *PostgresStore) MarkPhotoCompleted(ctx context.Context, albumID, photoID string) (bool, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE photos SET status = $1, upload_id = '', updated_at = $2
		 WHERE album_id = $3 AND photo_id = $4 AND status = $5`,
		statusCompleted, time.Now().UTC().Format(time.RFC3339Nano),
		albumID, photoID, statusProcessing,
	)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (s *PostgresStore) MarkPhotoFailed(ctx context.Context, albumID, photoID, reason string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE photos SET status = $1, failure_reason = $2, upload_id = '', updated_at = $3
		 WHERE album_id = $4 AND photo_id = $5 AND status = $6`,
		statusFailed, reason, time.Now().UTC().Format(time.RFC3339Nano),
		albumID, photoID, statusProcessing,
	)
	return err
}

func (s *PostgresStore) MarkPhotoDeleted(ctx context.Context, albumID, photoID string) (Photo, bool, error) {
	var p Photo
	var createdAt time.Time
	var updatedAt time.Time
	err := s.pool.QueryRow(ctx,
		`UPDATE photos SET status = $1, updated_at = $2
		 WHERE album_id = $3 AND photo_id = $4
		 RETURNING album_id, photo_id, seq, status, s3_key, upload_id, created_at, updated_at`,
		statusDeleted, time.Now().UTC().Format(time.RFC3339Nano),
		albumID, photoID,
	).Scan(&p.AlbumID, &p.PhotoID, &p.Seq, &p.Status, &p.S3Key, &p.UploadID, &createdAt, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Photo{}, false, nil
	}
	if err != nil {
		return Photo{}, false, err
	}
	p.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
	p.UpdatedAt = updatedAt.UTC().Format(time.RFC3339Nano)
	return p, true, nil
}

func (s *PostgresStore) DeletePhotoRecord(ctx context.Context, albumID, photoID string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM photos WHERE album_id = $1 AND photo_id = $2`,
		albumID, photoID,
	)
	return err
}
