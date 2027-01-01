package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// A File made an Image (ADR-0113, item 8): a class's next version may
// turn a stored variable of the schema File into one of the schema Image,
// an object or rows, when every value the documents hold now is a picture
// the server measures. What a past version held is not asked: the file's
// columns stay as they are, holding the history, which is read under the
// versions that wrote it, as files; the Image's are added beside them. A document adopts the new version at
// its next commit, or by Migrate, and its file then becomes the Image's,
// measured and filled as any Image is.

// fileToImage says whether a new version turns a stored File into an
// Image of the same shape.
func fileToImage(ov, nv *model.Variable) bool {
	if ov == nil || nv == nil || ov.Computed || nv.Computed || ov.Live() || nv.Live() || ov.Type.Kind != nv.Type.Kind {
		return false
	}
	if ov.Type.Kind != formula.KindObject && ov.Type.Kind != formula.KindRows {
		return false
	}
	return strings.EqualFold(ov.Type.Schema(), model.FileSchema) && strings.EqualFold(nv.Type.Schema(), model.ImageSchema)
}

// variableOf is the variable of the class with the name, or nil.
func variableOf(cls *model.Class, name string) *model.Variable {
	v, _ := cls.Variable(name)
	return v
}

// heldFile is a file a variable holds, with the first document that
// holds it.
type heldFile struct{ hash, id string }

// heldFiles lists the files a File variable of the old version holds
// in the documents as they are now, once each, with the first document
// by its id. The history is not read: a past version keeps its files as
// files (ADR-0113, item 8).
func (s *Store) heldFiles(ctx context.Context, old *class, name string) ([]heldFile, error) {
	var query string
	if ch, ok := old.childOfName(name); ok {
		i, ok := ch.leafIndex["HASH"]
		if !ok {
			return nil, nil
		}
		// the rows of each document's current version: a list keeps the
		// rows of every version, by the version that wrote them
		col := "r." + quote(ch.leaves[i].column)
		query = "SELECT " + col + `, min(r."doc_id") FROM ` + quote(ch.table) + " r JOIN " + quote(old.table) + ` d ON d."id" = r."doc_id" AND d."version" = r."version" WHERE ` + col + " IS NOT NULL AND " + col + " <> '' GROUP BY " + col + ` ORDER BY min(r."doc_id"), ` + col
	} else {
		i, ok := old.leafIndex[strings.ToUpper(name)+".HASH"]
		if !ok {
			return nil, nil
		}
		col := quote(old.leaves[i].column)
		query = "SELECT " + col + `, min("id") FROM ` + quote(old.table) + " WHERE " + col + " IS NOT NULL AND " + col + " <> '' GROUP BY " + col + ` ORDER BY min("id"), ` + col
	}
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, storageErr("read the files of "+old.cls.Name+"."+name, err)
	}
	defer rows.Close()
	var out []heldFile
	for rows.Next() {
		var f heldFile
		if err := rows.Scan(&f.hash, &f.id); err != nil {
			return nil, storageErr("read the files of "+old.cls.Name+"."+name, err)
		}
		out = append(out, f)
	}
	return out, storageErr("read the files of "+old.cls.Name+"."+name, rows.Err())
}

// imageRetypeDiagnostics refuses a File made an Image while one of its
// files is no picture the server measures, naming the first document
// that holds one. A file put before the engine measured pictures is read
// and measured here, and kept nowhere: the version that is taken keeps
// it (measureHeldFiles).
func (s *Store) imageRetypeDiagnostics(ctx context.Context, old *class, nv *model.Variable, path string) model.Diagnostics {
	files, err := s.heldFiles(ctx, old, nv.Name)
	if err != nil {
		return model.Diagnostics{{Code: model.CodeBadValue, Path: path, Pos: -1, Message: err.Error()}}
	}
	for _, f := range files {
		picture, large, err := s.isPicture(ctx, f.hash)
		if err != nil {
			return model.Diagnostics{{Code: model.CodeBadValue, Path: path, Pos: -1, Message: err.Error()}}
		}
		if picture && !large {
			continue
		}
		why := "is no picture the server measures: not a PNG, a JPEG, a GIF or a WebP"
		if large {
			why = fmt.Sprintf("has more than the %d million pixels the server draws", MaxPicturePixels/1_000_000)
		}
		return model.Diagnostics{{Code: model.CodeBadValue, Path: path, Pos: -1,
			Message: fmt.Sprintf("the document %s:%s holds the file %s in %s, which %s; a File becomes an Image only when every file the documents hold now is a picture", old.cls.Name, f.id, f.hash, nv.Name, why),
			Hint:    "keep " + nv.Name + " a File, and add an Image variable beside it"}}
	}
	return nil
}

