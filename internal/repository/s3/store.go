// Package s3repo implements immutable repository storage on Amazon S3 and
// compatible object stores using the AWS SDK for Go v2.
package s3repo

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/manuelkienlein/goarchive/internal/progress"
	"github.com/manuelkienlein/goarchive/internal/repository"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsretry "github.com/aws/aws-sdk-go-v2/aws/retry"
	awsv4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

const (
	defaultMultipartPartSize  = 16 * 1024 * 1024
	minimumMultipartPartSize  = 5 * 1024 * 1024
	maximumMultipartPartSize  = 5 * 1024 * 1024 * 1024
	defaultMultipartThreshold = 16 * 1024 * 1024
	defaultMaxPartAttempts    = 3
	maximumMultipartParts     = 10000
	checksumMetadataKey       = "goarchive-sha256"
)

type Config struct {
	Bucket     string
	Prefix     string
	Region     string
	Endpoint   string
	PathStyle  bool
	WorkingDir string
	Progress   progress.Reporter
}

type client interface {
	HeadObject(context.Context, *awss3.HeadObjectInput, ...func(*awss3.Options)) (*awss3.HeadObjectOutput, error)
	PutObject(context.Context, *awss3.PutObjectInput, ...func(*awss3.Options)) (*awss3.PutObjectOutput, error)
	GetObject(context.Context, *awss3.GetObjectInput, ...func(*awss3.Options)) (*awss3.GetObjectOutput, error)
	DeleteObject(context.Context, *awss3.DeleteObjectInput, ...func(*awss3.Options)) (*awss3.DeleteObjectOutput, error)
	ListObjectsV2(context.Context, *awss3.ListObjectsV2Input, ...func(*awss3.Options)) (*awss3.ListObjectsV2Output, error)
	CreateMultipartUpload(context.Context, *awss3.CreateMultipartUploadInput, ...func(*awss3.Options)) (*awss3.CreateMultipartUploadOutput, error)
	ListMultipartUploads(context.Context, *awss3.ListMultipartUploadsInput, ...func(*awss3.Options)) (*awss3.ListMultipartUploadsOutput, error)
	ListParts(context.Context, *awss3.ListPartsInput, ...func(*awss3.Options)) (*awss3.ListPartsOutput, error)
	UploadPart(context.Context, *awss3.UploadPartInput, ...func(*awss3.Options)) (*awss3.UploadPartOutput, error)
	CompleteMultipartUpload(context.Context, *awss3.CompleteMultipartUploadInput, ...func(*awss3.Options)) (*awss3.CompleteMultipartUploadOutput, error)
	AbortMultipartUpload(context.Context, *awss3.AbortMultipartUploadInput, ...func(*awss3.Options)) (*awss3.AbortMultipartUploadOutput, error)
}

type options struct {
	partSize           int64
	multipartThreshold int64
	maxPartAttempts    int
	retryBaseDelay     time.Duration
	sleep              func(context.Context, time.Duration) error
}

type Store struct {
	client     client
	bucket     string
	prefix     string
	workingDir string
	options    options
	progress   progress.Reporter
}

func New(ctx context.Context, cfg Config) (*Store, error) {
	validated, err := validateConfig(cfg)
	if err != nil {
		return nil, err
	}
	tracker := progress.NewTracker(validated.Progress, progress.PhaseConnect, validated.Bucket, 0)
	loadOptions := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRetryer(func() aws.Retryer {
			return awsretry.AddWithMaxAttempts(awsretry.NewStandard(), 5)
		}),
	}
	if validated.Region != "" {
		loadOptions = append(loadOptions, awsconfig.WithRegion(validated.Region))
	} else if validated.Endpoint != "" {
		loadOptions = append(loadOptions, awsconfig.WithRegion("us-east-1"))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, loadOptions...)
	if err != nil {
		return nil, fmt.Errorf("load AWS configuration: %w", err)
	}
	s3Client := awss3.NewFromConfig(awsCfg, func(value *awss3.Options) {
		value.UsePathStyle = validated.PathStyle
		// S3-compatible services may omit response checksum headers. The SDK
		// still validates supported checksums when present; suppress only the
		// warning emitted when validation has to be skipped.
		value.DisableLogOutputChecksumValidationSkipped = true
		if validated.Endpoint != "" {
			value.BaseEndpoint = aws.String(validated.Endpoint)
		}
	})
	store, err := newWithClient(validated, s3Client, defaultOptions())
	if err == nil {
		tracker.Done()
	}
	return store, err
}

