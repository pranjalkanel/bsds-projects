package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type DynamoStore struct {
	client      *dynamodb.Client
	albumsTable string
	photosTable string
}

func NewDynamoStore(client *dynamodb.Client, albumsTable string, photosTable string) *DynamoStore {
	return &DynamoStore{client: client, albumsTable: albumsTable, photosTable: photosTable}
}

func (s *DynamoStore) PutAlbum(ctx context.Context, album Album) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(s.albumsTable),
		Item: map[string]types.AttributeValue{
			"album_id":    avS(album.AlbumID),
			"title":       avS(album.Title),
			"description": avS(album.Description),
			"owner":       avS(album.Owner),
			"updated_at":  avS(now),
		},
	})
	return err
}

func (s *DynamoStore) GetAlbum(ctx context.Context, albumID string) (Album, bool, error) {
	out, err := s.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(s.albumsTable),
		Key: map[string]types.AttributeValue{
			"album_id": avS(albumID),
		},
	})
	if err != nil {
		return Album{}, false, err
	}
	if len(out.Item) == 0 {
		return Album{}, false, nil
	}
	return albumFromItem(out.Item), true, nil
}

func (s *DynamoStore) ListAlbums(ctx context.Context) ([]Album, error) {
	p := dynamodb.NewScanPaginator(s.client, &dynamodb.ScanInput{
		TableName: aws.String(s.albumsTable),
	})

	albums := make([]Album, 0)
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range page.Items {
			albums = append(albums, albumFromItem(item))
		}
	}

	return albums, nil
}

func (s *DynamoStore) NextPhotoSeq(ctx context.Context, albumID string) (int64, error) {
	out, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(s.photosTable),
		Key: map[string]types.AttributeValue{
			"album_id": avS(albumID),
			"photo_id": avS(counterPhotoID),
		},
		UpdateExpression: aws.String("SET #seq = if_not_exists(#seq, :zero) + :one, #updated_at = :updated_at"),
		ExpressionAttributeNames: map[string]string{
			"#seq":        "seq",
			"#updated_at": "updated_at",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":zero":       avN(0),
			":one":        avN(1),
			":updated_at": avS(time.Now().UTC().Format(time.RFC3339Nano)),
		},
		ReturnValues: types.ReturnValueUpdatedNew,
	})
	if err != nil {
		return 0, err
	}
	return numberAttr(out.Attributes, "seq")
}

func (s *DynamoStore) PutPhotoProcessing(ctx context.Context, photo Photo) error {
	if photo.CreatedAt == "" {
		photo.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if photo.UpdatedAt == "" {
		photo.UpdatedAt = photo.CreatedAt
	}

	_, err := s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(s.photosTable),
		Item: map[string]types.AttributeValue{
			"album_id":   avS(photo.AlbumID),
			"photo_id":   avS(photo.PhotoID),
			"seq":        avN(photo.Seq),
			"status":     avS(statusProcessing),
			"s3_key":     avS(photo.S3Key),
			"created_at": avS(photo.CreatedAt),
			"updated_at": avS(photo.UpdatedAt),
		},
		ConditionExpression: aws.String("attribute_not_exists(album_id) AND attribute_not_exists(photo_id)"),
	})
	return err
}

func (s *DynamoStore) LookupPhoto(ctx context.Context, albumID, photoID string) (Photo, bool, error) {
	if photoID == counterPhotoID {
		return Photo{}, false, nil
	}

	out, err := s.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(s.photosTable),
		Key: map[string]types.AttributeValue{
			"album_id": avS(albumID),
			"photo_id": avS(photoID),
		},
	})
	if err != nil {
		return Photo{}, false, err
	}
	if len(out.Item) == 0 {
		return Photo{}, false, nil
	}

	photo, err := photoFromItem(out.Item)
	if err != nil {
		return Photo{}, false, err
	}
	if photo.Status == "" {
		return Photo{}, false, nil
	}
	return photo, true, nil
}

func (s *DynamoStore) GetPhoto(ctx context.Context, albumID, photoID string) (Photo, bool, error) {
	photo, ok, err := s.LookupPhoto(ctx, albumID, photoID)
	if err != nil {
		return Photo{}, false, err
	}
	if !ok || photo.Status == statusDeleted {
		return Photo{}, false, nil
	}
	return photo, true, nil
}

func (s *DynamoStore) MarkPhotoCompleted(ctx context.Context, albumID, photoID string) error {
	_, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(s.photosTable),
		Key: map[string]types.AttributeValue{
			"album_id": avS(albumID),
			"photo_id": avS(photoID),
		},
		UpdateExpression:    aws.String("SET #status = :completed, #updated_at = :updated_at"),
		ConditionExpression: aws.String("attribute_exists(album_id) AND attribute_exists(photo_id) AND #status = :processing"),
		ExpressionAttributeNames: map[string]string{
			"#status":     "status",
			"#updated_at": "updated_at",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":completed":  avS(statusCompleted),
			":processing": avS(statusProcessing),
			":updated_at": avS(time.Now().UTC().Format(time.RFC3339Nano)),
		},
	})
	if isConditionalCheckFailed(err) {
		return nil
	}
	return err
}

