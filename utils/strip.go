package utils

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"strings"
)

var errMalformed = errors.New("malformed file")

func StripMetadata(data []byte, mimeType, ext string) ([]byte, error) {
	switch {
	case mimeType == "image/jpeg":
		return stripJPEG(data)
	case mimeType == "image/png":
		return stripPNG(data)
	case mimeType == "image/webp":
		return stripWebP(data)
	case strings.HasPrefix(mimeType, "video/"):
		return stripVideo(data, ext)
	}
	return data, nil
}

func stripJPEG(data []byte) ([]byte, error) {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil, errMalformed
	}

	var segments [][]byte
	orientation := 0
	i := 2

	for {
		if i+4 > len(data) || data[i] != 0xFF {
			return nil, errMalformed
		}

		marker := data[i+1]
		if marker == 0xFF {
			i++
			continue
		}
		if marker == 0xD9 {
			return nil, errMalformed
		}

		length := int(binary.BigEndian.Uint16(data[i+2:]))
		end := i + 2 + length
		if length < 2 || end > len(data) {
			return nil, errMalformed
		}

		if marker == 0xDA {
			break
		}

		payload := data[i+4 : end]
		keep := true

		switch {
		case marker == 0xE1:
			if bytes.HasPrefix(payload, []byte("Exif\x00\x00")) {
				if o := exifOrientation(payload[6:]); o > 1 {
					orientation = o
				}
			}
			keep = false
		case marker == 0xE2:
			keep = bytes.HasPrefix(payload, []byte("ICC_PROFILE\x00"))
		case marker >= 0xE3 && marker <= 0xED, marker == 0xEF, marker == 0xFE:
			keep = false
		}

		if keep {
			segments = append(segments, data[i:end])
		}
		i = end
	}

	scanEnd := findJPEGEnd(data, i)

	out := make([]byte, 0, len(data))
	out = append(out, 0xFF, 0xD8)

	if len(segments) > 0 && segments[0][1] == 0xE0 {
		out = append(out, segments[0]...)
		segments = segments[1:]
	}
	if orientation > 1 {
		out = append(out, orientationSegment(orientation)...)
	}
	for _, s := range segments {
		out = append(out, s...)
	}

	return append(out, data[i:scanEnd]...), nil
}

func findJPEGEnd(data []byte, i int) int {
	for i+1 < len(data) {
		if data[i] != 0xFF {
			i++
			continue
		}

		marker := data[i+1]
		switch {
		case marker == 0x00, marker == 0xFF, marker >= 0xD0 && marker <= 0xD7:
			i++
		case marker == 0xD9:
			return i + 2
		default:
			if i+4 > len(data) {
				return len(data)
			}
			i += 2 + int(binary.BigEndian.Uint16(data[i+2:]))
		}
	}
	return len(data)
}

func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 0
	}

	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}

	ifd := int(order.Uint32(tiff[4:]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return 0
	}

	count := int(order.Uint16(tiff[ifd:]))
	for n := range count {
		entry := ifd + 2 + n*12
		if entry+12 > len(tiff) {
			return 0
		}
		if order.Uint16(tiff[entry:]) == 0x0112 && order.Uint16(tiff[entry+2:]) == 3 {
			o := int(order.Uint16(tiff[entry+8:]))
			if o >= 1 && o <= 8 {
				return o
			}
			return 0
		}
	}
	return 0
}

func orientationSegment(orientation int) []byte {
	return []byte{
		0xFF, 0xE1, 0x00, 0x22,
		'E', 'x', 'i', 'f', 0x00, 0x00,
		'M', 'M', 0x00, 0x2A, 0x00, 0x00, 0x00, 0x08,
		0x00, 0x01,
		0x01, 0x12, 0x00, 0x03, 0x00, 0x00, 0x00, 0x01, 0x00, byte(orientation), 0x00, 0x00,
		0x00, 0x00, 0x00, 0x00,
	}
}

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

func stripPNG(data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, pngSignature) {
		return nil, errMalformed
	}

	out := make([]byte, 0, len(data))
	out = append(out, pngSignature...)
	i := len(pngSignature)

	for {
		if i+12 > len(data) {
			return nil, errMalformed
		}

		length := int(binary.BigEndian.Uint32(data[i:]))
		end := i + 12 + length
		if end > len(data) {
			return nil, errMalformed
		}

		switch string(data[i+4 : i+8]) {
		case "eXIf", "tEXt", "zTXt", "iTXt", "tIME":
		default:
			out = append(out, data[i:end]...)
		}

		if string(data[i+4:i+8]) == "IEND" {
			return out, nil
		}
		i = end
	}
}

func stripWebP(data []byte) ([]byte, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return nil, errMalformed
	}

	out := make([]byte, 12, len(data))
	copy(out, data[:12])
	vp8x := -1
	i := 12

	for i+8 <= len(data) {
		size := int(binary.LittleEndian.Uint32(data[i+4:]))
		if i+8+size > len(data) {
			return nil, errMalformed
		}
		end := min(i+8+size+size&1, len(data))

		switch string(data[i : i+4]) {
		case "EXIF", "XMP ":
		case "VP8X":
			vp8x = len(out)
			out = append(out, data[i:end]...)
		default:
			out = append(out, data[i:end]...)
		}
		i = end
	}

	if vp8x >= 0 && vp8x+8 < len(out) {
		out[vp8x+8] &^= 0x08 | 0x04
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))

	return out, nil
}

func stripVideo(data []byte, ext string) ([]byte, error) {
	in, err := os.CreateTemp("", "strip-in-*"+ext)
	if err != nil {
		return nil, err
	}
	defer os.Remove(in.Name())
	defer in.Close()

	if _, err := in.Write(data); err != nil {
		return nil, err
	}

	outPath := strings.TrimSuffix(in.Name(), ext) + "-out" + ext
	defer os.Remove(outPath)

	if err := StripVideoFile(in.Name(), outPath, ext); err != nil {
		return nil, err
	}
	return os.ReadFile(outPath)
}

func StripVideoFile(inPath, outPath, ext string) error {
	args := []string{
		"-v", "error", "-y", "-i", inPath,
		"-map", "0", "-map", "-0:d", "-c", "copy",
		"-map_metadata", "-1", "-fflags", "+bitexact",
	}
	switch ext {
	case ".mp4", ".mov", ".m4v", ".3gp":
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, outPath)

	var stderr bytes.Buffer
	cmd := exec.Command("ffmpeg", args...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return errors.New(strings.TrimSpace(stderr.String()))
	}
	return nil
}
