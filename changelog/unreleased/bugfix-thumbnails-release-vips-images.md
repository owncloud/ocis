Bugfix: Release libvips images after generating a thumbnail

The thumbnails service never released the libvips images it decoded and
resized, leaving them to Go finalizers. Go's garbage collector does not see
libvips memory and runs based on the Go heap only, so the native memory of
earlier images piled up across requests. Under a memory limit the thumbnails
service was repeatedly OOM-killed, even for ordinary photos within the
configured `THUMBNAILS_MAX_INPUT_WIDTH` and `THUMBNAILS_MAX_INPUT_HEIGHT`, and
raising the memory limit did not help because the garbage collector then ran
even later.

The source image and the generated thumbnail are now released as soon as a
thumbnail has been generated, including on error paths.

https://github.com/owncloud/ocis/pull/13812
