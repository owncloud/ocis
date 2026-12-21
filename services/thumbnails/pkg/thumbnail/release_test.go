package thumbnail

import (
	"errors"
	"image"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	terrors "github.com/owncloud/ocis/v2/services/thumbnails/pkg/errors"
	"github.com/owncloud/ocis/v2/services/thumbnails/pkg/thumbnail/storage"
)

// closeTracker stands in for an image holding native memory, such as a
// *vips.ImageRef, and records how often it was released.
type closeTracker struct{ closed int }

func (c *closeTracker) Close() { c.closed++ }

type fakeGenerator struct {
	dims image.Rectangle
	out  any
	err  error
}

func (g fakeGenerator) Generate(_ image.Rectangle, _ any) (any, error) { return g.out, g.err }
func (g fakeGenerator) Dimensions(_ any) (image.Rectangle, error)      { return g.dims, nil }
func (g fakeGenerator) ProcessorID() string                            { return "fake" }

type fakeEncoder struct{ err error }

func (e fakeEncoder) Encode(w io.Writer, _ any) error {
	if e.err != nil {
		return e.err
	}
	_, err := w.Write([]byte("thumbnail"))
	return err
}
func (e fakeEncoder) Types() []string  { return []string{"jpg"} }
func (e fakeEncoder) MimeType() string { return "image/jpeg" }

type fakeStorage struct{ err error }

func (s fakeStorage) Stat(_ string) bool                { return false }
func (s fakeStorage) Get(_ string) ([]byte, error)      { return nil, nil }
func (s fakeStorage) Put(_ string, _ []byte) error      { return s.err }
func (s fakeStorage) BuildKey(_ storage.Request) string { return "key" }

// TestGenerateReleasesImages guards against native image memory leaking
// across requests: Generate owns the decoded image, so it must release it and
// the generated thumbnail on every return path instead of leaving that to Go
// finalizers, which Go's GC does not schedule by native memory pressure.
func TestGenerateReleasesImages(t *testing.T) {
	small := image.Rect(0, 0, 100, 100)
	huge := image.Rect(0, 0, 5000, 5000)
	boom := errors.New("boom")

	tests := []struct {
		name         string
		dims         image.Rectangle
		sameObject   bool
		generatorErr error
		encoderErr   error
		storageErr   error
		wantErr      error
		wantThumb    bool
	}{
		{name: "success", dims: small, wantThumb: true},
		{name: "success, thumbnail is the source resized in place", dims: small, sameObject: true, wantThumb: true},
		{name: "input too large", dims: huge, wantErr: terrors.ErrImageTooLarge},
		{name: "generator fails", dims: small, generatorErr: boom, wantErr: boom},
		{name: "encoder fails", dims: small, encoderErr: boom, wantErr: boom, wantThumb: true},
		{name: "storage fails", dims: small, storageErr: boom, wantErr: boom, wantThumb: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := &closeTracker{}
			thumb := &closeTracker{}
			var out any = thumb
			if tt.sameObject {
				out = src
			}
			if tt.generatorErr != nil {
				out = nil
			}

			sut := NewSimpleManager(Resolutions{small}, fakeStorage{err: tt.storageErr}, log.NewLogger(), 1024, 1024)
			req := Request{
				Resolution: small,
				Generator:  fakeGenerator{dims: tt.dims, out: out, err: tt.generatorErr},
				Encoder:    fakeEncoder{err: tt.encoderErr},
				Checksum:   "1872ade88f3013edeb33decd74a4f947",
			}

			_, err := sut.Generate(req, src)

			if tt.wantErr != nil {
				assert.ErrorIs(t, err, tt.wantErr)
			} else {
				assert.NoError(t, err)
			}
			assert.GreaterOrEqual(t, src.closed, 1, "source image must be released")
			if tt.wantThumb && !tt.sameObject {
				assert.GreaterOrEqual(t, thumb.closed, 1, "generated thumbnail must be released")
			}
		})
	}
}