func newWithClient(cfg Config, value client, configured options) (*Store, error) {
	validated, err := validateConfig(cfg)
	if err != nil {
		return nil, err
	}
	if value == nil {
		return nil, errors.New("S3 client must not be nil")
	}
	if configured.partSize < minimumMultipartPartSize {
		return nil, fmt.Errorf("multipart part size must be at least %d bytes", minimumMultipartPartSize)
	}
	if configured.multipartThreshold < 0 {
		return nil, errors.New("multipart threshold must not be negative")
	}
	if configured.maxPartAttempts < 1 {
		return nil, errors.New("multipart max attempts must be positive")
	}
	if configured.sleep == nil {
		configured.sleep = sleepContext
	}
	return &Store{
		client:     value,
		bucket:     validated.Bucket,
		prefix:     validated.Prefix,
		workingDir: validated.WorkingDir,
		options:    configured,
		progress:   validated.Progress,
	}, nil
}

func defaultOptions() options {
	return options{
		partSize:           defaultMultipartPartSize,
		multipartThreshold: defaultMultipartThreshold,
		maxPartAttempts:    defaultMaxPartAttempts,
		retryBaseDelay:     200 * time.Millisecond,
		sleep:              sleepContext,
	}
}

func validateConfig(cfg Config) (Config, error) {
	cfg.Bucket = strings.TrimSpace(cfg.Bucket)
	if cfg.Bucket == "" {
		return Config{}, errors.New("S3 bucket must not be empty")
	}
	prefix, err := repository.NormalizePrefix(cfg.Prefix)
	if err != nil {
		return Config{}, err
	}
	cfg.Prefix = prefix
	cfg.Region = strings.TrimSpace(cfg.Region)
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	if cfg.Endpoint != "" {
		parsed, parseErr := url.Parse(cfg.Endpoint)
		if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return Config{}, errors.New("S3 endpoint must be an absolute HTTP(S) URL")
		}
	}
	return cfg, nil
}

func (store *Store) Put(ctx context.Context, object repository.PutObject) (repository.ObjectInfo, error) {
	if object.Body == nil {
		return repository.ObjectInfo{}, errors.New("object body must not be nil")
	}
	logicalKey, err := repository.ValidateKey(object.Key)
	if err != nil {
		return repository.ObjectInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return repository.ObjectInfo{}, err
	}
	key := store.objectKey(logicalKey)
	exists, _, err := store.head(ctx, key)
	if err != nil {
		return repository.ObjectInfo{}, err
	}
	if exists {
		return repository.ObjectInfo{}, fmt.Errorf("put %q: %w", logicalKey, repository.ErrObjectExists)
	}

	spooled, err := store.spool(ctx, logicalKey, object)
	if err != nil {
		return repository.ObjectInfo{}, err
	}
	defer os.Remove(spooled.path)
	defer spooled.file.Close()

	multipart := spooled.size >= store.options.multipartThreshold && spooled.size > 0
	if multipart {
		err = store.putMultipart(ctx, key, object.ContentType, spooled)
	} else {
		err = store.putSingle(ctx, key, object.ContentType, spooled)
	}
	if err != nil {
		return repository.ObjectInfo{}, fmt.Errorf("put %q: %w", logicalKey, err)
	}
	head, err := store.verifyPublished(ctx, key, spooled, !multipart)
	if err != nil {
		return repository.ObjectInfo{}, fmt.Errorf("verify published object %q: %w", logicalKey, err)
	}
	checksums := copyChecksums(object.Checksums)
	checksums["sha256"] = spooled.sha256Hex
	return repository.ObjectInfo{
		Key:        logicalKey,
		Size:       spooled.size,
		ModifiedAt: aws.ToTime(head.LastModified),
		Checksums:  checksums,
	}, nil
}

