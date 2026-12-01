package content

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/google/go-tika/tika"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"

	libregraph "github.com/owncloud/libre-graph-api-go"
	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/search/pkg/config"
)

// tikaMajorVersion matches the major version in the tika server version string, e.g. "Apache Tika 4.2.0".
var tikaMajorVersion = regexp.MustCompile(`(\d+)\.\d+`)

// Tika 4.x renamed the X-TIKA:content metadata key to tk:content. We accept both
// so that tika 3.x and 4.x servers can be used.
var tikaContentKeys = []string{"tk:content", "X-TIKA:content"}

// Tika is used to extract content from a resource,
// it uses apache tika to retrieve all the data.
type Tika struct {
	*Basic
	Retriever
	tika                       *tika.Client
	tikaURL                    string
	languagePath               string
	ContentExtractionSizeLimit uint64
	CleanStopWords             bool
}

// NewTikaExtractor creates a new Tika instance.
func NewTikaExtractor(gatewaySelector pool.Selectable[gateway.GatewayAPIClient], logger log.Logger, cfg *config.Config) (*Tika, error) {
	basic, err := NewBasicExtractor(logger)
	if err != nil {
		return nil, err
	}

	tk := tika.NewClient(nil, cfg.Extractor.Tika.TikaURL)
	tkv, err := tk.Version(context.Background())
	if err != nil {
		return nil, err
	}
	logger.Info().Msgf("Tika version: %s", tkv)

	return &Tika{
		Basic:                      basic,
		Retriever:                  newCS3Retriever(gatewaySelector, logger, cfg.Extractor.CS3AllowInsecure),
		tika:                       tk,
		tikaURL:                    strings.TrimSuffix(cfg.Extractor.Tika.TikaURL, "/"),
		languagePath:               tikaLanguagePath(tkv),
		ContentExtractionSizeLimit: cfg.ContentExtractionSizeLimit,
		CleanStopWords:             cfg.Extractor.Tika.CleanStopWords,
	}, nil
}

// Extract loads a resource from its underlying storage, passes it to tika and processes the result into a Document.
func (t Tika) Extract(ctx context.Context, ri *provider.ResourceInfo) (Document, error) {
	doc, err := t.Basic.Extract(ctx, ri)
	if err != nil {
		return doc, err
	}

	if ri.Size == 0 {
		return doc, nil
	}

	if ri.Type != provider.ResourceType_RESOURCE_TYPE_FILE {
		return doc, nil
	}

	data, err := t.Retrieve(ctx, ri.Id)
	if err != nil {
		return doc, err
	}
	defer data.Close()

	var reader io.Reader = data
	if ri.Size > t.ContentExtractionSizeLimit {
		limit := t.ContentExtractionSizeLimit
		if limit > math.MaxInt64 {
			limit = math.MaxInt64
		}
		reader = io.LimitReader(data, int64(limit)) //nolint:gosec // overflow guarded above
	}

	metas, err := t.tika.MetaRecursive(ctx, reader)
	if err != nil {
		return doc, err
	}

	if len(metas) == 0 {
		return doc, fmt.Errorf("tika returned empty metadata for %q", ri.Name)
	}

	for _, meta := range metas {
		if title, err := getFirstValue(meta, "title"); err == nil {
			doc.Title = strings.TrimSpace(fmt.Sprintf("%s %s", doc.Title, title))
		}

		for _, key := range tikaContentKeys {
			if content, err := getFirstValue(meta, key); err == nil {
				doc.Content = strings.TrimSpace(fmt.Sprintf("%s %s", doc.Content, content))
				break
			}
		}

		doc.Location = t.getLocation(meta)
		doc.Image = t.getImage(meta)
		doc.Photo = t.getPhoto(meta)

		if contentType, err := getFirstValue(meta, "Content-Type"); err == nil && strings.HasPrefix(contentType, "audio/") {
			doc.Audio = t.getAudio(meta)
		}
	}

	if langCode, _ := t.detectLanguage(ctx, doc.Content); langCode != "" && t.CleanStopWords {
		doc.Content = CleanString(doc.Content, langCode)
	}

	return doc, nil
}

