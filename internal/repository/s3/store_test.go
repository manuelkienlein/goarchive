package s3repo

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/manuelkienlein/goarchive/internal/progress"
	"github.com/manuelkienlein/goarchive/internal/repository"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsv4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awss3 "github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

func TestStorePutOpenListAndDeleteSingleObject(t *testing.T) {
	api := newFakeClient()
	store := testStore(t, api, options{
		partSize:           minimumMultipartPartSize,
		multipartThreshold: 1024,
		maxPartAttempts:    3,
		sleep:              noSleep,
	})
	contents := []byte("archive payload")
	digest := sha256.Sum256(contents)

	info, err := store.Put(context.Background(), repository.PutObject{
		Key:         "archives/data.bin",
		Body:        bytes.NewReader(contents),
		Size:        int64(len(contents)),
		ContentType: "application/octet-stream",
		Checksums:   map[string]string{"SHA256": hex.EncodeToString(digest[:])},
	})
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	if info.Key != "archives/data.bin" || info.Size != int64(len(contents)) || info.Checksums["sha256"] != hex.EncodeToString(digest[:]) {
		t.Errorf("Put() info = %#v", info)
	}
	stored := api.objects["family/archives/data.bin"]
	if string(stored.data) != string(contents) || stored.metadata[checksumMetadataKey] != hex.EncodeToString(digest[:]) {
		t.Errorf("physical S3 object = %#v", stored)
	}

	reader, opened, err := store.Open(context.Background(), "archives/data.bin")
	if err != nil {
		t.Fatal(err)
	}
	read, readErr := io.ReadAll(reader)
	closeErr := reader.Close()
	if readErr != nil || closeErr != nil || string(read) != string(contents) || opened.Size != int64(len(contents)) {
		t.Errorf("Open() = %q, %#v, %v, %v", read, opened, readErr, closeErr)
	}
	listed, err := store.List(context.Background(), "archives")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Key != "archives/data.bin" {
		t.Errorf("List() = %#v", listed)
	}
	if _, err := store.Put(context.Background(), repository.PutObject{
		Key: "archives/data.bin", Body: strings.NewReader("other"), Size: 5,
	}); !errors.Is(err, repository.ErrObjectExists) {
		t.Fatalf("second Put() error = %v, want ErrObjectExists", err)
	}
	if err := store.Delete(context.Background(), "archives/data.bin"); err != nil {
		t.Fatal(err)
	}
	if _, exists := api.objects["family/archives/data.bin"]; exists {
		t.Fatal("Delete() retained physical object")
	}
}

