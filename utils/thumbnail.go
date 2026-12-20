package utils

import (
	"context"
	"fmt"
	"io"
	"log"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"golang.org/x/sync/singleflight"
)

var thumbnailWidths = []int{128, 256, 400, 512}

var thumbnailFlight singleflight.Group

type Thumbnail struct {
	Data        []byte
	ContentType string
}

func thumbnailWidth(requested string) int {
	w := parseWidth(requested)
	for _, size := range thumbnailWidths {
		if w <= size {
			return size
		}
	}
	return thumbnailWidths[len(thumbnailWidths)-1]
}

func thumbnailKey(bucket, id string, width int) string {
	if bucket == CoversBucket {
		return fmt.Sprintf("cover/%s/%d", id, width)
	}
	return fmt.Sprintf("%s/%d", id, width)
}

func GetThumbnail(ctx context.Context, bucket, id, requestedWidth string) (Thumbnail, error) {
	width := thumbnailWidth(requestedWidth)
	key := thumbnailKey(bucket, id, width)

	thumb, err := getCachedThumbnail(ctx, key)
	if err == nil {
		return thumb, nil
	}
	if ctx.Err() != nil {
		return Thumbnail{}, ctx.Err()
	}
	if !IsNotFound(err) {
		log.Printf("Error reading cached thumbnail %q: %v\n", key, err)
	}

	result := thumbnailFlight.DoChan(key, func() (any, error) {
		genCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
		defer cancel()

		original, err := GetObject(genCtx, bucket, id)
		if err != nil {
			return nil, err
		}

		data, contentType, err := ResizeAndEncode(genCtx, original, strconv.Itoa(width))
		if err != nil {
			return nil, err
		}

		if err := PutObject(genCtx, ThumbnailsBucket, key, data, contentType); err != nil {
			log.Printf("Error caching thumbnail %q: %v\n", key, err)
		}

		return Thumbnail{data, contentType}, nil
	})

	select {
	case res := <-result:
		if res.Err != nil {
			return Thumbnail{}, res.Err
		}
		return res.Val.(Thumbnail), nil
	case <-ctx.Done():
		return Thumbnail{}, ctx.Err()
	}
}

func getCachedThumbnail(ctx context.Context, key string) (Thumbnail, error) {
	out, err := S3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(ThumbnailsBucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return Thumbnail{}, err
	}
	defer out.Body.Close()

	data, err := io.ReadAll(out.Body)
	if err != nil {
		return Thumbnail{}, err
	}
	return Thumbnail{data, aws.ToString(out.ContentType)}, nil
}

func deleteThumbnails(ctx context.Context, id string, hasCover bool) {
	var objects []types.ObjectIdentifier
	for _, width := range thumbnailWidths {
		objects = append(objects, types.ObjectIdentifier{Key: aws.String(thumbnailKey(MediaBucket, id, width))})
		if hasCover {
			objects = append(objects, types.ObjectIdentifier{Key: aws.String(thumbnailKey(CoversBucket, id, width))})
		}
	}

	_, err := S3.DeleteObjects(ctx, &s3.DeleteObjectsInput{
		Bucket: aws.String(ThumbnailsBucket),
		Delete: &types.Delete{Objects: objects, Quiet: aws.Bool(true)},
	})
	if err != nil {
		log.Printf("Error deleting thumbnails of %q: %v\n", id, err)
	}
}