// isPicture says whether the blob is a picture the server measures, and
// whether it has more pixels than it draws: from the measure kept, or
// from the bytes when none is.
func (s *Store) isPicture(ctx context.Context, hash string) (picture, large bool, err error) {
	k, err := s.keptImage(ctx, s.db, hash)
	if err != nil {
		return false, false, err
	}
	if k != nil {
		return true, k.tooLarge, nil
	}
	data, err := s.blobBytes(ctx, hash)
	if err != nil {
		return false, false, err
	}
	m, ok := measurePicture(data)
	return ok, ok && m.tooLarge, nil
}

func (s *Store) blobBytes(ctx context.Context, hash string) ([]byte, error) {
	rc, _, err := s.blobs.Open(ctx, hash)
	if err != nil {
		return nil, &Error{Code: CodeStorage, Message: "open the blob " + hash + " to measure it: " + err.Error()}
	}
	defer rc.Close()
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, &Error{Code: CodeStorage, Message: "read the blob " + hash + " to measure it: " + err.Error()}
	}
	return data, nil
}

// measureHeldFiles measures, once, the files of every File the new
// version makes an Image that were put before the engine measured
// pictures, inside the transaction that defines the version: the caller
// holds the writer.
func (s *Store) measureHeldFiles(ctx context.Context, old, c *class) error {
	for _, nv := range c.cls.Variables {
		ocv := old.byName[strings.ToUpper(nv.Name)]
		if ocv == nil || s.ownImage || !fileToImage(ocv.v, nv) {
			continue
		}
		files, err := s.heldFiles(ctx, old, nv.Name)
		if err != nil {
			return err
		}
		for _, f := range files {
			if err := s.measure(ctx, f.hash, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// putHeld puts the bytes of a small copy while the caller holds the
// writer: the database's own store writes on the writer, in the caller's
// transaction; any other store takes them as it always does.
func (s *Store) putHeld(ctx context.Context, data []byte) (string, int64, error) {
	if _, ok := s.blobs.(sqliteBlobs); !ok {
		return s.blobs.Put(ctx, bytes.NewReader(data), s.maxBlob)
	}
	if int64(len(data)) > s.maxBlob {
		return "", 0, ErrBlobTooLarge
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	if _, err := s.writer.ExecContext(ctx, "INSERT INTO blobs (hash, size, bytes, put_at) VALUES (?, ?, ?, ?) ON CONFLICT (hash) DO NOTHING", hash, len(data), data, s.now().Unix()); err != nil {
		return "", 0, storageErr("store the blob", err)
	}
	return hash, int64(len(data)), nil
}

// adoptImages carries a document's files into the Images a new version
// made of them, when the document adopts that version: each file is the
// Image's, measured and filled. A list of files becomes a list of Images
// unless the command gives the list itself.
func (s *Store) adoptImages(ctx context.Context, from, c *class, before, after *docRow, kids map[*child][]childRow) *Error {
	for _, nv := range c.cls.Variables {
		ocv := from.byName[strings.ToUpper(nv.Name)]
		if ocv == nil || s.ownImage || !fileToImage(ocv.v, nv) {
			continue
		}
		if ch, ok := c.childOfName(nv.Name); ok {
			prev, ok := from.childOfName(nv.Name)
			if !ok || prev.selectRows == nil {
				continue
			}
			rows, err := prev.load(ctx, prev.selectRows, before.id, before.version)
			if err != nil {
				return &Error{Code: CodeStorage, Variable: nv.Name, Message: err.Error()}
			}
			out := make([]childRow, len(rows))
			for r, old := range rows {
				row := make(childRow, len(ch.leaves))
				for _, f := range []string{"HASH", "NAME", "MEDIA_TYPE", "SIZE"} {
					oi, ok1 := prev.leafIndex[f]
					ni, ok2 := ch.leafIndex["FILE."+f]
					if ok1 && ok2 {
						row[ni] = old[oi]
					}
				}
				for _, ip := range ch.images {
					if e := s.checkImage(ctx, row, ip, fmt.Sprintf("%s[%d]", nv.Name, r)); e != nil {
						return e
					}
				}
				out[r] = row
			}
			kids[ch] = out
			continue
		}
		key := strings.ToUpper(nv.Name)
		for _, f := range []string{"HASH", "NAME", "MEDIA_TYPE", "SIZE"} {
			oi, ok1 := from.leafIndex[key+"."+f]
			ni, ok2 := c.leafIndex[key+".FILE."+f]
			if ok1 && ok2 {
				after.vals[ni] = before.vals[oi]
			}
		}
		for _, ip := range c.images {
			if strings.EqualFold(ip.path, nv.Name) {
				if e := s.checkImage(ctx, after.vals, ip, nv.Name); e != nil {
					return e
				}
			}
		}
	}
	return nil
}
