package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mario713/pimodash/internal/errs"
)

func fakeIdentify(data []byte) (Kind, string, error) {
	switch {
	case bytes.HasPrefix(data, []byte("img:")):
		return KindImage, "image/test", nil
	case bytes.HasPrefix(data, []byte("font:")):
		return KindFont, "font/test", nil
	}
	return 0, "", fmt.Errorf("%w: content is neither an image nor a font", errs.ErrInvalidArgument)
}

func fakeVerify(kind Kind, data []byte) error {
	if bytes.Contains(data, []byte("corrupt")) {
		return fmt.Errorf("%w: kind %d content is corrupt", errs.ErrInvalidArgument, kind)
	}
	return nil
}

func openStore(t *testing.T, dir string, maxAsset, maxTotal int64) *Store {
	t.Helper()
	s, err := Open(Options{Dir: dir, MaxAssetBytes: maxAsset, MaxTotalBytes: maxTotal, Identify: fakeIdentify, Verify: fakeVerify})
	require.NoError(t, err)
	return s
}

func put(t *testing.T, s *Store, id, content string) Asset {
	t.Helper()
	asset, err := s.Put(context.Background(), id, strings.NewReader(content))
	require.NoError(t, err)
	return asset
}

func image(size int) string {
	return "img:" + strings.Repeat("x", size-4)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	files := make(map[string]string, len(entries))
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		require.NoError(t, err)
		files[entry.Name()] = string(data)
	}
	return files
}

func ids(t *testing.T, s *Store) []string {
	t.Helper()
	list, err := s.List()
	require.NoError(t, err)
	out := make([]string, 0, len(list))
	for _, a := range list {
		out = append(out, a.ID)
	}
	return out
}

type endlessReader struct {
	delivered int64
}

func (r *endlessReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	r.delivered += int64(len(p))
	return len(p), nil
}

type cancellingReader struct {
	cancel context.CancelFunc
	reads  int
}

func (r *cancellingReader) Read(p []byte) (int, error) {
	r.reads++
	r.cancel()
	return copy(p, "img:partial"), nil
}

func TestOpenValidatesOptions(t *testing.T) {
	valid := Options{Dir: t.TempDir(), MaxAssetBytes: 10, MaxTotalBytes: 10, Identify: fakeIdentify, Verify: fakeVerify}
	_, err := Open(valid)
	require.NoError(t, err)

	cases := map[string]func(t *testing.T, o *Options){
		"empty dir":               func(_ *testing.T, o *Options) { o.Dir = "" },
		"zero asset limit":        func(_ *testing.T, o *Options) { o.MaxAssetBytes = 0 },
		"negative asset limit":    func(_ *testing.T, o *Options) { o.MaxAssetBytes = -1 },
		"total below asset limit": func(_ *testing.T, o *Options) { o.MaxTotalBytes = 9 },
		"missing identifier":      func(_ *testing.T, o *Options) { o.Identify = nil },
		"missing verifier":        func(_ *testing.T, o *Options) { o.Verify = nil },
		"dir path is a regular file": func(t *testing.T, o *Options) {
			o.Dir = filepath.Join(t.TempDir(), "file")
			require.NoError(t, os.WriteFile(o.Dir, []byte("x"), 0o600))
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			opts := valid
			mutate(t, &opts)
			_, err := Open(opts)
			require.Error(t, err)
		})
	}
}

func TestOpenCreatesDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state", "assets")
	s := openStore(t, dir, 100, 100)

	info, err := os.Stat(dir)
	require.NoError(t, err)
	require.True(t, info.IsDir())
	require.Empty(t, ids(t, s))
}