func (store *Store) Open(ctx context.Context, key string) (io.ReadCloser, repository.ObjectInfo, error) {
	logicalKey, err := repository.ValidateKey(key)
	if err != nil {
		return nil, repository.ObjectInfo{}, err
	}
	tracker := progress.NewTracker(store.progress, progress.PhaseDownload, logicalKey, 0)
	result, err := store.client.GetObject(ctx, &awss3.GetObjectInput{
		Bucket: aws.String(store.bucket),
		Key:    aws.String(store.objectKey(logicalKey)),
	})
	if err != nil {
		if isNotFound(err) {
			return nil, repository.ObjectInfo{}, fmt.Errorf("open object %q: %w", logicalKey, os.ErrNotExist)
		}
		return nil, repository.ObjectInfo{}, fmt.Errorf("open object %q: %w", logicalKey, err)
	}
	if result.Body == nil {
		return nil, repository.ObjectInfo{}, fmt.Errorf("open object %q: S3 returned an empty body", logicalKey)
	}
	checksums := make(map[string]string)
	if checksum := metadataValue(result.Metadata, checksumMetadataKey); checksum != "" {
		checksums["sha256"] = checksum
	}
	tracker.SetTotal(aws.ToInt64(result.ContentLength))
	return &progress.ReadCloser{
			Reader: progress.Reader{Source: result.Body, Tracker: tracker, DoneOnEOF: true},
			Closer: result.Body,
		}, repository.ObjectInfo{
			Key:        logicalKey,
			Size:       aws.ToInt64(result.ContentLength),
			ModifiedAt: aws.ToTime(result.LastModified),
			Checksums:  checksums,
		}, nil
}

func (store *Store) Delete(ctx context.Context, key string) error {
	logicalKey, err := repository.ValidateKey(key)
	if err != nil {
		return err
	}
	physicalKey := store.objectKey(logicalKey)
	exists, _, err := store.head(ctx, physicalKey)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("delete object %q: %w", logicalKey, os.ErrNotExist)
	}
	if _, err := store.client.DeleteObject(ctx, &awss3.DeleteObjectInput{
		Bucket: aws.String(store.bucket),
		Key:    aws.String(physicalKey),
	}); err != nil {
		return fmt.Errorf("delete object %q: %w", logicalKey, err)
	}
	return nil
}

func (store *Store) List(ctx context.Context, prefix string) ([]repository.ObjectInfo, error) {
	logicalPrefix := ""
	if prefix != "" {
		var err error
		logicalPrefix, err = repository.ValidateKey(strings.TrimSuffix(prefix, "/"))
		if err != nil {
			return nil, fmt.Errorf("invalid prefix: %w", err)
		}
	}
	physicalPrefix := store.listPrefix(logicalPrefix)
	label := "s3://" + store.bucket
	if physicalPrefix != "" {
		label += "/" + physicalPrefix
	}
	tracker := progress.NewTracker(store.progress, progress.PhaseList, label, 0)
	input := &awss3.ListObjectsV2Input{Bucket: aws.String(store.bucket), Prefix: aws.String(physicalPrefix)}
	var objects []repository.ObjectInfo
	for {
		page, err := store.client.ListObjectsV2(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("list repository objects: %w", err)
		}
		for _, object := range page.Contents {
			if object.Key == nil {
				continue
			}
			logical, ok := store.logicalKey(*object.Key)
			if !ok || (logicalPrefix != "" && logical != logicalPrefix && !strings.HasPrefix(logical, logicalPrefix+"/")) {
				continue
			}
			if _, err := repository.ValidateKey(logical); err != nil {
				return nil, fmt.Errorf("repository contains unsafe S3 key %q: %w", *object.Key, err)
			}
			objects = append(objects, repository.ObjectInfo{
				Key:        logical,
				Size:       aws.ToInt64(object.Size),
				ModifiedAt: aws.ToTime(object.LastModified),
			})
			tracker.Add(1)
		}
		if !aws.ToBool(page.IsTruncated) {
			break
		}
		if page.NextContinuationToken == nil {
			return nil, errors.New("list repository objects: truncated response has no continuation token")
		}
		input.ContinuationToken = page.NextContinuationToken
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Key < objects[j].Key })
	tracker.Done()
	return objects, nil
}