func TestStoreReportsSpoolUploadAndDownloadProgress(t *testing.T) {
	api := newFakeClient()
	var events []progress.Event
	store, err := newWithClient(Config{
		Bucket: "bucket", Prefix: "family", WorkingDir: t.TempDir(),
		Progress: progress.ReporterFunc(func(event progress.Event) {
			events = append(events, event)
		}),
	}, api, options{
		partSize: minimumMultipartPartSize, multipartThreshold: 1024, maxPartAttempts: 1, sleep: noSleep,
	})
	if err != nil {
		t.Fatal(err)
	}
	contents := []byte("progress payload")
	if _, err := store.Put(context.Background(), repository.PutObject{
		Key: "data.bin", Body: bytes.NewReader(contents), Size: int64(len(contents)),
	}); err != nil {
		t.Fatal(err)
	}
	reader, _, err := store.Open(context.Background(), "data.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(reader); err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}

	for _, phase := range []progress.Phase{progress.PhaseSpool, progress.PhaseUpload, progress.PhaseDownload} {
		found := false
		for _, event := range events {
			if event.Phase == phase && event.Done && event.Current == int64(len(contents)) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("events %#v contain no completed %s event", events, phase)
		}
	}
}

func TestProgressReadSeekerTracksReadsWithoutRegressingOnRetry(t *testing.T) {
	var events []progress.Event
	tracker := progress.NewTracker(progress.ReporterFunc(func(event progress.Event) {
		events = append(events, event)
	}), progress.PhaseUpload, "part.zip", 16)
	reader := &progressReadSeeker{
		source:  bytes.NewReader([]byte("abcdef")),
		tracker: tracker,
		offset:  10,
	}
	buffer := make([]byte, 3)
	if read, err := reader.Read(buffer); err != nil || read != 3 {
		t.Fatalf("first Read() = %d, %v", read, err)
	}
	tracker.SetDetailImmediate("first read")
	if current := events[len(events)-1].Current; current != 13 {
		t.Fatalf("first progress = %d, want 13", current)
	}

	if _, err := reader.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	if read, err := reader.Read(buffer[:2]); err != nil || read != 2 {
		t.Fatalf("retry Read() = %d, %v", read, err)
	}
	tracker.SetDetailImmediate("retry read")
	if current := events[len(events)-1].Current; current != 13 {
		t.Fatalf("retry regressed progress to %d", current)
	}

	if read, err := reader.Read(buffer); err != nil || read != 3 {
		t.Fatalf("final Read() = %d, %v", read, err)
	}
	if read, err := reader.Read(buffer); err != nil && !errors.Is(err, io.EOF) || read != 1 {
		t.Fatalf("tail Read() = %d, %v", read, err)
	}
	tracker.SetDetailImmediate("complete")
	if current := events[len(events)-1].Current; current != 16 {
		t.Fatalf("final progress = %d, want 16", current)
	}
}

func TestPayloadSHA256MiddlewareUsesPrecomputedHash(t *testing.T) {
	want := strings.Repeat("a", 64)
	called := false
	next := middleware.FinalizeHandlerFunc(func(ctx context.Context, _ middleware.FinalizeInput) (
		middleware.FinalizeOutput,
		middleware.Metadata,
		error,
	) {
		called = true
		if got := awsv4.GetPayloadHash(ctx); got != want {
			t.Errorf("payload hash = %q, want %q", got, want)
		}
		return middleware.FinalizeOutput{}, middleware.Metadata{}, nil
	})
	if _, _, err := (&payloadSHA256Middleware{hash: want}).HandleFinalize(
		context.Background(), middleware.FinalizeInput{}, next,
	); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("payload hash middleware did not call the next handler")
	}

	options := awss3.Options{}
	withPayloadSHA256(want)(&options)
	stack := middleware.NewStack(t.Name(), smithyhttp.NewStackRequest)
	if err := stack.Finalize.Add(&awsv4.ComputePayloadSHA256{}, middleware.After); err != nil {
		t.Fatal(err)
	}
	for _, apiOption := range options.APIOptions {
		if err := apiOption(stack); err != nil {
			t.Fatalf("apply payload hash API option: %v", err)
		}
	}
	ids := stack.Finalize.List()
	if len(ids) != 2 || ids[0] != "GoArchivePrecomputedPayloadSHA256" || ids[1] != (&awsv4.ComputePayloadSHA256{}).ID() {
		t.Errorf("finalize middleware order = %#v", ids)
	}
}

