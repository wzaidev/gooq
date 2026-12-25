// PicUrl subset from Acidify 2.0 qzone/FeedsReader.kt used by GroupAlbum.
package schemas

import "github.com/wzaidev/gooq/wire"

var QzonePicUrlSchema *wire.Schema

func init() {
	QzonePicUrlSchema = wire.NewSchema("PicUrl",
		wire.F("url", 1, wire.String),
		wire.F("width", 2, wire.Int32),
		wire.F("height", 3, wire.Int32),
	)
}