type spooledObject struct {
	file         *os.File
	path         string
	size         int64
	sha256Hex    string
	sha256Base64 string
}

func (store *Store) spool(ctx context.Context, key string, object repository.PutObject) (spooledObject, error) {
	tracker := progress.NewTracker(store.progress, progress.PhaseSpool, key, object.Size)
	if store.workingDir != "" {
		if err := os.MkdirAll(store.workingDir, 0o700); err != nil {
			return spooledObject{}, fmt.Errorf("create S3 working directory: %w", err)
		}
	}
	file, err := os.CreateTemp(store.workingDir, ".goarchive-s3-upload-*")
	if err != nil {
		return spooledObject{}, fmt.Errorf("create temporary S3 upload: %w", err)
	}
	filePath := file.Name()
	cleanup := func() {
		file.Close()
		os.Remove(filePath)
	}
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, hash), progress.Reader{
		Source:  contextReader{ctx: ctx, reader: object.Body},
		Tracker: tracker,
	})
	if err != nil {
		cleanup()
		return spooledObject{}, fmt.Errorf("spool object %q: %w", key, err)
	}
	if object.Size >= 0 && written != object.Size {
		cleanup()
		return spooledObject{}, fmt.Errorf("spool object %q: size is %d, expected %d", key, written, object.Size)
	}
	digest := hash.Sum(nil)
	checksum := hex.EncodeToString(digest)
	expected, err := checksumValue(object.Checksums, "sha256")
	if err != nil {
		cleanup()
		return spooledObject{}, fmt.Errorf("spool object %q: %w", key, err)
	}
	if expected != "" && !strings.EqualFold(expected, checksum) {
		cleanup()
		return spooledObject{}, fmt.Errorf("spool object %q: sha256 is %s, expected %s", key, checksum, expected)
	}
	if err := file.Sync(); err != nil {
		cleanup()
		return spooledObject{}, fmt.Errorf("sync temporary S3 upload %q: %w", key, err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return spooledObject{}, fmt.Errorf("rewind temporary S3 upload %q: %w", key, err)
	}
	tracker.Done()
	return spooledObject{
		file:         file,
		path:         filePath,
		size:         written,
		sha256Hex:    checksum,
		sha256Base64: base64.StdEncoding.EncodeToString(digest),
	}, nil
}

func (store *Store) putSingle(ctx context.Context, key, contentType string, object spooledObject) error {
	tracker := progress.NewTracker(store.progress, progress.PhaseUpload, store.logicalObjectName(key), object.size)
	if _, err := object.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	body := &progressReadSeeker{source: object.file, tracker: tracker}
	input := &awss3.PutObjectInput{
		Bucket:         aws.String(store.bucket),
		Key:            aws.String(key),
		Body:           body,
		ContentLength:  aws.Int64(object.size),
		ChecksumSHA256: aws.String(object.sha256Base64),
		IfNoneMatch:    aws.String("*"),
		Metadata:       map[string]string{checksumMetadataKey: object.sha256Hex},
	}
	if contentType != "" {
		input.ContentType = aws.String(contentType)
	}
	if _, err := store.client.PutObject(ctx, input, withPayloadSHA256(object.sha256Hex)); err != nil {
		if isPreconditionFailure(err) {
			return repository.ErrObjectExists
		}
		return err
	}
	tracker.Set(object.size)
	tracker.Done()
	return nil
}

type partDescriptor struct {
	number       int32
	offset       int64
	size         int64
	sha256Base64 string
	sha256Hex    string
	md5Base64    string
	md5Hex       string
}

