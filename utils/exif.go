package utils

import (
	"bytes"
	"encoding/binary"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type PhotoMetadata struct {
	TakenAt      *time.Time
	Camera       *string
	Lens         *string
	FocalLength  *float64
	Aperture     *float64
	ExposureTime *float64
	ISO          *int
}

func ExtractPhotoMetadata(data []byte, mimeType string) PhotoMetadata {
	var meta PhotoMetadata

	tiff := findEXIF(data, mimeType)
	if tiff == nil {
		return meta
	}

	r, ok := newTIFFReader(tiff)
	if !ok {
		return meta
	}

	ifd0 := r.ifd(int(r.order.Uint32(tiff[4:])))
	maker := r.ascii(ifd0[0x010F])
	model := r.ascii(ifd0[0x0110])
	if camera := cameraName(maker, model); camera != "" {
		meta.Camera = &camera
	}

	exifIFD, ok := ifd0[0x8769]
	if !ok {
		return meta
	}
	ex := r.ifd(int(r.uint(exifIFD)))

	if s := r.ascii(ex[0x9003]); s != "" {
		if t, err := time.Parse("2006:01:02 15:04:05", s); err == nil {
			meta.TakenAt = &t
		}
	}
	if lens := r.ascii(ex[0xA434]); lens != "" {
		meta.Lens = &lens
	}
	if v, ok := r.rational(ex[0x920A]); ok && v > 0 {
		meta.FocalLength = &v
	}
	if v, ok := r.rational(ex[0x829D]); ok && v > 0 {
		meta.Aperture = &v
	}
	if v, ok := r.rational(ex[0x829A]); ok && v > 0 {
		meta.ExposureTime = &v
	}
	if e, ok := ex[0x8827]; ok {
		if iso := int(r.uint(e)); iso > 0 {
			meta.ISO = &iso
		}
	}

	return meta
}

func cameraName(maker, model string) string {
	if maker == "" || strings.HasPrefix(strings.ToLower(model), strings.ToLower(maker)) {
		return model
	}
	if model == "" {
		return maker
	}
	return maker + " " + model
}

func findEXIF(data []byte, mimeType string) []byte {
	switch mimeType {
	case "image/jpeg":
		if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
			return nil
		}
		for i := 2; i+4 <= len(data) && data[i] == 0xFF; {
			marker := data[i+1]
			if marker == 0xDA || marker == 0xD9 {
				return nil
			}
			length := int(binary.BigEndian.Uint16(data[i+2:]))
			end := i + 2 + length
			if length < 2 || end > len(data) {
				return nil
			}
			if payload := data[i+4 : end]; marker == 0xE1 && bytes.HasPrefix(payload, []byte("Exif\x00\x00")) {
				return payload[6:]
			}
			i = end
		}
	case "image/png":
		for i := len(pngSignature); i+12 <= len(data); {
			length := int(binary.BigEndian.Uint32(data[i:]))
			if i+12+length > len(data) {
				return nil
			}
			if string(data[i+4:i+8]) == "eXIf" {
				return data[i+8 : i+8+length]
			}
			i += 12 + length
		}
	case "image/webp":
		for i := 12; i+8 <= len(data); {
			size := int(binary.LittleEndian.Uint32(data[i+4:]))
			if i+8+size > len(data) {
				return nil
			}
			if string(data[i:i+4]) == "EXIF" {
				return bytes.TrimPrefix(data[i+8:i+8+size], []byte("Exif\x00\x00"))
			}
			i += 8 + size + size&1
		}
	}
	return nil
}

type tiffEntry struct {
	typ   uint16
	count uint32
	value []byte
}

type tiffReader struct {
	data  []byte
	order binary.ByteOrder
}

func newTIFFReader(data []byte) (*tiffReader, bool) {
	if len(data) < 8 {
		return nil, false
	}
	switch string(data[:2]) {
	case "II":
		return &tiffReader{data, binary.LittleEndian}, true
	case "MM":
		return &tiffReader{data, binary.BigEndian}, true
	}
	return nil, false
}

var tiffTypeSizes = map[uint16]int{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 7: 1, 9: 4, 10: 8}

func (r *tiffReader) ifd(offset int) map[uint16]tiffEntry {
	entries := map[uint16]tiffEntry{}
	if offset < 8 || offset+2 > len(r.data) {
		return entries
	}

	count := int(r.order.Uint16(r.data[offset:]))
	for n := range count {
		pos := offset + 2 + n*12
		if pos+12 > len(r.data) {
			break
		}

		typ := r.order.Uint16(r.data[pos+2:])
		cnt := r.order.Uint32(r.data[pos+4:])
		size, ok := tiffTypeSizes[typ]
		if !ok || cnt > 1<<16 {
			continue
		}

		total := size * int(cnt)
		value := r.data[pos+8 : pos+12]
		if total > 4 {
			off := int(r.order.Uint32(value))
			if off < 0 || off+total > len(r.data) {
				continue
			}
			value = r.data[off : off+total]
		}

		entries[r.order.Uint16(r.data[pos:])] = tiffEntry{typ, cnt, value[:min(total, len(value))]}
	}
	return entries
}

func (r *tiffReader) ascii(e tiffEntry) string {
	if e.typ != 2 {
		return ""
	}
	s, _, _ := strings.Cut(string(e.value), "\x00")
	s = strings.Map(func(r rune) rune {
		switch {
		case r == utf8.RuneError:
			return -1
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func (r *tiffReader) uint(e tiffEntry) uint32 {
	switch {
	case e.typ == 3 && len(e.value) >= 2:
		return uint32(r.order.Uint16(e.value))
	case e.typ == 4 && len(e.value) >= 4:
		return r.order.Uint32(e.value)
	}
	return 0
}

func (r *tiffReader) rational(e tiffEntry) (float64, bool) {
	if (e.typ != 5 && e.typ != 10) || len(e.value) < 8 {
		return 0, false
	}
	num, den := r.order.Uint32(e.value), r.order.Uint32(e.value[4:])
	if den == 0 {
		return 0, false
	}
	if e.typ == 10 {
		return float64(int32(num)) / float64(int32(den)), true
	}
	return float64(num) / float64(den), true
}