func TestPutReadListDelete(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 100, 1000)
	before := time.Now().Add(-2 * time.Second)

	logo := put(t, s, "logo.png", "img:logo")
	font := put(t, s, "inter-bold_v2.ttf", "font:inter")

	require.Equal(t, "logo.png", logo.ID)
	require.Equal(t, KindImage, logo.Kind)
	require.Equal(t, "image/test", logo.MediaType)
	require.Equal(t, int64(8), logo.Size)
	require.Equal(t, digest([]byte("img:logo")), logo.SHA256)
	require.Equal(t, time.UTC, logo.CreatedAt.Location())
	require.True(t, logo.CreatedAt.After(before))
	require.False(t, logo.CreatedAt.After(time.Now().Add(2*time.Second)))
	require.Equal(t, KindFont, font.Kind)
	require.Equal(t, "font/test", font.MediaType)

	data, got, err := s.Read("logo.png")
	require.NoError(t, err)
	require.Equal(t, "img:logo", string(data))
	require.Equal(t, logo, got)

	list, err := s.List()
	require.NoError(t, err)
	require.Equal(t, []Asset{font, logo}, list)

	require.NoError(t, s.Delete("logo.png"))
	require.Equal(t, []string{"inter-bold_v2.ttf"}, ids(t, s))
	require.Equal(t, map[string]string{"inter-bold_v2.ttf": "font:inter"}, snapshot(t, dir))
}

func TestUnknownAssetIsNotFound(t *testing.T) {
	s := openStore(t, t.TempDir(), 100, 100)

	_, _, err := s.Read("missing")
	require.ErrorIs(t, err, errs.ErrNotFound)
	require.ErrorIs(t, s.Delete("missing"), errs.ErrNotFound)

	put(t, s, "once", "img:1")
	require.NoError(t, s.Delete("once"))
	require.ErrorIs(t, s.Delete("once"), errs.ErrNotFound)
	_, _, err = s.Read("once")
	require.ErrorIs(t, err, errs.ErrNotFound)
}

func TestPutReplacesExistingAsset(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 100, 1000)

	put(t, s, "banner", "img:old")
	replaced := put(t, s, "banner", "font:new-content")

	data, got, err := s.Read("banner")
	require.NoError(t, err)
	require.Equal(t, "font:new-content", string(data))
	require.Equal(t, replaced, got)
	require.Equal(t, KindFont, got.Kind)
	require.Equal(t, []string{"banner"}, ids(t, s))
	require.Equal(t, map[string]string{"banner": "font:new-content"}, snapshot(t, dir))
}

func TestTotalQuota(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 10, 25)

	put(t, s, "a", image(10))
	put(t, s, "b", image(10))

	_, err := s.Put(context.Background(), "c", strings.NewReader(image(6)))
	require.ErrorIs(t, err, errs.ErrResourceExhausted)
	require.Equal(t, []string{"a", "b"}, ids(t, s))

	put(t, s, "c", image(5))
	_, err = s.Put(context.Background(), "d", strings.NewReader(image(4)))
	require.ErrorIs(t, err, errs.ErrResourceExhausted)

	put(t, s, "a", image(5))
	put(t, s, "d", image(5))
	put(t, s, "b", image(10))

	state := snapshot(t, dir)
	_, err = s.Put(context.Background(), "a", strings.NewReader(image(6)))
	require.ErrorIs(t, err, errs.ErrResourceExhausted)
	require.Equal(t, state, snapshot(t, dir))
	data, _, err := s.Read("a")
	require.NoError(t, err)
	require.Equal(t, image(5), string(data))

	require.NoError(t, s.Delete("b"))
	put(t, s, "a", image(10))
	put(t, s, "e", image(5))
	_, err = s.Put(context.Background(), "f", strings.NewReader(image(4)))
	require.ErrorIs(t, err, errs.ErrResourceExhausted)
	require.Equal(t, []string{"a", "c", "d", "e"}, ids(t, s))
}

func TestQuotaCountsAssetsFoundAtOpen(t *testing.T) {
	dir := t.TempDir()
	first := openStore(t, dir, 10, 20)
	put(t, first, "a", image(10))
	put(t, first, "b", image(6))

	s := openStore(t, dir, 10, 20)
	_, err := s.Put(context.Background(), "c", strings.NewReader(image(5)))
	require.ErrorIs(t, err, errs.ErrResourceExhausted)
	put(t, s, "c", image(4))
}