// progressReadSeeker reports the furthest logical byte position read. Seeking
// backwards for an SDK retry does not make progress regress or count bytes a
// second time.
type progressReadSeeker struct {
	source   io.ReadSeeker
	tracker  *progress.Tracker
	offset   int64
	position int64
}

type payloadSHA256Middleware struct {
	hash string
}

func (*payloadSHA256Middleware) ID() string {
	return "GoArchivePrecomputedPayloadSHA256"
}

func (value *payloadSHA256Middleware) HandleFinalize(
	ctx context.Context,
	input middleware.FinalizeInput,
	next middleware.FinalizeHandler,
) (middleware.FinalizeOutput, middleware.Metadata, error) {
	return next.HandleFinalize(awsv4.SetPayloadHash(ctx, value.hash), input)
}

func withPayloadSHA256(hash string) func(*awss3.Options) {
	return func(options *awss3.Options) {
		options.APIOptions = append(options.APIOptions, func(stack *middleware.Stack) error {
			return stack.Finalize.Insert(
				&payloadSHA256Middleware{hash: hash},
				(&awsv4.ComputePayloadSHA256{}).ID(),
				middleware.Before,
			)
		})
	}
}

func (reader *progressReadSeeker) Read(buffer []byte) (int, error) {
	read, err := reader.source.Read(buffer)
	if read > 0 {
		reader.position += int64(read)
		reader.tracker.Set(reader.offset + reader.position)
	}
	return read, err
}

func (reader *progressReadSeeker) Seek(offset int64, whence int) (int64, error) {
	position, err := reader.source.Seek(offset, whence)
	if err == nil {
		reader.position = position
	}
	return position, err
}

func (store *Store) putMultipart(ctx context.Context, key, contentType string, object spooledObject) error {
	logicalName := store.logicalObjectName(key)
	preparation := progress.NewTracker(store.progress, progress.PhaseUploadPrepare, logicalName, object.size)
	preparation.SetDetailImmediate("Calculating multipart checksums")
	parts, err := describeParts(ctx, object.file, object.size, store.options.partSize, preparation)
	if err != nil {
		return err
	}
	preparation.SetDetailImmediate("Checking resumable uploads")
	uploadID, completed, err := store.findResumableUpload(ctx, key, parts)
	if err != nil {
		return err
	}
	if uploadID == "" {
		// Full-object metadata cannot be read from an incomplete multipart
		// upload. Omitting the digest here keeps resuming safe when matching
		// uploaded parts belong to a payload whose later bytes have changed;
		// every reused and new part is still verified independently below.
		input := &awss3.CreateMultipartUploadInput{
			Bucket:            aws.String(store.bucket),
			Key:               aws.String(key),
			ChecksumAlgorithm: types.ChecksumAlgorithmSha256,
		}
		if contentType != "" {
			input.ContentType = aws.String(contentType)
		}
		created, err := store.client.CreateMultipartUpload(ctx, input)
		if err != nil {
			return fmt.Errorf("create multipart upload: %w", err)
		}
		uploadID = aws.ToString(created.UploadId)
		if uploadID == "" {
			return errors.New("create multipart upload: S3 returned no upload ID")
		}
	}
	preparation.Done()
	tracker := progress.NewTracker(store.progress, progress.PhaseUpload, logicalName, object.size)
	var resumed int64
	for index := range completed {
		resumed += parts[index].size
	}
	tracker.Set(resumed)
	tracker.SetDetailImmediate("Uploading")

	for index := len(completed); index < len(parts); index++ {
		descriptor := parts[index]
		var uploaded *awss3.UploadPartOutput
		err := store.retryPart(ctx, func() error {
			section := io.NewSectionReader(object.file, descriptor.offset, descriptor.size)
			body := &progressReadSeeker{source: section, tracker: tracker, offset: descriptor.offset}
			result, err := store.client.UploadPart(ctx, &awss3.UploadPartInput{
				Bucket:            aws.String(store.bucket),
				Key:               aws.String(key),
				UploadId:          aws.String(uploadID),
				PartNumber:        aws.Int32(descriptor.number),
				Body:              body,
				ContentLength:     aws.Int64(descriptor.size),
				ContentMD5:        aws.String(descriptor.md5Base64),
				ChecksumAlgorithm: types.ChecksumAlgorithmSha256,
				ChecksumSHA256:    aws.String(descriptor.sha256Base64),
			}, withPayloadSHA256(descriptor.sha256Hex))
			if err != nil {
				return err
			}
			uploaded = result
			return nil
		})
		if err != nil {
			return fmt.Errorf("upload multipart part %d: %w", descriptor.number, err)
		}
		if uploaded == nil || uploaded.ETag == nil {
			return fmt.Errorf("upload multipart part %d: S3 returned no ETag", descriptor.number)
		}
		checksum := descriptor.sha256Base64
		if uploaded.ChecksumSHA256 != nil {
			checksum = *uploaded.ChecksumSHA256
		}
		completed = append(completed, types.CompletedPart{
			PartNumber:     aws.Int32(descriptor.number),
			ETag:           uploaded.ETag,
			ChecksumSHA256: aws.String(checksum),
		})
		tracker.Set(descriptor.offset + descriptor.size)
	}

	_, err = store.client.CompleteMultipartUpload(ctx, &awss3.CompleteMultipartUploadInput{
		Bucket:        aws.String(store.bucket),
		Key:           aws.String(key),
		UploadId:      aws.String(uploadID),
		IfNoneMatch:   aws.String("*"),
		MpuObjectSize: aws.Int64(object.size),
		MultipartUpload: &types.CompletedMultipartUpload{
			Parts: completed,
		},
	})
	if err != nil {
		if isPreconditionFailure(err) {
			_, _ = store.client.AbortMultipartUpload(ctx, &awss3.AbortMultipartUploadInput{
				Bucket: aws.String(store.bucket), Key: aws.String(key), UploadId: aws.String(uploadID),
			})
			return repository.ErrObjectExists
		}
		return fmt.Errorf("complete multipart upload: %w", err)
	}
	tracker.Done()
	return nil
}

