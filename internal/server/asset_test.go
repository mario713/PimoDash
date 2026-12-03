package server_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/timestamppb"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/assets"
)

var (
	storedAt    = time.Date(2026, 11, 30, 18, 45, 0, 0, time.UTC)
	storedImage = assets.Asset{
		ID:        "photo.png",
		Kind:      assets.KindImage,
		MediaType: "image/png",
		Size:      123456,
		SHA256:    "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
		CreatedAt: storedAt,
	}
	storedFont = assets.Asset{
		ID:        "inter.ttf",
		Kind:      assets.KindFont,
		MediaType: "font/ttf",
		Size:      310000,
		SHA256:    "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae",
		CreatedAt: storedAt.Add(time.Minute),
	}
)

func pbStoredImage() *pimodashv1.Asset {
	return &pimodashv1.Asset{
		Id:        "photo.png",
		Kind:      pimodashv1.AssetKind_ASSET_KIND_IMAGE,
		MediaType: "image/png",
		SizeBytes: 123456,
		Sha256:    "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
		CreatedAt: timestamppb.New(storedAt),
	}
}

func pbStoredFont() *pimodashv1.Asset {
	return &pimodashv1.Asset{
		Id:        "inter.ttf",
		Kind:      pimodashv1.AssetKind_ASSET_KIND_FONT,
		MediaType: "font/ttf",
		SizeBytes: 310000,
		Sha256:    "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae",
		CreatedAt: timestamppb.New(storedAt.Add(time.Minute)),
	}
}

func patterned(size int) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*31 + i>>8)
	}
	return data
}

func TestUploadAssetReassemblesChunks(t *testing.T) {
	content := patterned(300_000)
	cases := map[string][]int{
		"single chunk":        {len(content)},
		"single byte chunks":  {1, 1, 1, len(content) - 3},
		"uneven chunks":       {7, 511, 512, 513, 65_536, 100_000, len(content) - 167_079},
		"many equal chunks":   {30_000, 30_000, 30_000, 30_000, 30_000, 30_000, 30_000, 30_000, 30_000, 30_000},
		"large leading chunk": {299_999, 1},
	}
	f := newFixture()
	f.assets.put = storedImage
	client := pimodashv1.NewAssetServiceClient(f.connect(t))

	for name, sizes := range cases {
		t.Run(name, func(t *testing.T) {
			messages := []*pimodashv1.UploadAssetRequest{uploadHeader("photo.png")}
			offset := 0
			for _, size := range sizes {
				messages = append(messages, uploadChunk(content[offset:offset+size]))
				offset += size
			}
			require.Equal(t, len(content), offset)

			got, err := uploadAsset(testContext(t), client, messages...)
			require.NoError(t, err)

			requireProto(t, &pimodashv1.UploadAssetResponse{Asset: pbStoredImage()}, got)
			calls := f.assets.takeCalls()
			require.Len(t, calls, 1)
			put := calls[0].(putCall)
			require.Equal(t, "photo.png", put.ID)
			require.Equal(t, codes.OK, put.ReadCode)
			require.True(t, bytes.Equal(content, put.Content))
		})
	}
}

func TestUploadAssetWithoutChunksStoresEmptyContent(t *testing.T) {
	f := newFixture()
	f.assets.put = storedFont
	client := pimodashv1.NewAssetServiceClient(f.connect(t))

	got, err := uploadAsset(testContext(t), client, uploadHeader("inter.ttf"))
	require.NoError(t, err)

	requireProto(t, &pimodashv1.UploadAssetResponse{Asset: pbStoredFont()}, got)
	require.Equal(t, []any{putCall{ID: "inter.ttf", Content: []byte{}}}, f.assets.takeCalls())
}

func TestUploadAssetStreamOrdering(t *testing.T) {
	f := newFixture()
	client := pimodashv1.NewAssetServiceClient(f.connect(t))

	t.Run("empty stream", func(t *testing.T) {
		_, err := uploadAsset(testContext(t), client)
		requireCode(t, codes.InvalidArgument, err)
		require.Empty(t, f.assets.takeCalls())
	})
	t.Run("chunk before header", func(t *testing.T) {
		_, err := uploadAsset(testContext(t), client, uploadChunk([]byte("data")), uploadHeader("photo.png"))
		requireCode(t, codes.InvalidArgument, err)
		require.Empty(t, f.assets.takeCalls())
	})
	t.Run("second header", func(t *testing.T) {
		_, err := uploadAsset(testContext(t), client,
			uploadHeader("photo.png"), uploadChunk([]byte("data")), uploadHeader("other.png"), uploadChunk([]byte("more")))
		requireCode(t, codes.InvalidArgument, err)
		require.Equal(t, []any{putCall{ID: "photo.png", Content: []byte("data"), ReadCode: codes.InvalidArgument}}, f.assets.takeCalls())
	})
	t.Run("invalid header id", func(t *testing.T) {
		_, err := uploadAsset(testContext(t), client, uploadHeader("../etc/passwd"), uploadChunk([]byte("data")))
		requireCode(t, codes.InvalidArgument, err)
		require.Empty(t, f.assets.takeCalls())
	})
	t.Run("empty chunk", func(t *testing.T) {
		_, err := uploadAsset(testContext(t), client, uploadHeader("photo.png"), uploadChunk([]byte("data")), uploadChunk(nil))
		requireCode(t, codes.InvalidArgument, err)
		require.Equal(t, []any{putCall{ID: "photo.png", Content: []byte("data"), ReadCode: codes.InvalidArgument}}, f.assets.takeCalls())
	})
	t.Run("message without part", func(t *testing.T) {
		_, err := uploadAsset(testContext(t), client, uploadHeader("photo.png"), &pimodashv1.UploadAssetRequest{})
		requireCode(t, codes.InvalidArgument, err)
		require.Equal(t, []any{putCall{ID: "photo.png", Content: []byte{}, ReadCode: codes.InvalidArgument}}, f.assets.takeCalls())
	})
	t.Run("first message without part", func(t *testing.T) {
		_, err := uploadAsset(testContext(t), client, &pimodashv1.UploadAssetRequest{})
		requireCode(t, codes.InvalidArgument, err)
		require.Empty(t, f.assets.takeCalls())
	})
}