func TestPerAssetLimit(t *testing.T) {
	const limit = 200_000
	dir := t.TempDir()
	s := openStore(t, dir, limit, 2*limit)

	exact := put(t, s, "exact", image(limit))
	require.Equal(t, int64(limit), exact.Size)

	_, err := s.Put(context.Background(), "over", strings.NewReader(image(limit+1)))
	require.ErrorIs(t, err, errs.ErrResourceExhausted)

	endless := &endlessReader{}
	_, err = s.Put(context.Background(), "endless", endless)
	require.ErrorIs(t, err, errs.ErrResourceExhausted)
	require.LessOrEqual(t, endless.delivered, int64(limit+1))

	require.Equal(t, []string{"exact"}, ids(t, s))
	require.Len(t, snapshot(t, dir), 1)
}

func TestLargestPossibleLimits(t *testing.T) {
	s := openStore(t, t.TempDir(), math.MaxInt64, math.MaxInt64)

	asset := put(t, s, "small", image(70_000))
	require.Equal(t, int64(70_000), asset.Size)
}

func TestPutAcceptsAwkwardReaders(t *testing.T) {
	content := image(150_000)
	readers := map[string]func() io.Reader{
		"one byte at a time":   func() io.Reader { return iotest.OneByteReader(strings.NewReader(content)) },
		"data with eof":        func() io.Reader { return iotest.DataErrReader(strings.NewReader(content)) },
		"half reads":           func() io.Reader { return iotest.HalfReader(strings.NewReader(content)) },
		"exactly at the limit": func() io.Reader { return strings.NewReader(content) },
	}
	for name, reader := range readers {
		t.Run(name, func(t *testing.T) {
			s := openStore(t, t.TempDir(), int64(len(content)), int64(len(content)))
			asset, err := s.Put(context.Background(), "asset", reader())
			require.NoError(t, err)
			require.Equal(t, digest([]byte(content)), asset.SHA256)
			data, _, err := s.Read("asset")
			require.NoError(t, err)
			require.Equal(t, content, string(data))
		})
	}
}

func TestPutHonoursContextCancellation(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 1000, 1000)
	put(t, s, "kept", "img:kept")
	state := snapshot(t, dir)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := s.Put(cancelled, "kept", strings.NewReader("img:new"))
	require.ErrorIs(t, err, context.Canceled)

	ctx, cancel := context.WithCancel(context.Background())
	reader := &cancellingReader{cancel: cancel}
	_, err = s.Put(ctx, "partial", reader)
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, reader.reads)

	require.Equal(t, state, snapshot(t, dir))
	require.Equal(t, []string{"kept"}, ids(t, s))
}

func TestInvalidIDs(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 100, 1000)
	outside := filepath.Join(filepath.Dir(dir), "x")

	invalid := []string{
		"",
		"../x",
		"..",
		".",
		"a/b",
		"/etc/passwd",
		`a\b`,
		".hidden",
		".upload-1",
		"-leading-dash",
		"_leading-underscore",
		"Upper",
		"with space",
		"new\nline",
		"trailing\n",
		"nul\x00byte",
		"ünicode",
		strings.Repeat("a", 65),
	}
	for _, id := range invalid {
		t.Run(fmt.Sprintf("%q", id), func(t *testing.T) {
			_, err := s.Put(context.Background(), id, strings.NewReader("img:data"))
			require.ErrorIs(t, err, errs.ErrInvalidArgument)
			_, _, err = s.Read(id)
			require.ErrorIs(t, err, errs.ErrInvalidArgument)
			require.ErrorIs(t, s.Delete(id), errs.ErrInvalidArgument)
		})
	}
	require.Empty(t, snapshot(t, dir))
	require.NoFileExists(t, outside)

	for _, id := range []string{"a", "0", "logo.png", "a..b", "font-inter_bold.v2", strings.Repeat("z", 64)} {
		put(t, s, id, "img:data")
		_, _, err := s.Read(id)
		require.NoError(t, err)
	}
}