func describeParts(
	ctx context.Context,
	file *os.File,
	size, partSize int64,
	tracker *progress.Tracker,
) ([]partDescriptor, error) {
	partSize, err := selectMultipartPartSize(size, partSize)
	if err != nil {
		return nil, err
	}
	count := 1 + (size-1)/partSize
	parts := make([]partDescriptor, 0, count)
	for offset, number := int64(0), int32(1); offset < size; offset, number = offset+partSize, number+1 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		partLength := min(partSize, size-offset)
		shaHash := sha256.New()
		md5Hash := md5.New()
		section := io.NewSectionReader(file, offset, partLength)
		written, err := io.Copy(io.MultiWriter(shaHash, md5Hash), progress.Reader{
			Source:  contextReader{ctx: ctx, reader: section},
			Tracker: tracker,
		})
		if err != nil {
			return nil, fmt.Errorf("read multipart part %d: %w", number, err)
		}
		if written != partLength {
			return nil, fmt.Errorf("read multipart part %d: read %d bytes, expected %d", number, written, partLength)
		}
		shaDigest := shaHash.Sum(nil)
		md5Digest := md5Hash.Sum(nil)
		parts = append(parts, partDescriptor{
			number:       number,
			offset:       offset,
			size:         partLength,
			sha256Base64: base64.StdEncoding.EncodeToString(shaDigest),
			sha256Hex:    hex.EncodeToString(shaDigest),
			md5Base64:    base64.StdEncoding.EncodeToString(md5Digest),
			md5Hex:       hex.EncodeToString(md5Digest),
		})
	}
	return parts, nil
}

func selectMultipartPartSize(size, preferred int64) (int64, error) {
	if size <= 0 {
		return 0, errors.New("multipart object size must be positive")
	}
	partSize := preferred
	required := 1 + (size-1)/maximumMultipartParts
	if required > partSize {
		partSize = required
	}
	if partSize > maximumMultipartPartSize {
		return 0, fmt.Errorf("object is too large for an S3 multipart upload: required part size is %d bytes", partSize)
	}
	return partSize, nil
}

