Bugfix: Restrict media types of EPUB book resources

The EPUB reader now creates the urls for files inside a book, such as images,
fonts, styles and the cover, only with media types that browsers display as
passive content. SVG files are provided as data urls. Files of any other
type are provided as downloads.

https://github.com/owncloud/ocis-private/pull/5