func TestRejectedUploadsLeaveTheStoreUnchanged(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 100, 1000)
	put(t, s, "kept", "img:kept")
	state := snapshot(t, dir)
	broken := errors.New("stream broke")

	_, err := s.Put(context.Background(), "kept", strings.NewReader("neither image nor font"))
	require.ErrorIs(t, err, errs.ErrInvalidArgument)

	_, err = s.Put(context.Background(), "kept", strings.NewReader(""))
	require.ErrorIs(t, err, errs.ErrInvalidArgument)

	_, err = s.Put(context.Background(), "kept", strings.NewReader("img:corrupt"))
	require.ErrorIs(t, err, errs.ErrInvalidArgument)
	require.ErrorContains(t, err, "corrupt")

	_, err = s.Put(context.Background(), "kept", io.MultiReader(strings.NewReader("img:half"), iotest.ErrReader(broken)))
	require.ErrorIs(t, err, broken)

	require.Equal(t, state, snapshot(t, dir))
	data, asset, err := s.Read("kept")
	require.NoError(t, err)
	require.Equal(t, "img:kept", string(data))
	require.Equal(t, digest(data), asset.SHA256)
	require.Equal(t, []string{"kept"}, ids(t, s))
}

func TestWriteFailureLeavesTheStoreUnchanged(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory permissions do not restrict root")
	}
	dir := t.TempDir()
	s := openStore(t, dir, 100, 1000)
	put(t, s, "kept", "img:kept")
	state := snapshot(t, dir)

	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o700)) })

	_, err := s.Put(context.Background(), "new", strings.NewReader("img:new"))
	require.Error(t, err)
	_, err = s.Put(context.Background(), "kept", strings.NewReader("img:replacement"))
	require.Error(t, err)
	require.Error(t, s.Delete("kept"))

	require.Equal(t, state, snapshot(t, dir))
	require.Equal(t, []string{"kept"}, ids(t, s))
	data, _, err := s.Read("kept")
	require.NoError(t, err)
	require.Equal(t, "img:kept", string(data))
}

func TestReopenRebuildsIndexAndCleansInterruptedUploads(t *testing.T) {
	dir := t.TempDir()
	first := openStore(t, dir, 100, 1000)
	put(t, first, "logo", "img:logo")
	put(t, first, "font.ttf", "font:data")
	put(t, first, "gone", "img:gone")
	require.NoError(t, first.Delete("gone"))
	want, err := first.List()
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".upload-123456"), []byte("img:half-written"), 0o600))

	s := openStore(t, dir, 100, 1000)

	got, err := s.List()
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, map[string]string{"logo": "img:logo", "font.ttf": "font:data"}, snapshot(t, dir))
	data, asset, err := s.Read("font.ttf")
	require.NoError(t, err)
	require.Equal(t, "font:data", string(data))
	require.Equal(t, KindFont, asset.Kind)
}

func TestOpenIdentifiesStoredAssetsWithoutVerifyingThem(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "photo"), []byte("img:corrupt"), 0o600))

	s := openStore(t, dir, 100, 1000)

	data, asset, err := s.Read("photo")
	require.NoError(t, err)
	require.Equal(t, "img:corrupt", string(data))
	require.Equal(t, KindImage, asset.Kind)
	require.Equal(t, "image/test", asset.MediaType)
	require.Equal(t, digest(data), asset.SHA256)
}

