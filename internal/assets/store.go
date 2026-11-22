package assets

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mario713/pimodash/internal/errs"
)

type Kind uint8

const (
	KindImage Kind = iota + 1
	KindFont
)

type Asset struct {
	ID        string
	Kind      Kind
	MediaType string
	Size      int64
	SHA256    string
	CreatedAt time.Time
}

type Identifier func(data []byte) (Kind, string, error)

type Verifier func(kind Kind, data []byte) error

type Options struct {
	Dir           string
	MaxAssetBytes int64
	MaxTotalBytes int64
	Identify      Identifier
	Verify        Verifier
}

const (
	uploadPrefix    = ".upload-"
	initialReadSize = 64 << 10
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

type Store struct {
	dir           string
	maxAssetBytes int64
	maxTotalBytes int64
	identify      Identifier
	verify        Verifier

	mu    sync.RWMutex
	index map[string]Asset
	total int64
}

func Open(opts Options) (*Store, error) {
	switch {
	case opts.Dir == "":
		return nil, errors.New("assets: directory is required")
	case opts.MaxAssetBytes <= 0:
		return nil, errors.New("assets: max asset size must be positive")
	case opts.MaxTotalBytes < opts.MaxAssetBytes:
		return nil, errors.New("assets: max total size must not be smaller than the max asset size")
	case opts.Identify == nil:
		return nil, errors.New("assets: identifier is required")
	case opts.Verify == nil:
		return nil, errors.New("assets: verifier is required")
	}
	if err := os.MkdirAll(opts.Dir, 0o750); err != nil {
		return nil, fmt.Errorf("assets: create directory: %w", err)
	}
	s := &Store{
		dir:           opts.Dir,
		maxAssetBytes: opts.MaxAssetBytes,
		maxTotalBytes: opts.MaxTotalBytes,
		identify:      opts.Identify,
		verify:        opts.Verify,
		index:         make(map[string]Asset),
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("assets: read directory: %w", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), uploadPrefix) {
			if err := os.Remove(s.path(entry.Name())); err != nil {
				return nil, fmt.Errorf("assets: remove interrupted upload: %w", err)
			}
			continue
		}
		asset, err := s.load(entry)
		if err != nil {
			return nil, err
		}
		s.index[asset.ID] = asset
		s.total += asset.Size
	}
	return s, nil
}

func (s *Store) Put(ctx context.Context, id string, r io.Reader) (Asset, error) {
	if err := checkID(id); err != nil {
		return Asset{}, err
	}
	data, err := readLimited(ctx, r, s.maxAssetBytes)
	if err != nil {
		return Asset{}, fmt.Errorf("assets: upload %q: %w", id, err)
	}
	if len(data) == 0 {
		return Asset{}, fmt.Errorf("%w: asset %q is empty", errs.ErrInvalidArgument, id)
	}
	asset, err := s.describe(id, data)
	if err != nil {
		return Asset{}, err
	}
	if err := s.verify(asset.Kind, data); err != nil {
		return Asset{}, fmt.Errorf("assets: verify %q: %w", id, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	total := s.total - s.index[id].Size + asset.Size
	if total > s.maxTotalBytes {
		return Asset{}, fmt.Errorf("%w: storing asset %q needs %d bytes in total, the store holds at most %d", errs.ErrResourceExhausted, id, total, s.maxTotalBytes)
	}
	asset.CreatedAt, err = s.write(id, data)
	if err != nil {
		return Asset{}, fmt.Errorf("assets: store %q: %w", id, err)
	}
	s.index[id] = asset
	s.total = total
	if err := syncDir(s.dir); err != nil {
		return Asset{}, fmt.Errorf("assets: store %q: %w", id, err)
	}
	return asset, nil
}

func (s *Store) Read(id string) ([]byte, Asset, error) {
	if err := checkID(id); err != nil {
		return nil, Asset{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	asset, ok := s.index[id]
	if !ok {
		return nil, Asset{}, notFound(id)
	}
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, Asset{}, fmt.Errorf("assets: read %q: %w", id, err)
	}
	return data, asset, nil
}

func (s *Store) List() ([]Asset, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.SortedFunc(maps.Values(s.index), func(a, b Asset) int {
		return cmp.Compare(a.ID, b.ID)
	}), nil
}

func (s *Store) Delete(id string) error {
	if err := checkID(id); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	asset, ok := s.index[id]
	if !ok {
		return notFound(id)
	}
	if err := os.Remove(s.path(id)); err != nil {
		return fmt.Errorf("assets: delete %q: %w", id, err)
	}
	delete(s.index, id)
	s.total -= asset.Size
	if err := syncDir(s.dir); err != nil {
		return fmt.Errorf("assets: delete %q: %w", id, err)
	}
	return nil
}

func (s *Store) path(name string) string {
	return filepath.Join(s.dir, name)
}

func (s *Store) load(entry os.DirEntry) (Asset, error) {
	id := entry.Name()
	if !idPattern.MatchString(id) || !entry.Type().IsRegular() {
		return Asset{}, fmt.Errorf("assets: %q in %s is not an asset file", id, s.dir)
	}
	info, err := entry.Info()
	if err != nil {
		return Asset{}, fmt.Errorf("assets: stat %q: %w", id, err)
	}
	data, err := os.ReadFile(s.path(id))
	if err != nil {
		return Asset{}, fmt.Errorf("assets: read %q: %w", id, err)
	}
	asset, err := s.describe(id, data)
	if err != nil {
		return Asset{}, err
	}
	asset.CreatedAt = info.ModTime().UTC()
	return asset, nil
}

func (s *Store) describe(id string, data []byte) (Asset, error) {
	kind, mediaType, err := s.identify(data)
	if err != nil {
		return Asset{}, fmt.Errorf("assets: identify %q: %w", id, err)
	}
	sum := sha256.Sum256(data)
	return Asset{
		ID:        id,
		Kind:      kind,
		MediaType: mediaType,
		Size:      int64(len(data)),
		SHA256:    hex.EncodeToString(sum[:]),
	}, nil
}

func (s *Store) write(id string, data []byte) (time.Time, error) {
	upload, err := os.CreateTemp(s.dir, uploadPrefix+"*")
	if err != nil {
		return time.Time{}, err
	}
	modified, err := writeSynced(upload, data)
	if err == nil {
		err = os.Rename(upload.Name(), s.path(id))
	}
	if err != nil {
		return time.Time{}, errors.Join(err, os.Remove(upload.Name()))
	}
	return modified, nil
}

func writeSynced(f *os.File, data []byte) (time.Time, error) {
	_, err := f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	var info os.FileInfo
	if err == nil {
		info, err = f.Stat()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime().UTC(), nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func readLimited(ctx context.Context, r io.Reader, limit int64) ([]byte, error) {
	data := make([]byte, 0, min(limit, initialReadSize)+1)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(data) == cap(data) {
			grown := make([]byte, len(data), min(limit, 2*int64(cap(data)))+1)
			copy(grown, data)
			data = grown
		}
		n, err := r.Read(data[len(data):cap(data)])
		data = data[:len(data)+n]
		if int64(len(data)) > limit {
			return nil, fmt.Errorf("%w: asset is larger than %d bytes", errs.ErrResourceExhausted, limit)
		}
		if err == io.EOF {
			return data, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

func checkID(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%w: asset id %q must match %s", errs.ErrInvalidArgument, id, idPattern)
	}
	return nil
}

func notFound(id string) error {
	return fmt.Errorf("%w: asset %q", errs.ErrNotFound, id)
}
