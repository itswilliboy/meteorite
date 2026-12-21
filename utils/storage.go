package utils

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

var (
	S3               *s3.Client
	MediaBucket      string
	CoversBucket     string
	ThumbnailsBucket string
)

func newS3Client(ctx context.Context) (*s3.Client, error) {
	region := os.Getenv("S3_REGION")
	if region == "" {
		region = "us-east-1"
	}

	cfg, err := config.LoadDefaultConfig(
		ctx,
		config.WithRegion(region),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			os.Getenv("S3_ACCESS_KEY_ID"),
			os.Getenv("S3_SECRET_ACCESS_KEY"),
			"",
		)),
	)
	if err != nil {
		return nil, err
	}

	return s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(os.Getenv("S3_ENDPOINT"))
		o.UsePathStyle = true
	}), nil
}

func ensureBucket(ctx context.Context, client *s3.Client, bucket string) error {
	_, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)})
	if err == nil {
		return nil
	}

	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return err
	}
	if apiErr.ErrorCode() != "NotFound" && apiErr.ErrorCode() != "NoSuchBucket" {
		return err
	}

	_, err = client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)})
	return err
}

func InitStorage() {
	ctx := context.Background()

	MediaBucket = os.Getenv("S3_BUCKET_MEDIA")
	CoversBucket = os.Getenv("S3_BUCKET_COVERS")
	ThumbnailsBucket = os.Getenv("S3_BUCKET_THUMBNAILS")
	if ThumbnailsBucket == "" {
		ThumbnailsBucket = MediaBucket + "-thumbs"
	}

	client, err := newS3Client(ctx)
	CheckError(err)

	CheckError(ensureBucket(ctx, client, MediaBucket))
	CheckError(ensureBucket(ctx, client, CoversBucket))
	CheckError(ensureBucket(ctx, client, ThumbnailsBucket))

	S3 = client
	log.Println("Initialized S3 storage")
}

func PutObject(ctx context.Context, bucket, key string, body []byte, contentType string) error {
	_, err := S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(bucket),
		Key:         aws.String(key),
		Body:        bytes.NewReader(body),
		ContentType: aws.String(contentType),
	})
	return err
}

func PutObjectFile(ctx context.Context, bucket, key, path, contentType string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return 0, err
	}

	_, err = S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(bucket),
		Key:           aws.String(key),
		Body:          f,
		ContentLength: aws.Int64(info.Size()),
		ContentType:   aws.String(contentType),
	})
	return info.Size(), err
}

func GetObject(ctx context.Context, bucket, key string) ([]byte, error) {
	out, err := S3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}
	defer out.Body.Close()

	return io.ReadAll(out.Body)
}

func GetObjectStream(ctx context.Context, bucket, key string) (io.ReadCloser, error) {
	out, err := S3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}
	return out.Body, nil
}

type ObjectReader struct {
	ctx    context.Context
	bucket string
	key    string
	size   int64
	offset int64
	body   io.ReadCloser
}

func OpenObject(ctx context.Context, bucket, key string) (*ObjectReader, error) {
	head, err := S3.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, err
	}
	return &ObjectReader{ctx: ctx, bucket: bucket, key: key, size: aws.ToInt64(head.ContentLength)}, nil
}

func (o *ObjectReader) Read(p []byte) (int, error) {
	if o.offset >= o.size {
		return 0, io.EOF
	}
	if o.body == nil {
		out, err := S3.GetObject(o.ctx, &s3.GetObjectInput{
			Bucket: aws.String(o.bucket),
			Key:    aws.String(o.key),
			Range:  aws.String(fmt.Sprintf("bytes=%d-", o.offset)),
		})
		if err != nil {
			return 0, err
		}
		o.body = out.Body
	}

	n, err := o.body.Read(p)
	o.offset += int64(n)
	return n, err
}

func (o *ObjectReader) Seek(offset int64, whence int) (int64, error) {
	var target int64
	switch whence {
	case io.SeekStart:
		target = offset
	case io.SeekCurrent:
		target = o.offset + offset
	case io.SeekEnd:
		target = o.size + offset
	default:
		return 0, errors.New("invalid whence")
	}
	if target < 0 {
		return 0, errors.New("negative position")
	}

	if target != o.offset {
		o.Close()
	}
	o.offset = target
	return target, nil
}

func (o *ObjectReader) Close() error {
	if o.body == nil {
		return nil
	}
	err := o.body.Close()
	o.body = nil
	return err
}

func DeleteObject(ctx context.Context, bucket, key string) error {
	_, err := S3.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	return err
}

func DeleteMediaObjects(ctx context.Context, id string, hasCover bool) {
	ctx = context.WithoutCancel(ctx)
	if err := DeleteObject(ctx, MediaBucket, id); err != nil {
		log.Printf("Error deleting media object %q: %v\n", id, err)
	}
	if hasCover {
		if err := DeleteObject(ctx, CoversBucket, id); err != nil {
			log.Printf("Error deleting cover object %q: %v\n", id, err)
		}
	}
	deleteThumbnails(ctx, id, hasCover)
}

func IsNotFound(err error) bool {
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	code := apiErr.ErrorCode()
	return code == "NoSuchKey" || code == "NotFound"
}
