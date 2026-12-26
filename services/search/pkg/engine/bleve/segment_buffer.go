package bleve

import (
	zapv11 "github.com/blevesearch/zapx/v11"
	zapv12 "github.com/blevesearch/zapx/v12"
	zapv13 "github.com/blevesearch/zapx/v13"
	zapv14 "github.com/blevesearch/zapx/v14"
	zapv15 "github.com/blevesearch/zapx/v15"
	zapv16 "github.com/blevesearch/zapx/v16"
	zapv17 "github.com/blevesearch/zapx/v17"
)

// zapx sizes the buffer of a new segment from the previous one: the bytes per
// document of that segment times (new documents + 100). After a document with a
// lot of text, a single small document reserves about 100 times the size of that
// segment, which can be many gigabytes. A factor of 0 turns the estimate off and
// the buffer grows while the segment is written.
//
// An index keeps the segment version it was created with, so every version bleve
// supports has to be set. zapx reads these globals without locking, so they are
// set before any index is opened.
func init() {
	zapv11.NewSegmentBufferNumResultsFactor = 0
	zapv12.NewSegmentBufferNumResultsFactor = 0
	zapv13.NewSegmentBufferNumResultsFactor = 0
	zapv14.NewSegmentBufferNumResultsFactor = 0
	zapv15.NewSegmentBufferNumResultsFactor = 0
	zapv16.NewSegmentBufferNumResultsFactor = 0
	zapv17.NewSegmentBufferNumResultsFactor = 0
}
