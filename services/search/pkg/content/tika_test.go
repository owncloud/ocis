package content_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/stretchr/testify/mock"

	libregraph "github.com/owncloud/libre-graph-api-go"
	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	conf "github.com/owncloud/ocis/v2/services/search/pkg/config/defaults"
	"github.com/owncloud/ocis/v2/services/search/pkg/content"
	contentMocks "github.com/owncloud/ocis/v2/services/search/pkg/content/mocks"
)

var _ = Describe("Tika", func() {
	Describe("extract", func() {
		var (
			body         string
			fullResponse string
			language     string
			version      string
			tika4        bool
			srv          *httptest.Server
			tika         *content.Tika
		)

		BeforeEach(func() {
			body = ""
			language = ""
			version = "Apache Tika 3.2.2"
			tika4 = false
			fullResponse = ""
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				out := ""
				switch req.URL.Path {
				case "/version":
					out = version
				// tika 3.x serves /language/string, tika 4.x only /language
				case "/language/string":
					if tika4 {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					out = language
				case "/language":
					if !tika4 {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					out = language
				case "/rmeta/text":
					// tika 4.x renamed X-TIKA:content to tk:content
					contentKey := "X-TIKA:content"
					if tika4 {
						contentKey = "tk:content"
					}
					if fullResponse != "" {
						out = fullResponse
					} else {
						out = fmt.Sprintf(`[{"%s":"%s"}]`, contentKey, body)
					}
				}

				_, _ = w.Write([]byte(out))
			}))

		})

		JustBeforeEach(func() {
			cfg := conf.DefaultConfig()
			cfg.Extractor.Tika.TikaURL = srv.URL
			cfg.Extractor.Tika.CleanStopWords = true

			var err error
			tika, err = content.NewTikaExtractor(nil, log.NewLogger(), cfg)
			Expect(err).ToNot(HaveOccurred())
			Expect(tika).ToNot(BeNil())

			retriever := &contentMocks.Retriever{}
			retriever.On("Retrieve", mock.Anything, mock.Anything, mock.Anything).Return(io.NopCloser(strings.NewReader(body)), nil)

			tika.Retriever = retriever
		})

		AfterEach(func() {
			srv.Close()
		})

		It("skips non file resources", func() {
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{})
			Expect(err).ToNot(HaveOccurred())
			Expect(doc.Content).To(Equal(""))
		})

		It("adds content", func() {
			body = "any body"

			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())
			Expect(doc.Content).To(Equal(body))
		})

		It("adds audio content", func() {
			fullResponse = `[
				{
					"xmpDM:genre": "Some Genre",
					"xmpDM:album": "Some Album",
					"xmpDM:trackNumber": "7",
					"xmpDM:discNumber": "4",
					"xmpDM:releaseDate": "2004",
					"xmpDM:artist": "Some Artist",
					"xmpDM:albumArtist": "Some AlbumArtist",
					"xmpDM:audioCompressor": "MP3",
					"xmpDM:audioChannelType": "Stereo",
					"version": "MPEG 3 Layer III Version 1",
					"xmpDM:logComment": "some comment",
					"xmpDM:audioSampleRate": "44100",
					"channels": "2",
					"dc:title": "Some Title",
					"xmpDM:duration": "225",
					"Content-Type": "audio/mpeg",
					"samplerate": "44100"
				}
			]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())

			audio := doc.Audio
			Expect(audio).ToNot(BeNil())

			Expect(audio.Album).To(Equal(libregraph.PtrString("Some Album")))
			Expect(audio.AlbumArtist).To(Equal(libregraph.PtrString("Some AlbumArtist")))
			Expect(audio.Artist).To(Equal(libregraph.PtrString("Some Artist")))
			// Expect(audio.Bitrate).To(Equal(libregraph.PtrInt64(192)))
			// Expect(audio.Composers).To(Equal(libregraph.PtrString("Some Composers")))
			// Expect(audio.Copyright).To(Equal(libregraph.PtrString("Some Copyright")))
			Expect(audio.Disc).To(Equal(libregraph.PtrInt32(4)))
			// Expect(audio.DiscCount).To(Equal(libregraph.PtrInt32(5)))
			Expect(audio.Duration).To(Equal(libregraph.PtrInt64(225000)))
			Expect(audio.Genre).To(Equal(libregraph.PtrString("Some Genre")))
			// Expect(audio.HasDrm).To(Equal(libregraph.PtrBool(false)))
			// Expect(audio.IsVariableBitrate).To(Equal(libregraph.PtrBool(true)))
			Expect(audio.Title).To(Equal(libregraph.PtrString("Some Title")))
			Expect(audio.Track).To(Equal(libregraph.PtrInt32(7)))
			// Expect(audio.TrackCount).To(Equal(libregraph.PtrInt32(9)))
			Expect(audio.Year).To(Equal(libregraph.PtrInt32(2004)))

		})

		It("adds audio content in the formats tika reports for mp3 files", func() {
			fullResponse = `[
				{
					"xmpDM:trackNumber": "7/12",
					"xmpDM:discNumber": "1/2",
					"xmpDM:releaseDate": "2004-05-12",
					"xmpDM:duration": "225.6211395263672",
					"Content-Type": "audio/mpeg"
				}
			]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())

			audio := doc.Audio
			Expect(audio).ToNot(BeNil())

			Expect(audio.Disc).To(Equal(libregraph.PtrInt32(1)))
			Expect(audio.Duration).To(Equal(libregraph.PtrInt64(225621)))
			Expect(audio.Track).To(Equal(libregraph.PtrInt32(7)))
			Expect(audio.Year).To(Equal(libregraph.PtrInt32(2004)))
		})

		DescribeTable("skips an audio duration that is not a valid number of seconds",
			func(duration string) {
				fullResponse = fmt.Sprintf(`[
					{
						"xmpDM:genre": "Rock",
						"xmpDM:duration": %q,
						"Content-Type": "audio/mpeg"
					}
				]`, duration)
				doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
					Type: provider.ResourceType_RESOURCE_TYPE_FILE,
					Size: 1,
				})
				Expect(err).ToNot(HaveOccurred())

				audio := doc.Audio
				Expect(audio).ToNot(BeNil())
				Expect(audio.Genre).To(Equal(libregraph.PtrString("Rock")))
				Expect(audio.Duration).To(BeNil())
			},
			Entry("NaN", "NaN"),
			Entry("Inf", "Inf"),
			Entry("-Inf", "-Inf"),
			Entry("negative", "-1.5"),
			Entry("too large for int64 milliseconds", "1e300"),
		)

		It("adds location content", func() {
			fullResponse = `[
				{
					"geo:lat": "49.48675890884328",
					"geo:long": "11.103870357204285"
				}
			]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())

			location := doc.Location
			Expect(location).ToNot(BeNil())

			// TODO: Altitude is not supported right now
			Expect(location.Altitude).To(BeNil())
			Expect(location.Latitude).To(Equal(libregraph.PtrFloat64(49.48675890884328)))
			Expect(location.Longitude).To(Equal(libregraph.PtrFloat64(11.103870357204285)))
		})

		It("adds the altitude reported by tika 4.x as geo:alt", func() {
			fullResponse = `[{"geo:lat": "43.467157", "geo:long": "11.885395", "geo:alt": "100"}]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())
			Expect(doc.Location).ToNot(BeNil())
			Expect(doc.Location.Altitude).To(Equal(libregraph.PtrFloat64(100)))
		})

		It("adds the altitude reported by tika 3.x as GPS:GPS Altitude", func() {
			fullResponse = `[{"geo:lat": "43.467157", "geo:long": "11.885395", "GPS:GPS Altitude": "227.4 metres"}]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())
			Expect(doc.Location).ToNot(BeNil())
			Expect(doc.Location.Altitude).To(Equal(libregraph.PtrFloat64(227.4)))
		})

		It("does not set non-finite photo and location values", func() {
			fullResponse = `[{
				"tiff:Make": "Canon",
				"exif:FNumber": "Inf",
				"exif:FocalLength": "NaN",
				"geo:lat": "+Inf",
				"geo:long": "-Inf",
				"geo:alt": "NaN"
			}]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())

			Expect(doc.Photo).ToNot(BeNil())
			Expect(doc.Photo.FNumber).To(BeNil())
			Expect(doc.Photo.FocalLength).To(BeNil())
			Expect(doc.Location).To(BeNil())
		})

		It("adds image content", func() {
			fullResponse = `[
				{
					"tiff:ImageWidth": "100",
					"tiff:ImageLength": "100"
				}
			]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())

			image := doc.Image
			Expect(image).ToNot(BeNil())

			Expect(image.Width).To(Equal(libregraph.PtrInt32(100)))
			Expect(image.Height).To(Equal(libregraph.PtrInt32(100)))
		})

		It("adds photo content", func() {
			fullResponse = `[
				{
					"tiff:Make": "Canon",
					"tiff:Model": "Canon EOS 5D",
					"exif:ExposureTime": "0.001",
					"exif:FNumber": "1.8",
					"exif:FocalLength": "50",
					"exif:IsoSpeedRatings": "100",
					"tiff:Orientation": "1",
					"exif:DateTimeOriginal": "2018-01-01T12:34:56"
				}
			]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())

			photo := doc.Photo
			Expect(photo).ToNot(BeNil())

			Expect(photo.CameraMake).To(Equal(libregraph.PtrString("Canon")))
			Expect(photo.CameraModel).To(Equal(libregraph.PtrString("Canon EOS 5D")))
			Expect(photo.ExposureNumerator).To(Equal(libregraph.PtrFloat64(1)))
			Expect(photo.ExposureDenominator).To(Equal(libregraph.PtrFloat64(1000)))
			Expect(photo.FNumber).To(Equal(libregraph.PtrFloat64(1.8)))
			Expect(photo.FocalLength).To(Equal(libregraph.PtrFloat64(50)))
			Expect(photo.Iso).To(Equal(libregraph.PtrInt32(100)))
			Expect(photo.Orientation).To(Equal(libregraph.PtrInt32(1)))
			Expect(photo.TakenDateTime).To(Equal(libregraph.PtrTime(time.Date(2018, 1, 1, 12, 34, 56, 0, time.UTC))))
		})

		It("does not set an exposure denominator for a zero exif:ExposureTime", func() {
			fullResponse = `[
				{
					"tiff:Make": "Canon",
					"exif:ExposureTime": "0"
				}
			]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())

			Expect(doc.Photo).ToNot(BeNil())
			Expect(doc.Photo.ExposureDenominator).To(BeNil())
			Expect(doc.Photo.ExposureNumerator).To(BeNil())
		})

		It("does not set an exposure denominator that overflows for a tiny exif:ExposureTime", func() {
			fullResponse = `[
				{
					"tiff:Make": "Canon",
					"exif:ExposureTime": "1e-320"
				}
			]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())

			Expect(doc.Photo).ToNot(BeNil())
			Expect(doc.Photo.ExposureDenominator).To(BeNil())
			Expect(doc.Photo.ExposureNumerator).To(BeNil())
		})

		It("falls back to Base ISO when exif:IsoSpeedRatings is absent", func() {
			fullResponse = `[
				{
					"tiff:Make": "Canon",
					"Base ISO": "200"
				}
			]`
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())

			Expect(doc.Photo).ToNot(BeNil())
			Expect(doc.Photo.Iso).To(Equal(libregraph.PtrInt32(200)))
		})

		It("extracts metadata from oversized files using truncated stream", func() {
			fullResponse = `[
				{
					"tiff:Make": "Google",
					"tiff:Model": "Pixel 7",
					"exif:FNumber": "1.85",
					"exif:FocalLength": "6.81",
					"Base ISO": "58",
					"tiff:Orientation": "1",
					"exif:DateTimeOriginal": "2024-06-15T14:30:00",
					"tiff:ImageWidth": "4080",
					"tiff:ImageLength": "3072"
				}
			]`

			tika.ContentExtractionSizeLimit = 10

			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 8_000_000,
			})
			Expect(err).ToNot(HaveOccurred())

			Expect(doc.Photo).ToNot(BeNil())
			Expect(doc.Photo.CameraMake).To(Equal(libregraph.PtrString("Google")))
			Expect(doc.Photo.CameraModel).To(Equal(libregraph.PtrString("Pixel 7")))
			Expect(doc.Photo.TakenDateTime).ToNot(BeNil())

			Expect(doc.Image).ToNot(BeNil())
			Expect(doc.Image.Width).To(Equal(libregraph.PtrInt32(4080)))
			Expect(doc.Image.Height).To(Equal(libregraph.PtrInt32(3072)))
		})

		It("removes stop words", func() {
			body = "body to test stop words!!! against almost everyone"
			language = "en"

			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())
			Expect(doc.Content).To(Equal("body test stop words!!!"))
		})

		Context("with tika 4.x", func() {
			BeforeEach(func() {
				tika4 = true
				version = "Apache Tika 4.2.0"
			})

			It("adds content", func() {
				body = "any body"

				doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
					Type: provider.ResourceType_RESOURCE_TYPE_FILE,
					Size: 1,
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(doc.Content).To(Equal(body))
			})

			It("removes stop words", func() {
				body = "body to test stop words!!! against almost everyone"
				language = "en"

				doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
					Type: provider.ResourceType_RESOURCE_TYPE_FILE,
					Size: 1,
				})
				Expect(err).ToNot(HaveOccurred())
				Expect(doc.Content).To(Equal("body test stop words!!!"))
			})
		})

		It("keeps stop words", func() {
			body = "body to test stop words!!! against almost everyone"
			language = "en"

			tika.CleanStopWords = false
			doc, err := tika.Extract(context.TODO(), &provider.ResourceInfo{
				Type: provider.ResourceType_RESOURCE_TYPE_FILE,
				Size: 1,
			})
			Expect(err).ToNot(HaveOccurred())
			Expect(doc.Content).To(Equal(body))
		})
	})
})
