package server

import (
	"context"
	"errors"
	"io"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pimodashv1 "github.com/mario713/pimodash/gen/go/pimodash/v1"
	"github.com/mario713/pimodash/internal/assets"
)

type assetService struct {
	pimodashv1.UnimplementedAssetServiceServer
	assets Assets
}

type uploadStream = grpc.ClientStreamingServer[pimodashv1.UploadAssetRequest, pimodashv1.UploadAssetResponse]

func (s *assetService) UploadAsset(stream uploadStream) error {
	first, err := stream.Recv()
	if errors.Is(err, io.EOF) {
		return errUploadHeaderFirst()
	}
	if err != nil {
		return err
	}
	header := first.GetHeader()
	if header == nil {
		return errUploadHeaderFirst()
	}

	chunks := &chunkReader{stream: stream}
	asset, err := s.assets.Put(stream.Context(), header.GetId(), chunks)
	if streamErr := chunks.streamError(); streamErr != nil {
		return streamErr
	}
	if err != nil {
		return statusError(err)
	}
	return stream.SendAndClose(&pimodashv1.UploadAssetResponse{Asset: assetToProto(asset)})
}

func (s *assetService) ListAssets(_ context.Context, req *pimodashv1.ListAssetsRequest) (*pimodashv1.ListAssetsResponse, error) {
	stored, err := s.assets.List()
	if err != nil {
		return nil, statusError(err)
	}
	kind := assets.Kind(req.GetKind())
	response := &pimodashv1.ListAssetsResponse{}
	for _, asset := range stored {
		if req.GetKind() == pimodashv1.AssetKind_ASSET_KIND_UNSPECIFIED || asset.Kind == kind {
			response.Assets = append(response.Assets, assetToProto(asset))
		}
	}
	return response, nil
}

func (s *assetService) DeleteAsset(_ context.Context, req *pimodashv1.DeleteAssetRequest) (*pimodashv1.DeleteAssetResponse, error) {
	if err := s.assets.Delete(req.GetId()); err != nil {
		return nil, statusError(err)
	}
	return &pimodashv1.DeleteAssetResponse{}, nil
}

func assetToProto(asset assets.Asset) *pimodashv1.Asset {
	return &pimodashv1.Asset{
		Id:        asset.ID,
		Kind:      pimodashv1.AssetKind(asset.Kind),
		MediaType: asset.MediaType,
		SizeBytes: uint64(asset.Size),
		Sha256:    asset.SHA256,
		CreatedAt: timestampToProto(asset.CreatedAt),
	}
}

func errUploadHeaderFirst() error {
	return status.Error(codes.InvalidArgument, "upload must start with a header message")
}

type chunkReader struct {
	stream  uploadStream
	pending []byte
	end     error
}

func (r *chunkReader) Read(p []byte) (int, error) {
	for len(r.pending) == 0 {
		if r.end != nil {
			return 0, r.end
		}
		r.pending, r.end = r.nextChunk()
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}

func (r *chunkReader) nextChunk() ([]byte, error) {
	message, err := r.stream.Recv()
	if err != nil {
		return nil, err
	}
	chunk, ok := message.GetPart().(*pimodashv1.UploadAssetRequest_Chunk)
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "upload header must be followed only by chunk messages")
	}
	return chunk.Chunk, nil
}

func (r *chunkReader) streamError() error {
	if errors.Is(r.end, io.EOF) {
		return nil
	}
	return r.end
}