func TestStoreMultipartReportsPreparationBeforeStreamingUpload(t *testing.T) {
	api := newFakeClient()
	var events []progress.Event
	store, err := newWithClient(Config{
		Bucket: "bucket", Prefix: "family", WorkingDir: t.TempDir(),
		Progress: progress.ReporterFunc(func(event progress.Event) {
			events = append(events, event)
		}),
	}, api, options{
		partSize: minimumMultipartPartSize, multipartThreshold: 1, maxPartAttempts: 1, sleep: noSleep,
	})
	if err != nil {
		t.Fatal(err)
	}
	contents := bytes.Repeat([]byte("x"), minimumMultipartPartSize+1024)
	if _, err := store.Put(context.Background(), repository.PutObject{
		Key: "archives/data/part-0001.zip", Body: bytes.NewReader(contents), Size: int64(len(contents)),
	}); err != nil {
		t.Fatal(err)
	}

	preparationDoneAt, uploadStartedAt := -1, -1
	var prepared, uploaded progress.Event
	for index, event := range events {
		switch event.Phase {
		case progress.PhaseUploadPrepare:
			if event.Done {
				prepared = event
				preparationDoneAt = index
			}
		case progress.PhaseUpload:
			if uploadStartedAt < 0 {
				uploadStartedAt = index
			}
			if event.Done {
				uploaded = event
			}
		}
	}
	want := int64(len(contents))
	if preparationDoneAt < 0 || prepared.Current != want || prepared.Total != want {
		t.Errorf("multipart preparation = %#v at %d", prepared, preparationDoneAt)
	}
	if uploadStartedAt <= preparationDoneAt || !uploaded.Done || uploaded.Current != want || uploaded.Total != want {
		t.Errorf("multipart upload = %#v at %d after preparation %d", uploaded, uploadStartedAt, preparationDoneAt)
	}
}

func TestStoreMultipartRetriesAndResumesMatchingParts(t *testing.T) {
	api := newFakeClient()
	api.failUploads[2] = 3
	store := testStore(t, api, options{
		partSize:           minimumMultipartPartSize,
		multipartThreshold: 1,
		maxPartAttempts:    3,
		retryBaseDelay:     0,
		sleep:              noSleep,
	})
	contents := bytes.Repeat([]byte("resume-me"), (11*1024*1024)/len("resume-me")+1)
	contents = contents[:11*1024*1024]
	object := repository.PutObject{Key: "large.bin", Body: bytes.NewReader(contents), Size: int64(len(contents))}

	if _, err := store.Put(context.Background(), object); err == nil || !strings.Contains(err.Error(), "part 2") {
		t.Fatalf("first Put() error = %v, want interrupted part 2", err)
	}
	if api.createMultipartCalls != 1 || api.uploadPartCalls[1] != 1 || api.uploadPartCalls[2] != 3 {
		t.Fatalf("first multipart calls = create:%d parts:%v", api.createMultipartCalls, api.uploadPartCalls)
	}
	api.failUploads[2] = 0
	object.Body = bytes.NewReader(contents)
	info, err := store.Put(context.Background(), object)
	if err != nil {
		t.Fatalf("resumed Put() error = %v", err)
	}
	if info.Size != int64(len(contents)) || api.createMultipartCalls != 1 {
		t.Errorf("resumed upload created a new upload: info=%#v creates=%d", info, api.createMultipartCalls)
	}
	if api.uploadPartCalls[1] != 1 {
		t.Errorf("matching part 1 was uploaded again: calls=%d", api.uploadPartCalls[1])
	}
	if string(api.objects["family/large.bin"].data) != string(contents) {
		t.Error("completed multipart object differs from input")
	}
	if len(api.uploads) != 0 {
		t.Errorf("completed multipart upload remains: %#v", api.uploads)
	}
}

func TestStoreMultipartDoesNotResumeMismatchedPart(t *testing.T) {
	api := newFakeClient()
	api.uploads["old"] = &fakeUpload{
		key:       "family/large.bin",
		initiated: time.Now(),
		parts: map[int32]fakePart{
			1: {data: bytes.Repeat([]byte("x"), minimumMultipartPartSize), etag: "\"wrong\"", checksum: "wrong"},
		},
	}
	store := testStore(t, api, options{
		partSize:           minimumMultipartPartSize,
		multipartThreshold: 1,
		maxPartAttempts:    1,
		sleep:              noSleep,
	})
	contents := bytes.Repeat([]byte("y"), minimumMultipartPartSize+1)
	if _, err := store.Put(context.Background(), repository.PutObject{
		Key: "large.bin", Body: bytes.NewReader(contents), Size: int64(len(contents)),
	}); err != nil {
		t.Fatal(err)
	}
	if api.createMultipartCalls != 1 {
		t.Errorf("mismatched upload was resumed instead of creating a new one")
	}
	if _, exists := api.uploads["old"]; !exists {
		t.Error("foreign mismatched upload was modified")
	}
}