func (s *DynamoStore) MarkPhotoFailed(ctx context.Context, albumID, photoID, reason string) error {
	_, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(s.photosTable),
		Key: map[string]types.AttributeValue{
			"album_id": avS(albumID),
			"photo_id": avS(photoID),
		},
		UpdateExpression:    aws.String("SET #status = :failed, #failure_reason = :reason, #updated_at = :updated_at"),
		ConditionExpression: aws.String("attribute_exists(album_id) AND attribute_exists(photo_id) AND #status = :processing"),
		ExpressionAttributeNames: map[string]string{
			"#status":         "status",
			"#failure_reason": "failure_reason",
			"#updated_at":     "updated_at",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":failed":     avS(statusFailed),
			":processing": avS(statusProcessing),
			":reason":     avS(reason),
			":updated_at": avS(time.Now().UTC().Format(time.RFC3339Nano)),
		},
	})
	if isConditionalCheckFailed(err) {
		return nil
	}
	return err
}

func (s *DynamoStore) MarkPhotoDeleted(ctx context.Context, albumID, photoID string) (Photo, bool, error) {
	out, err := s.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(s.photosTable),
		Key: map[string]types.AttributeValue{
			"album_id": avS(albumID),
			"photo_id": avS(photoID),
		},
		UpdateExpression:    aws.String("SET #status = :deleted, #updated_at = :updated_at"),
		ConditionExpression: aws.String("attribute_exists(album_id) AND attribute_exists(photo_id)"),
		ExpressionAttributeNames: map[string]string{
			"#status":     "status",
			"#updated_at": "updated_at",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":deleted":    avS(statusDeleted),
			":updated_at": avS(time.Now().UTC().Format(time.RFC3339Nano)),
		},
		ReturnValues: types.ReturnValueAllNew,
	})
	if isConditionalCheckFailed(err) {
		return Photo{}, false, nil
	}
	if err != nil {
		return Photo{}, false, err
	}

	photo, err := photoFromItem(out.Attributes)
	if err != nil {
		return Photo{}, false, err
	}
	return photo, true, nil
}

func (s *DynamoStore) DeletePhotoRecord(ctx context.Context, albumID, photoID string) error {
	_, err := s.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName: aws.String(s.photosTable),
		Key: map[string]types.AttributeValue{
			"album_id": avS(albumID),
			"photo_id": avS(photoID),
		},
	})
	return err
}

func albumFromItem(item map[string]types.AttributeValue) Album {
	return Album{
		AlbumID:     stringAttr(item, "album_id"),
		Title:       stringAttr(item, "title"),
		Description: stringAttr(item, "description"),
		Owner:       stringAttr(item, "owner"),
	}
}

func photoFromItem(item map[string]types.AttributeValue) (Photo, error) {
	seq, err := numberAttr(item, "seq")
	if err != nil {
		return Photo{}, err
	}
	return Photo{
		PhotoID:   stringAttr(item, "photo_id"),
		AlbumID:   stringAttr(item, "album_id"),
		Seq:       seq,
		Status:    stringAttr(item, "status"),
		S3Key:     stringAttr(item, "s3_key"),
		CreatedAt: stringAttr(item, "created_at"),
		UpdatedAt: stringAttr(item, "updated_at"),
	}, nil
}

func avS(v string) *types.AttributeValueMemberS {
	return &types.AttributeValueMemberS{Value: v}
}

func avN(v int64) *types.AttributeValueMemberN {
	return &types.AttributeValueMemberN{Value: strconv.FormatInt(v, 10)}
}

func stringAttr(item map[string]types.AttributeValue, key string) string {
	v, ok := item[key]
	if !ok {
		return ""
	}
	if s, ok := v.(*types.AttributeValueMemberS); ok {
		return s.Value
	}
	return ""
}

func numberAttr(item map[string]types.AttributeValue, key string) (int64, error) {
	v, ok := item[key]
	if !ok {
		return 0, fmt.Errorf("missing number attribute %s", key)
	}
	n, ok := v.(*types.AttributeValueMemberN)
	if !ok {
		return 0, fmt.Errorf("attribute %s is not a number", key)
	}
	parsed, err := strconv.ParseInt(n.Value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid number attribute %s=%q: %w", key, n.Value, err)
	}
	return parsed, nil
}

func isConditionalCheckFailed(err error) bool {
	var conditionalErr *types.ConditionalCheckFailedException
	return errors.As(err, &conditionalErr)
}