func TestUploadAssetAbortsWhenTheClientCancels(t *testing.T) {
	f := newFixture()
	f.assets.receiving = make(chan struct{})
	client := pimodashv1.NewAssetServiceClient(f.connect(t))
	ctx, cancel := context.WithCancel(testContext(t))
	stream, err := client.UploadAsset(ctx)
	require.NoError(t, err)
	require.NoError(t, stream.Send(uploadHeader("photo.png")))
	require.NoError(t, stream.Send(uploadChunk([]byte("partial"))))
	select {
	case <-f.assets.receiving:
	case <-ctx.Done():
		require.FailNow(t, "the store never received the first chunk")
	}

	cancel()
	requireCode(t, codes.Canceled, stream.RecvMsg(&pimodashv1.UploadAssetResponse{}))

	var calls []any
	require.Eventually(t, func() bool {
		calls = append(calls, f.assets.takeCalls()...)
		return len(calls) == 1
	}, testTimeout, time.Millisecond)
	require.Equal(t, []any{putCall{ID: "photo.png", Content: []byte("partial"), ReadCode: codes.Canceled}}, calls)
}

func TestUploadAssetStopsWhenTheStoreRejectsEarly(t *testing.T) {
	f := newFixture()
	f.assets.maxBytes = 10
	client := pimodashv1.NewAssetServiceClient(f.connect(t))

	_, err := uploadAsset(testContext(t), client,
		uploadHeader("photo.png"), uploadChunk(patterned(64)), uploadChunk(patterned(64)), uploadChunk(patterned(64)))

	requireCode(t, codes.ResourceExhausted, err)
	require.ErrorContains(t, err, "asset is larger than 10 bytes")
}

func TestConcurrentUploadsStayIsolated(t *testing.T) {
	const uploads = 16
	contentOf := func(index int) []byte {
		return bytes.Repeat([]byte{byte('a' + index)}, 10_000+index)
	}
	f := newFixture()
	client := pimodashv1.NewAssetServiceClient(f.connect(t))
	ctx := testContext(t)
	failures := make(chan error, uploads)
	var running sync.WaitGroup
	for index := range uploads {
		running.Go(func() {
			content := contentOf(index)
			failures <- upload(ctx, client,
				uploadHeader(fmt.Sprintf("asset-%02d", index)), uploadChunk(content[:5000]), uploadChunk(content[5000:]))
		})
	}
	running.Wait()
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}

	calls := f.assets.takeCalls()
	require.Len(t, calls, uploads)
	seen := map[string]bool{}
	for _, call := range calls {
		put := call.(putCall)
		var index int
		_, err := fmt.Sscanf(put.ID, "asset-%02d", &index)
		require.NoError(t, err)
		require.True(t, bytes.Equal(contentOf(index), put.Content), put.ID)
		seen[put.ID] = true
	}
	require.Len(t, seen, uploads)
}

func TestListAssets(t *testing.T) {
	f := newFixture()
	f.assets.stored = []assets.Asset{storedImage, storedFont}
	client := pimodashv1.NewAssetServiceClient(f.connect(t))
	cases := map[string]struct {
		kind pimodashv1.AssetKind
		want []*pimodashv1.Asset
	}{
		"all":    {pimodashv1.AssetKind_ASSET_KIND_UNSPECIFIED, []*pimodashv1.Asset{pbStoredImage(), pbStoredFont()}},
		"images": {pimodashv1.AssetKind_ASSET_KIND_IMAGE, []*pimodashv1.Asset{pbStoredImage()}},
		"fonts":  {pimodashv1.AssetKind_ASSET_KIND_FONT, []*pimodashv1.Asset{pbStoredFont()}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := client.ListAssets(testContext(t), &pimodashv1.ListAssetsRequest{Kind: tc.kind})
			require.NoError(t, err)
			requireProto(t, &pimodashv1.ListAssetsResponse{Assets: tc.want}, got)
		})
	}
}

func TestListAssetsWhenTheStoreIsEmpty(t *testing.T) {
	f := newFixture()
	got, err := pimodashv1.NewAssetServiceClient(f.connect(t)).ListAssets(testContext(t), &pimodashv1.ListAssetsRequest{})
	require.NoError(t, err)
	require.Empty(t, got.GetAssets())
}

func TestDeleteAsset(t *testing.T) {
	longestID := "a" + strings.Repeat("b", maxIDLength-1)
	f := newFixture()
	client := pimodashv1.NewAssetServiceClient(f.connect(t))
	for _, id := range []string{"photo.png", "0", "a.b_c-d", longestID} {
		_, err := client.DeleteAsset(testContext(t), &pimodashv1.DeleteAssetRequest{Id: id})
		require.NoError(t, err, id)
		require.Equal(t, []any{deleteCall{ID: id}}, f.assets.takeCalls())
	}
}