func TestStoreRejectsInvalidInputsAndHonorsCancellation(t *testing.T) {
	api := newFakeClient()
	store := testStore(t, api, options{
		partSize:           minimumMultipartPartSize,
		multipartThreshold: 1024,
		maxPartAttempts:    1,
		sleep:              noSleep,
	})
	for _, key := range []string{"", "../outside", "/absolute", "bad\\key"} {
		if _, err := store.Put(context.Background(), repository.PutObject{Key: key, Body: strings.NewReader("")}); err == nil {
			t.Errorf("Put(%q) succeeded", key)
		}
	}
	if _, err := store.Put(context.Background(), repository.PutObject{
		Key: "bad-size", Body: strings.NewReader("data"), Size: 10,
	}); err == nil {
		t.Error("Put() accepted wrong size")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.Put(ctx, repository.PutObject{Key: "canceled", Body: strings.NewReader("data"), Size: 4}); !errors.Is(err, context.Canceled) {
		t.Errorf("Put(canceled) error = %v", err)
	}
}

func TestStoreRejectsInvalidEndpoint(t *testing.T) {
	_, err := newWithClient(Config{Bucket: "bucket", Endpoint: "://invalid"}, newFakeClient(), options{
		partSize: minimumMultipartPartSize, multipartThreshold: 1024, maxPartAttempts: 1, sleep: noSleep,
	})
	if err == nil || !strings.Contains(err.Error(), "HTTP(S)") {
		t.Fatalf("newWithClient() error = %v, want endpoint validation error", err)
	}
}

func TestSelectMultipartPartSizeKeepsPartCountWithinS3Limit(t *testing.T) {
	size := int64(defaultMultipartPartSize*maximumMultipartParts + 1)
	partSize, err := selectMultipartPartSize(size, defaultMultipartPartSize)
	if err != nil {
		t.Fatal(err)
	}
	if count := 1 + (size-1)/partSize; count > maximumMultipartParts {
		t.Errorf("selected part size %d produces %d parts", partSize, count)
	}
	if partSize <= defaultMultipartPartSize {
		t.Errorf("selected part size = %d, want adaptive increase", partSize)
	}
}

func testStore(t *testing.T, api *fakeClient, configured options) *Store {
	t.Helper()
	store, err := newWithClient(Config{
		Bucket: "bucket", Prefix: "family", WorkingDir: t.TempDir(),
	}, api, configured)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func noSleep(context.Context, time.Duration) error { return nil }

type fakeObject struct {
	data         []byte
	metadata     map[string]string
	contentType  string
	lastModified time.Time
}

type fakePart struct {
	data     []byte
	etag     string
	checksum string
}

type fakeUpload struct {
	key         string
	metadata    map[string]string
	contentType string
	initiated   time.Time
	parts       map[int32]fakePart
}

type fakeClient struct {
	objects              map[string]fakeObject
	uploads              map[string]*fakeUpload
	nextUpload           int
	createMultipartCalls int
	uploadPartCalls      map[int32]int
	failUploads          map[int32]int
}

func newFakeClient() *fakeClient {
	return &fakeClient{
		objects:         make(map[string]fakeObject),
		uploads:         make(map[string]*fakeUpload),
		uploadPartCalls: make(map[int32]int),
		failUploads:     make(map[int32]int),
	}
}

func (client *fakeClient) HeadObject(_ context.Context, input *awss3.HeadObjectInput, _ ...func(*awss3.Options)) (*awss3.HeadObjectOutput, error) {
	object, exists := client.objects[aws.ToString(input.Key)]
	if !exists {
		return nil, apiError("NotFound")
	}
	return &awss3.HeadObjectOutput{
		ContentLength: aws.Int64(int64(len(object.data))),
		LastModified:  aws.Time(object.lastModified),
		Metadata:      cloneMap(object.metadata),
	}, nil
}

func (client *fakeClient) PutObject(_ context.Context, input *awss3.PutObjectInput, _ ...func(*awss3.Options)) (*awss3.PutObjectOutput, error) {
	key := aws.ToString(input.Key)
	if _, exists := client.objects[key]; exists && aws.ToString(input.IfNoneMatch) == "*" {
		return nil, apiError("PreconditionFailed")
	}
	data, err := io.ReadAll(input.Body)
	if err != nil {
		return nil, err
	}
	client.objects[key] = fakeObject{
		data: data, metadata: cloneMap(input.Metadata), contentType: aws.ToString(input.ContentType), lastModified: time.Now(),
	}
	return &awss3.PutObjectOutput{}, nil
}

func (client *fakeClient) GetObject(_ context.Context, input *awss3.GetObjectInput, _ ...func(*awss3.Options)) (*awss3.GetObjectOutput, error) {
	object, exists := client.objects[aws.ToString(input.Key)]
	if !exists {
		return nil, apiError("NoSuchKey")
	}
	return &awss3.GetObjectOutput{
		Body: io.NopCloser(bytes.NewReader(object.data)), ContentLength: aws.Int64(int64(len(object.data))),
		LastModified: aws.Time(object.lastModified), Metadata: cloneMap(object.metadata),
	}, nil
}

func (client *fakeClient) DeleteObject(_ context.Context, input *awss3.DeleteObjectInput, _ ...func(*awss3.Options)) (*awss3.DeleteObjectOutput, error) {
	delete(client.objects, aws.ToString(input.Key))
	return &awss3.DeleteObjectOutput{}, nil
}

func (client *fakeClient) ListObjectsV2(_ context.Context, input *awss3.ListObjectsV2Input, _ ...func(*awss3.Options)) (*awss3.ListObjectsV2Output, error) {
	prefix := aws.ToString(input.Prefix)
	keys := make([]string, 0, len(client.objects))
	for key := range client.objects {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	result := &awss3.ListObjectsV2Output{}
	for _, key := range keys {
		object := client.objects[key]
		result.Contents = append(result.Contents, types.Object{
			Key: aws.String(key), Size: aws.Int64(int64(len(object.data))), LastModified: aws.Time(object.lastModified),
		})
	}
	return result, nil
}

func (client *fakeClient) CreateMultipartUpload(_ context.Context, input *awss3.CreateMultipartUploadInput, _ ...func(*awss3.Options)) (*awss3.CreateMultipartUploadOutput, error) {
	client.createMultipartCalls++
	client.nextUpload++
	id := fmt.Sprintf("upload-%d", client.nextUpload)
	client.uploads[id] = &fakeUpload{
		key: aws.ToString(input.Key), metadata: cloneMap(input.Metadata), contentType: aws.ToString(input.ContentType),
		initiated: time.Now(), parts: make(map[int32]fakePart),
	}
	return &awss3.CreateMultipartUploadOutput{UploadId: aws.String(id)}, nil
}

func (client *fakeClient) ListMultipartUploads(_ context.Context, input *awss3.ListMultipartUploadsInput, _ ...func(*awss3.Options)) (*awss3.ListMultipartUploadsOutput, error) {
	result := &awss3.ListMultipartUploadsOutput{}
	for id, upload := range client.uploads {
		if strings.HasPrefix(upload.key, aws.ToString(input.Prefix)) {
			result.Uploads = append(result.Uploads, types.MultipartUpload{
				Key: aws.String(upload.key), UploadId: aws.String(id), Initiated: aws.Time(upload.initiated),
				ChecksumAlgorithm: types.ChecksumAlgorithmSha256,
			})
		}
	}
	return result, nil
}

func (client *fakeClient) ListParts(_ context.Context, input *awss3.ListPartsInput, _ ...func(*awss3.Options)) (*awss3.ListPartsOutput, error) {
	upload, exists := client.uploads[aws.ToString(input.UploadId)]
	if !exists {
		return nil, apiError("NoSuchUpload")
	}
	numbers := make([]int, 0, len(upload.parts))
	for number := range upload.parts {
		numbers = append(numbers, int(number))
	}
	sort.Ints(numbers)
	result := &awss3.ListPartsOutput{}
	for _, raw := range numbers {
		number := int32(raw)
		part := upload.parts[number]
		result.Parts = append(result.Parts, types.Part{
			PartNumber: aws.Int32(number), Size: aws.Int64(int64(len(part.data))), ETag: aws.String(part.etag),
			ChecksumSHA256: aws.String(part.checksum),
		})
	}
	return result, nil
}

func (client *fakeClient) UploadPart(_ context.Context, input *awss3.UploadPartInput, _ ...func(*awss3.Options)) (*awss3.UploadPartOutput, error) {
	number := aws.ToInt32(input.PartNumber)
	client.uploadPartCalls[number]++
	if client.failUploads[number] > 0 {
		client.failUploads[number]--
		return nil, errors.New("transient upload failure")
	}
	upload, exists := client.uploads[aws.ToString(input.UploadId)]
	if !exists {
		return nil, apiError("NoSuchUpload")
	}
	data, err := io.ReadAll(input.Body)
	if err != nil {
		return nil, err
	}
	md5Digest := md5.Sum(data)
	shaDigest := sha256.Sum256(data)
	etag := "\"" + hex.EncodeToString(md5Digest[:]) + "\""
	checksum := base64.StdEncoding.EncodeToString(shaDigest[:])
	upload.parts[number] = fakePart{data: data, etag: etag, checksum: checksum}
	return &awss3.UploadPartOutput{ETag: aws.String(etag), ChecksumSHA256: aws.String(checksum)}, nil
}

func (client *fakeClient) CompleteMultipartUpload(_ context.Context, input *awss3.CompleteMultipartUploadInput, _ ...func(*awss3.Options)) (*awss3.CompleteMultipartUploadOutput, error) {
	key := aws.ToString(input.Key)
	if _, exists := client.objects[key]; exists && aws.ToString(input.IfNoneMatch) == "*" {
		return nil, apiError("PreconditionFailed")
	}
	uploadID := aws.ToString(input.UploadId)
	upload, exists := client.uploads[uploadID]
	if !exists {
		return nil, apiError("NoSuchUpload")
	}
	var data []byte
	for _, completed := range input.MultipartUpload.Parts {
		part, exists := upload.parts[aws.ToInt32(completed.PartNumber)]
		if !exists {
			return nil, apiError("InvalidPart")
		}
		data = append(data, part.data...)
	}
	client.objects[key] = fakeObject{
		data: data, metadata: cloneMap(upload.metadata), contentType: upload.contentType, lastModified: time.Now(),
	}
	delete(client.uploads, uploadID)
	return &awss3.CompleteMultipartUploadOutput{}, nil
}

func (client *fakeClient) AbortMultipartUpload(_ context.Context, input *awss3.AbortMultipartUploadInput, _ ...func(*awss3.Options)) (*awss3.AbortMultipartUploadOutput, error) {
	delete(client.uploads, aws.ToString(input.UploadId))
	return &awss3.AbortMultipartUploadOutput{}, nil
}

func apiError(code string) error {
	return &smithy.GenericAPIError{Code: code, Message: code}
}

func cloneMap(input map[string]string) map[string]string {
	result := make(map[string]string, len(input))
	for key, value := range input {
		result[key] = value
	}
	return result
}