func TestOpenFailsOnForeignContent(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string){
		"file with an invalid name": func(t *testing.T, dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "Not-An-Id"), []byte("img:x"), 0o600))
		},
		"hidden file": func(t *testing.T, dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".hidden"), []byte("img:x"), 0o600))
		},
		"subdirectory": func(t *testing.T, dir string) {
			require.NoError(t, os.Mkdir(filepath.Join(dir, "nested"), 0o700))
		},
		"symlink": func(t *testing.T, dir string) {
			target := filepath.Join(t.TempDir(), "target")
			require.NoError(t, os.WriteFile(target, []byte("img:x"), 0o600))
			require.NoError(t, os.Symlink(target, filepath.Join(dir, "link")))
		},
		"content the identifier rejects": func(t *testing.T, dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "broken"), []byte("garbage"), 0o600))
		},
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, openStore(t, dir, 100, 1000), "valid", "img:valid")
			arrange(t, dir)

			_, err := Open(Options{Dir: dir, MaxAssetBytes: 100, MaxTotalBytes: 1000, Identify: fakeIdentify, Verify: fakeVerify})
			require.Error(t, err)
		})
	}
}

func TestConcurrentQuotaIsNeverExceeded(t *testing.T) {
	const (
		size    = 10
		fitting = 5
		writers = 16
	)
	dir := t.TempDir()
	s := openStore(t, dir, size, size*fitting)

	var wg sync.WaitGroup
	results := make([]error, writers)
	for i := range writers {
		wg.Go(func() {
			_, results[i] = s.Put(context.Background(), fmt.Sprintf("asset-%02d", i), strings.NewReader(image(size)))
		})
	}
	wg.Wait()

	stored := 0
	for _, err := range results {
		if err == nil {
			stored++
			continue
		}
		require.ErrorIs(t, err, errs.ErrResourceExhausted)
	}
	require.Equal(t, fitting, stored)
	require.Len(t, ids(t, s), fitting)
	require.Len(t, snapshot(t, dir), fitting)
}

func TestConcurrentUse(t *testing.T) {
	dir := t.TempDir()
	s := openStore(t, dir, 64, 160)
	shared := []string{"a", "b", "c"}

	var wg sync.WaitGroup
	for w := range 8 {
		wg.Go(func() {
			for i := range 20 {
				id := shared[(w+i)%len(shared)]
				switch i % 4 {
				case 0, 1:
					content := fmt.Sprintf("img:%d-%d-%s", w, i, strings.Repeat("p", (w*7+i)%50))
					asset, err := s.Put(context.Background(), id, strings.NewReader(content))
					if errors.Is(err, errs.ErrResourceExhausted) {
						continue
					}
					assert.NoError(t, err)
					assert.Equal(t, digest([]byte(content)), asset.SHA256)
				case 2:
					data, asset, err := s.Read(id)
					if errors.Is(err, errs.ErrNotFound) {
						continue
					}
					assert.NoError(t, err)
					assert.Equal(t, asset.SHA256, digest(data))
					assert.Equal(t, asset.Size, int64(len(data)))
					list, err := s.List()
					assert.NoError(t, err)
					assert.LessOrEqual(t, len(list), len(shared))
				case 3:
					err := s.Delete(id)
					if errors.Is(err, errs.ErrNotFound) {
						continue
					}
					assert.NoError(t, err)
				}
			}
		})
	}
	wg.Wait()

	list, err := s.List()
	require.NoError(t, err)
	files := snapshot(t, dir)
	require.Len(t, files, len(list))
	var total int64
	for _, asset := range list {
		content, ok := files[asset.ID]
		require.True(t, ok, asset.ID)
		require.Equal(t, asset.SHA256, digest([]byte(content)))
		require.Equal(t, asset.Size, int64(len(content)))
		total += asset.Size
	}
	require.LessOrEqual(t, total, int64(160))

	reopened, err := Open(Options{Dir: dir, MaxAssetBytes: 64, MaxTotalBytes: 160, Identify: fakeIdentify, Verify: fakeVerify})
	require.NoError(t, err)
	again, err := reopened.List()
	require.NoError(t, err)
	require.Equal(t, list, again)
}