func (store *Store) findResumableUpload(ctx context.Context, key string, expected []partDescriptor) (string, []types.CompletedPart, error) {
	uploads, err := store.listMultipartUploads(ctx, key)
	if err != nil {
		return "", nil, err
	}
	sort.SliceStable(uploads, func(i, j int) bool {
		return aws.ToTime(uploads[i].Initiated).After(aws.ToTime(uploads[j].Initiated))
	})
	for _, upload := range uploads {
		if aws.ToString(upload.Key) != key || upload.UploadId == nil || upload.ChecksumAlgorithm != types.ChecksumAlgorithmSha256 {
			continue
		}
		parts, err := store.listParts(ctx, key, *upload.UploadId)
		if err != nil {
			return "", nil, err
		}
		completed, compatible := compatibleParts(parts, expected)
		if compatible {
			return *upload.UploadId, completed, nil
		}
	}
	return "", nil, nil
}

func (store *Store) listMultipartUploads(ctx context.Context, key string) ([]types.MultipartUpload, error) {
	input := &awss3.ListMultipartUploadsInput{
		Bucket: aws.String(store.bucket),
		Prefix: aws.String(key),
	}
	var uploads []types.MultipartUpload
	for {
		page, err := store.client.ListMultipartUploads(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("list multipart uploads: %w", err)
		}
		uploads = append(uploads, page.Uploads...)
		if !aws.ToBool(page.IsTruncated) {
			break
		}
		if page.NextKeyMarker == nil || page.NextUploadIdMarker == nil {
			return nil, errors.New("list multipart uploads: truncated response has no continuation markers")
		}
		input.KeyMarker = page.NextKeyMarker
		input.UploadIdMarker = page.NextUploadIdMarker
	}
	return uploads, nil
}

func (store *Store) listParts(ctx context.Context, key, uploadID string) ([]types.Part, error) {
	input := &awss3.ListPartsInput{
		Bucket:   aws.String(store.bucket),
		Key:      aws.String(key),
		UploadId: aws.String(uploadID),
	}
	var parts []types.Part
	for {
		page, err := store.client.ListParts(ctx, input)
		if err != nil {
			return nil, fmt.Errorf("list multipart parts: %w", err)
		}
		parts = append(parts, page.Parts...)
		if !aws.ToBool(page.IsTruncated) {
			break
		}
		if page.NextPartNumberMarker == nil {
			return nil, errors.New("list multipart parts: truncated response has no part marker")
		}
		input.PartNumberMarker = page.NextPartNumberMarker
	}
	sort.Slice(parts, func(i, j int) bool { return aws.ToInt32(parts[i].PartNumber) < aws.ToInt32(parts[j].PartNumber) })
	return parts, nil
}

func compatibleParts(existing []types.Part, expected []partDescriptor) ([]types.CompletedPart, bool) {
	if len(existing) > len(expected) {
		return nil, false
	}
	completed := make([]types.CompletedPart, 0, len(existing))
	for index, part := range existing {
		expectedPart := expected[index]
		if aws.ToInt32(part.PartNumber) != expectedPart.number || aws.ToInt64(part.Size) != expectedPart.size || part.ETag == nil {
			return nil, false
		}
		checksumMatches := part.ChecksumSHA256 != nil && *part.ChecksumSHA256 == expectedPart.sha256Base64
		if !checksumMatches && part.ChecksumMD5 != nil {
			checksumMatches = *part.ChecksumMD5 == expectedPart.md5Base64
		}
		if !checksumMatches {
			checksumMatches = strings.EqualFold(strings.Trim(*part.ETag, "\""), expectedPart.md5Hex)
		}
		if !checksumMatches {
			return nil, false
		}
		completed = append(completed, types.CompletedPart{
			PartNumber:     part.PartNumber,
			ETag:           part.ETag,
			ChecksumSHA256: aws.String(expectedPart.sha256Base64),
		})
	}
	return completed, true
}

