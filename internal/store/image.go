package store

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"path"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// The schema Image (ADR-0113): a picture is a File inside, with the small
// copy the server drew of it, its width and height as it is seen, and its
// words. The server measures a picture when its bytes are put, keeps the
// measure beside the hash in fado_images, whichever store holds the
// bytes, and fills the measure into an Image in the commit that sets it;
// the commit draws nothing.

// imagesDDL is the table of the measures: made when a database is opened,
// an older one too, with no change to the schema's number. An older
// engine leaves it alone.
var imagesDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_images (hash TEXT PRIMARY KEY, kind TEXT NOT NULL, width INTEGER NOT NULL, height INTEGER NOT NULL, too_large INTEGER NOT NULL, small_hash TEXT NOT NULL, small_size INTEGER NOT NULL, small_type TEXT NOT NULL, measured_at INTEGER NOT NULL)`,
}

// ImageInfo is what the server measured of a picture (ADR-0113): its
// size as it is seen, and its small copy, when it has one.
type ImageInfo struct {
	Width  int64     `json:"width"`
	Height int64     `json:"height"`
	Small  *FileInfo `json:"small,omitempty"`
	// TooLarge says the picture has more pixels than the server draws:
	// it is kept as a file and cannot be an Image.
	TooLarge bool `json:"too_large,omitempty"`
}

// kept is a row of fado_images.
type kept struct {
	kind                 string
	width, height        int64
	tooLarge             bool
	smallHash, smallType string
	smallSize            int64
}

func (k *kept) info(name string) *ImageInfo {
	out := &ImageInfo{Width: k.width, Height: k.height, TooLarge: k.tooLarge}
	if k.smallHash != "" {
		out.Small = &FileInfo{Hash: k.smallHash, Name: smallName(name, k.smallType), MediaType: k.smallType, Size: k.smallSize}
	}
	return out
}

// smallName is the name of the small copy of a file: its own name with
// "-small" before the ending the copy's kind has.
func smallName(name, mediaType string) string {
	ext := ".jpg"
	if mediaType == "image/png" {
		ext = ".png"
	}
	stem := strings.TrimSuffix(name, path.Ext(name))
	if stem == "" {
		stem = "picture"
	}
	return stem + "-small" + ext
}

// ImageOf answers what the server measured of the picture with the hash,
// and nil when it measured none: the bytes are no picture, or were put
// before the engine measured pictures. name is the file's name, which
// names the small copy.
func (s *Store) ImageOf(ctx context.Context, hash, name string) (*ImageInfo, error) {
	k, err := s.keptImage(ctx, s.db, hash)
	if err != nil || k == nil {
		return nil, err
	}
	return k.info(name), nil
}

// querier is what a measure is read through: the database, or the
// writer inside a commit.
type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Store) keptImage(ctx context.Context, q querier, hash string) (*kept, error) {
	var k kept
	var large int64
	err := q.QueryRowContext(ctx, "SELECT kind, width, height, too_large, small_hash, small_size, small_type FROM fado_images WHERE hash = ?", hash).
		Scan(&k.kind, &k.width, &k.height, &large, &k.smallHash, &k.smallSize, &k.smallType)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, storageErr("read the measure of a picture", err)
	}
	k.tooLarge = large != 0
	return &k, nil
}

// measureBlob measures the blob with the hash when its bytes are a
// picture, as a put does: the caller holds no lock.
func (s *Store) measureBlob(ctx context.Context, hash string) error {
	return s.measure(ctx, hash, false)
}

// measure measures the blob with the hash when its bytes are a picture,
// draws its small copy and puts it through the same store, and keeps the
// measure. It does nothing for a blob that is no picture, or one
// measured before. held says the caller holds the writer, inside a
// transaction of its own; otherwise the store's put of the copy and the
// keeping of the measure each take the writer's lock for a moment.
func (s *Store) measure(ctx context.Context, hash string, held bool) error {
	if k, err := s.keptImage(ctx, s.db, hash); err != nil || k != nil {
		return err
	}
	data, err := s.blobBytes(ctx, hash)
	if err != nil {
		return err
	}
	m, ok := measurePicture(data)
	if !ok {
		return nil
	}
	k := kept{kind: m.kind, width: int64(m.width), height: int64(m.height), tooLarge: m.tooLarge}
	cp, made, err := smallCopy(data, m)
	if err != nil {
		return &Error{Code: CodeStorage, Message: "draw the small copy: " + err.Error()}
	}
	if made {
		var h string
		var n int64
		if held {
			h, n, err = s.putHeld(ctx, cp.data)
		} else {
			h, n, err = s.blobs.Put(ctx, bytes.NewReader(cp.data), s.maxBlob)
		}
		if err != nil {
			return &Error{Code: CodeStorage, Message: "store the small copy: " + err.Error()}
		}
		k.smallHash, k.smallSize, k.smallType = h, n, cp.mediaType
	}
	if !held {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed {
			return errf(CodeClosed, "", "the store is closed")
		}
	}
	large := 0
	if k.tooLarge {
		large = 1
	}
	_, err = s.writer.ExecContext(ctx, "INSERT INTO fado_images (hash, kind, width, height, too_large, small_hash, small_size, small_type, measured_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (hash) DO NOTHING",
		hash, k.kind, k.width, k.height, large, k.smallHash, k.smallSize, k.smallType, s.now().Unix())
	return storageErr("keep the measure of a picture", err)
}

// imagePair is where an Image keeps its parts among the leaves of a row:
// the file's hash, name and media type, the small copy's four facts, the
// width and the height, and the path for messages. An index is -1 when
// the leaf is not there.
type imagePair struct {
	fileHash, fileName, fileMedia               int
	smallHash, smallName, smallMedia, smallSize int
	width, height                               int
	path                                        string
}

// imagePairs finds the Image objects below a type at a prefix, as
// filePairs finds the files.
func imagePairs(prefix string, t formula.Type, index map[string]int) []imagePair {
	if t.Kind != formula.KindObject && t.Kind != formula.KindRows {
		return nil
	}
	join := func(f string) string {
		if prefix == "" {
			return f
		}
		return prefix + "." + f
	}
	if strings.EqualFold(t.Schema(), model.ImageSchema) {
		at := func(f string) int {
			i, ok := index[strings.ToUpper(join(f))]
			if !ok {
				return -1
			}
			return i
		}
		return []imagePair{{fileHash: at("file.hash"), fileName: at("file.name"), fileMedia: at("file.media_type"),
			smallHash: at("small.hash"), smallName: at("small.name"), smallMedia: at("small.media_type"), smallSize: at("small.size"),
			width: at("width"), height: at("height"), path: prefix}}
	}
	var out []imagePair
	for _, f := range t.Fields() {
		out = append(out, imagePairs(join(f.Name), f.Type, index)...)
	}
	return out
}

// checkImages fills and checks the Images a commit sets (ADR-0113, item
// 4): the file must be a picture the server measured; the width, the
// height and the small copy are the server's, filled from the measure
// when left out and refused when they differ from it. It reads the
// measure on the writer, inside the commit, and draws nothing. A class
// with no Image passes through without a look.
func (s *Store) checkImages(ctx context.Context, c *class, row *docRow, dirty []bool, kids map[*child][]childRow) *Error {
	for _, ip := range c.images {
		cv := c.byName[strings.ToUpper(strings.SplitN(ip.path, ".", 2)[0])]
		if cv == nil || !dirty[cv.idx] {
			continue
		}
		if err := s.checkImage(ctx, row.vals, ip, ip.path); err != nil {
			return err
		}
	}
	for ch, rows := range kids {
		if len(ch.images) == 0 {
			continue
		}
		for i, r := range rows {
			for _, ip := range ch.images {
				p := fmt.Sprintf("%s[%d]", ch.v.Name, i)
				if ip.path != "" {
					p += "." + ip.path
				}
				if err := s.checkImage(ctx, r, ip, p); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *Store) checkImage(ctx context.Context, vals []formula.Value, ip imagePair, at string) *Error {
	if ip.fileHash < 0 || vals[ip.fileHash].IsBlank() {
		return nil
	}
	hash := vals[ip.fileHash].Str()
	k, err := s.keptImage(ctx, s.writer, hash)
	if err != nil {
		return &Error{Code: CodeStorage, Variable: at, Message: err.Error()}
	}
	what := "the file " + hash
	if ip.fileName >= 0 && vals[ip.fileName].Str() != "" {
		what = "the file " + vals[ip.fileName].Str()
	}
	if ip.fileMedia >= 0 && vals[ip.fileMedia].Str() != "" {
		what += " (" + vals[ip.fileMedia].Str() + ")"
	}
	if k == nil {
		return hintf(CodeNotAnImage, at, what+" is not a picture the server measured",
			"put a PNG, a JPEG, a GIF or a WebP picture, and set the facts its put answers; a picture put before the engine measured pictures is measured when it is put again")
	}
	if k.tooLarge {
		return hintf(CodeNotAnImage, at, fmt.Sprintf("%s has %d by %d pixels, more than the %d million the server draws", what, k.width, k.height, MaxPicturePixels/1_000_000),
			"keep it as a File, or put a smaller copy of it as the picture")
	}
	if e := fillInt(vals, ip.width, k.width, at+".width", "width"); e != nil {
		return e
	}
	if e := fillInt(vals, ip.height, k.height, at+".height", "height"); e != nil {
		return e
	}
	if ip.smallHash < 0 {
		return nil
	}
	given := vals[ip.smallHash]
	if k.smallHash == "" {
		if !given.IsBlank() {
			return hintf(CodeBadValue, at+".small", fmt.Sprintf("%s of %d by %d pixels has no small copy, and the value gives one", what, k.width, k.height),
				"leave small out: the server fills it")
		}
		return nil
	}
	if !given.IsBlank() && given.Str() != k.smallHash {
		return hintf(CodeBadValue, at+".small", "the small copy "+given.Str()+" is not the one the server drew of "+what+", "+k.smallHash,
			"leave small out: the server fills it")
	}
	vals[ip.smallHash] = formula.Text(k.smallHash)
	if ip.smallSize >= 0 {
		if e := fillInt(vals, ip.smallSize, k.smallSize, at+".small.size", "size"); e != nil {
			return e
		}
	}
	if ip.smallMedia >= 0 && vals[ip.smallMedia].IsBlank() {
		vals[ip.smallMedia] = formula.Text(k.smallType)
	}
	if ip.smallName >= 0 && vals[ip.smallName].IsBlank() {
		name := ""
		if ip.fileName >= 0 {
			name = vals[ip.fileName].Str()
		}
		vals[ip.smallName] = formula.Text(smallName(name, k.smallType))
	}
	return nil
}

// fillInt fills a whole number the server measured, or refuses a given
// one that differs from it.
func fillInt(vals []formula.Value, i int, want int64, at, what string) *Error {
	if i < 0 {
		return nil
	}
	if v := vals[i]; !v.IsBlank() {
		if v.Mant() != want || v.Scale() != 0 {
			return hintf(CodeBadValue, at, fmt.Sprintf("the %s %s differs from the %d the server measured", what, formula.Render(v), want),
				"leave it out: the server fills it")
		}
		return nil
	}
	vals[i] = formula.Decimal(want, 0)
	return nil
}
