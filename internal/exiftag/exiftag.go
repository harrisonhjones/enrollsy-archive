// Package exiftag writes capture details into a JPEG's EXIF data: who posted
// the photo, the caption and class, and when. Windows Explorer shows these as
// Authors, Comments, Tags and Date taken; photo apps read the standard fields.
package exiftag

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf16"

	exif "github.com/dsoprea/go-exif/v3"
	exifcommon "github.com/dsoprea/go-exif/v3/common"
	exifundefined "github.com/dsoprea/go-exif/v3/undefined"
	jpegstructure "github.com/dsoprea/go-jpeg-image-structure/v2"
)

// Meta is what gets written. Empty fields are left alone.
type Meta struct {
	Author   string    // who posted it (the teacher)
	Caption  string    // the post's comment
	Comment  string    // caption plus class, for UserComment and Comments
	Keywords []string  // for example the child's name and the class
	Taken    time.Time // post time; used only if the photo has no date taken
}

// IsJPEG reports whether a file name looks like a JPEG.
func IsJPEG(name string) bool {
	n := strings.ToLower(name)
	return strings.HasSuffix(n, ".jpg") || strings.HasSuffix(n, ".jpeg")
}

// Apply writes m into the JPEG at path, keeping its other EXIF data, and
// preserves the file's modification time.
func Apply(path string, m Meta) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	parsed, err := jpegstructure.NewJpegMediaParser().ParseFile(path)
	if err != nil {
		return fmt.Errorf("not a readable JPEG: %w", err)
	}
	sl := parsed.(*jpegstructure.SegmentList)

	rootIb, err := sl.ConstructExifBuilder()
	if err != nil {
		// No EXIF yet: start an empty block.
		im, err2 := exifcommon.NewIfdMappingWithStandard()
		if err2 != nil {
			return err2
		}
		rootIb = exif.NewIfdBuilder(im, exif.NewTagIndex(), exifcommon.IfdStandardIfdIdentity, exifcommon.EncodeDefaultByteOrder)
	}
	ifd0, err := exif.GetOrCreateIbFromRootIb(rootIb, "IFD")
	if err != nil {
		return err
	}
	exifIb, err := exif.GetOrCreateIbFromRootIb(rootIb, "IFD/Exif")
	if err != nil {
		return err
	}

	set := func(ib *exif.IfdBuilder, name string, v any) error {
		if err := ib.SetStandardWithName(name, v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}
	var errs []error
	if m.Author != "" {
		errs = append(errs, set(ifd0, "Artist", m.Author), set(ifd0, "XPAuthor", xp(m.Author)))
	}
	if m.Caption != "" {
		errs = append(errs, set(ifd0, "ImageDescription", m.Caption))
	}
	if m.Comment != "" {
		errs = append(errs, set(ifd0, "XPComment", xp(m.Comment)))
		order := exifcommon.EncodeDefaultByteOrder
		uc := exifundefined.Tag9286UserComment{
			EncodingType:  exifundefined.TagUndefinedType_9286_UserComment_Encoding_UNICODE,
			EncodingBytes: ucs2(m.Comment, order),
		}
		errs = append(errs, set(exifIb, "UserComment", uc))
	}
	if len(m.Keywords) > 0 {
		errs = append(errs, set(ifd0, "XPKeywords", xp(strings.Join(m.Keywords, ";"))))
	}
	if !m.Taken.IsZero() {
		if _, err := exifIb.FindTagWithName("DateTimeOriginal"); err != nil {
			stamp := m.Taken.Format("2006:01:02 15:04:05")
			errs = append(errs, set(exifIb, "DateTimeOriginal", stamp), set(exifIb, "DateTimeDigitized", stamp))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if err := sl.SetExif(rootIb); err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := sl.Write(&buf); err != nil {
		return err
	}
	tmp := path + ".exif.tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), st.Mode().Perm()); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Chtimes(path, st.ModTime(), st.ModTime())
}

// xp encodes Windows "XP" tags: UTF-16LE, NUL-terminated, as bytes.
func xp(s string) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 0, 2*len(u)+2)
	for _, r := range u {
		b = binary.LittleEndian.AppendUint16(b, r)
	}
	return append(b, 0, 0)
}

func ucs2(s string, order binary.ByteOrder) []byte {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, r := range u {
		order.PutUint16(b[2*i:], r)
	}
	return b
}

// Read returns the fields this package writes, for tests and checks.
func Read(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw, err := exif.SearchAndExtractExif(data)
	if err != nil {
		return nil, err
	}
	entries, _, err := exif.GetFlatExifData(raw, nil)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range entries {
		switch e.TagName {
		case "XPAuthor", "XPComment", "XPKeywords":
			if b, ok := e.Value.([]byte); ok {
				out[e.TagName] = fromXP(b)
			}
		case "UserComment":
			if uc, ok := e.Value.(exifundefined.Tag9286UserComment); ok {
				u := make([]uint16, len(uc.EncodingBytes)/2)
				for i := range u {
					u[i] = exifcommon.EncodeDefaultByteOrder.Uint16(uc.EncodingBytes[2*i:])
				}
				out[e.TagName] = string(utf16.Decode(u))
			}
		default:
			out[e.TagName] = strings.TrimRight(e.FormattedFirst, "\x00")
		}
	}
	return out, nil
}

func fromXP(b []byte) string {
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(b[2*i:])
	}
	return strings.TrimRight(string(utf16.Decode(u)), "\x00")
}