// tikaLanguagePath returns the language detection endpoint of the tika server with the given
// version. Tika 4.x replaced /language/string with /language, which go-tika doesn't know about.
func tikaLanguagePath(version string) string {
	if m := tikaMajorVersion.FindStringSubmatch(version); m != nil {
		if major, err := strconv.Atoi(m[1]); err == nil && major >= 4 {
			return "/language"
		}
	}
	return "/language/string"
}

// detectLanguage returns the language code tika detects for the given text.
func (t Tika) detectLanguage(ctx context.Context, text string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, t.tikaURL+t.languagePath, strings.NewReader(text))
	if err != nil {
		return "", err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("tika language detection failed: %s", resp.Status)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (t Tika) getImage(meta map[string][]string) *libregraph.Image {
	var image *libregraph.Image
	initImage := func() {
		if image == nil {
			image = libregraph.NewImage()
		}
	}

	if v, err := getFirstValue(meta, "tiff:ImageWidth"); err == nil {
		if i, err := strconv.ParseInt(v, 0, 32); err == nil {
			initImage()
			image.SetWidth(int32(i))
		}
	}

	if v, err := getFirstValue(meta, "tiff:ImageLength"); err == nil {
		if i, err := strconv.ParseInt(v, 0, 32); err == nil {
			initImage()
			image.SetHeight(int32(i))
		}
	}

	return image
}

func (t Tika) getLocation(meta map[string][]string) *libregraph.GeoCoordinates {
	var location *libregraph.GeoCoordinates
	initLocation := func() {
		if location == nil {
			location = libregraph.NewGeoCoordinates()
		}
	}

	// Tika 4.x reports the altitude as geo:alt, tika 3.x as "GPS:GPS Altitude"
	// which is returned as "227.4 metres" - extract the numeric portion
	for _, key := range []string{"geo:alt", "GPS:GPS Altitude"} {
		v, err := getFirstValue(meta, key)
		if err != nil {
			continue
		}
		// Parse altitude value - remove " metres" suffix if present
		altStr := strings.TrimSuffix(v, " metres")
		altStr = strings.TrimSuffix(altStr, " m")
		if alt, err := parseFiniteFloat(strings.TrimSpace(altStr)); err == nil {
			initLocation()
			location.SetAltitude(alt)
			break
		}
	}

	if v, err := getFirstValue(meta, "geo:lat"); err == nil {
		if i, err := parseFiniteFloat(v); err == nil {
			initLocation()
			location.SetLatitude(i)
		}
	}

	if v, err := getFirstValue(meta, "geo:long"); err == nil {
		if i, err := parseFiniteFloat(v); err == nil {
			initLocation()
			location.SetLongitude(i)
		}
	}

	return location
}

func (t Tika) getPhoto(meta map[string][]string) *libregraph.Photo {
	var photo *libregraph.Photo
	initPhoto := func() {
		if photo == nil {
			photo = libregraph.NewPhoto()
		}
	}

	if v, err := getFirstValue(meta, "tiff:Make"); err == nil {
		initPhoto()
		photo.SetCameraMake(v)
	}

	if v, err := getFirstValue(meta, "tiff:Model"); err == nil {
		initPhoto()
		photo.SetCameraModel(v)
	}

	if v, err := getFirstValue(meta, "exif:FNumber"); err == nil {
		if i, err := parseFiniteFloat(v); err == nil {
			initPhoto()
			photo.SetFNumber(i)
		}
	}

	if v, err := getFirstValue(meta, "exif:FocalLength"); err == nil {
		if i, err := parseFiniteFloat(v); err == nil {
			initPhoto()
			photo.SetFocalLength(i)
		}
	}

	isoStr, err := getFirstValue(meta, "exif:IsoSpeedRatings")
	if err != nil {
		isoStr, err = getFirstValue(meta, "Base ISO")
	}
	if err == nil {
		if i, err := strconv.ParseInt(isoStr, 0, 32); err == nil {
			initPhoto()
			photo.SetIso(int32(i))
		}
	}

	if v, err := getFirstValue(meta, "tiff:Orientation"); err == nil {
		if i, err := strconv.ParseInt(v, 0, 32); err == nil {
			initPhoto()
			photo.SetOrientation(int32(i))
		}
	}

	if v, err := getFirstValue(meta, "exif:DateTimeOriginal"); err == nil {
		layout := "2006-01-02T15:04:05"
		if t, err := time.Parse(layout, v); err == nil {
			initPhoto()
			photo.SetTakenDateTime(t)
		}
	}

	if v, err := getFirstValue(meta, "exif:ExposureTime"); err == nil {
		if i, err := strconv.ParseFloat(v, 64); err == nil {
			if d := math.Round(1 / i); d > 0 && !math.IsInf(d, 0) {
				initPhoto()
				photo.SetExposureNumerator(1)
				photo.SetExposureDenominator(d)
			}
		}
	}

	return photo
}

func (t Tika) getAudio(meta map[string][]string) *libregraph.Audio {
	var audio *libregraph.Audio
	initAudio := func() {
		if audio == nil {
			audio = libregraph.NewAudio()
		}
	}

	if v, err := getFirstValue(meta, "xmpDM:album"); err == nil {
		initAudio()
		audio.SetAlbum(v)
	}

	if v, err := getFirstValue(meta, "xmpDM:albumArtist"); err == nil {
		initAudio()
		audio.SetAlbumArtist(v)
	}

	if v, err := getFirstValue(meta, "xmpDM:artist"); err == nil {
		initAudio()
		audio.SetArtist(v)
	}

	// TODO: audio.Bitrate: not provided by tika
	// TODO: audio.Composers: not provided by tika
	// TODO: audio.Copyright: not provided by tika for audio files?

	if v, err := getFirstValue(meta, "xmpDM:discNumber"); err == nil {
		if i, err := strconv.ParseInt(numberOfTotal(v), 10, 32); err == nil {
			initAudio()
			audio.SetDisc(int32(i))
		}

	}

	//  TODO: audio.DiscCount: not provided by tika

	// tika reports the duration in seconds, usually with a fractional part, e.g. "225.62".
	// ParseFloat also accepts NaN, Inf and values that don't fit an int64 in milliseconds, skip those.
	if v, err := getFirstValue(meta, "xmpDM:duration"); err == nil {
		if f, err := strconv.ParseFloat(v, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0 && f <= math.MaxInt64/1000 {
			initAudio()
			audio.SetDuration(int64(math.Round(f * 1000)))
		}
	}

	if v, err := getFirstValue(meta, "xmpDM:genre"); err == nil {
		initAudio()
		audio.SetGenre(v)
	}

	// TODO: audio.HasDrm: not provided by tika
	// TODO: audio.IsVariableBitrate: not provided by tika

	if v, err := getFirstValue(meta, "dc:title"); err == nil {
		initAudio()
		audio.SetTitle(v)
	}

	if v, err := getFirstValue(meta, "xmpDM:trackNumber"); err == nil {
		if i, err := strconv.ParseInt(numberOfTotal(v), 10, 32); err == nil {
			initAudio()
			audio.SetTrack(int32(i))
		}
	}

	// TODO: audio.TrackCount: not provided by tika

	// the release date is either a year or a full date, e.g. "2004" or "2004-05-12"
	if v, err := getFirstValue(meta, "xmpDM:releaseDate"); err == nil {
		year, _, _ := strings.Cut(v, "-")
		if i, err := strconv.ParseInt(year, 10, 32); err == nil {
			initAudio()
			audio.SetYear(int32(i))
		}
	}

	return audio
}

// numberOfTotal returns the number from a "number/total" value like "7/12",
// which is how tika reports the track and disc numbers of mp3 files.
func numberOfTotal(v string) string {
	number, _, _ := strings.Cut(v, "/")
	return number
}

// parseFiniteFloat is strconv.ParseFloat that also rejects NaN and ±Inf, which JSON cannot encode.
func parseFiniteFloat(s string) (float64, error) {
	f, err := strconv.ParseFloat(s, 64)
	if err == nil && (math.IsNaN(f) || math.IsInf(f, 0)) {
		err = fmt.Errorf("non-finite value %q", s)
	}
	return f, err
}