func (store *Store) retryPart(ctx context.Context, operation func() error) error {
	var last error
	for attempt := 1; attempt <= store.options.maxPartAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		last = operation()
		if last == nil {
			return nil
		}
		if isPreconditionFailure(last) || isNotFound(last) || attempt == store.options.maxPartAttempts {
			return last
		}
		delay := store.options.retryBaseDelay * time.Duration(1<<(attempt-1))
		if err := store.options.sleep(ctx, delay); err != nil {
			return err
		}
	}
	return last
}

func (store *Store) verifyPublished(ctx context.Context, key string, object spooledObject, expectChecksumMetadata bool) (*awss3.HeadObjectOutput, error) {
	exists, result, err := store.head(ctx, key)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, errors.New("published object is missing")
	}
	if aws.ToInt64(result.ContentLength) != object.size {
		return nil, fmt.Errorf("size is %d, expected %d", aws.ToInt64(result.ContentLength), object.size)
	}
	if checksum := metadataValue(result.Metadata, checksumMetadataKey); expectChecksumMetadata && !strings.EqualFold(checksum, object.sha256Hex) {
		return nil, fmt.Errorf("sha256 metadata is %q, expected %s", checksum, object.sha256Hex)
	}
	return result, nil
}

func (store *Store) head(ctx context.Context, key string) (bool, *awss3.HeadObjectOutput, error) {
	result, err := store.client.HeadObject(ctx, &awss3.HeadObjectInput{
		Bucket: aws.String(store.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		if isNotFound(err) {
			return false, nil, nil
		}
		return false, nil, fmt.Errorf("head S3 object %q: %w", key, err)
	}
	return true, result, nil
}

func (store *Store) objectKey(logical string) string {
	if store.prefix == "" {
		return logical
	}
	return path.Join(store.prefix, logical)
}

func (store *Store) listPrefix(logical string) string {
	if store.prefix == "" {
		return logical
	}
	if logical == "" {
		return store.prefix + "/"
	}
	return path.Join(store.prefix, logical)
}

func (store *Store) logicalKey(physical string) (string, bool) {
	if store.prefix == "" {
		return physical, true
	}
	prefix := store.prefix + "/"
	if !strings.HasPrefix(physical, prefix) {
		return "", false
	}
	return strings.TrimPrefix(physical, prefix), true
}

func (store *Store) logicalObjectName(physical string) string {
	if logical, ok := store.logicalKey(physical); ok {
		return logical
	}
	return physical
}

func isNotFound(err error) bool {
	var apiError smithy.APIError
	if errors.As(err, &apiError) {
		switch apiError.ErrorCode() {
		case "NoSuchKey", "NotFound", "NoSuchUpload":
			return true
		}
	}
	var responseError *smithyhttp.ResponseError
	return errors.As(err, &responseError) && responseError.HTTPStatusCode() == 404
}

func isPreconditionFailure(err error) bool {
	var apiError smithy.APIError
	if errors.As(err, &apiError) {
		switch apiError.ErrorCode() {
		case "PreconditionFailed", "ConditionalRequestConflict":
			return true
		}
	}
	var responseError *smithyhttp.ResponseError
	if errors.As(err, &responseError) {
		return responseError.HTTPStatusCode() == 409 || responseError.HTTPStatusCode() == 412
	}
	return false
}

func metadataValue(values map[string]string, key string) string {
	for candidate, value := range values {
		if strings.EqualFold(candidate, key) {
			return value
		}
	}
	return ""
}

func checksumValue(values map[string]string, algorithm string) (string, error) {
	var found string
	for key, value := range values {
		if strings.EqualFold(key, algorithm) {
			if found != "" && !strings.EqualFold(found, value) {
				return "", fmt.Errorf("conflicting %s checksums", algorithm)
			}
			found = value
		}
	}
	return found, nil
}

func copyChecksums(values map[string]string) map[string]string {
	result := make(map[string]string, len(values)+1)
	for key, value := range values {
		result[strings.ToLower(key)] = value
	}
	return result
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (reader contextReader) Read(buffer []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.reader.Read(buffer)
}

func sleepContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
