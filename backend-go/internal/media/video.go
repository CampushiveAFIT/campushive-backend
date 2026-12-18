package media

import (
	"encoding/binary"
	"errors"
	"io"
)

const maxMoovBytes = 8 * 1024 * 1024

type boxHeader struct {
	size       uint64
	typ        string
	headerSize uint64
}

func readBoxHeader(r io.Reader) (boxHeader, error) {
	var raw [8]byte
	if _, err := io.ReadFull(r, raw[:]); err != nil {
		return boxHeader{}, err
	}
	size := uint64(binary.BigEndian.Uint32(raw[:4]))
	header := boxHeader{size: size, typ: string(raw[4:8]), headerSize: 8}
	if size == 1 {
		var large [8]byte
		if _, err := io.ReadFull(r, large[:]); err != nil {
			return boxHeader{}, err
		}
		header.size = binary.BigEndian.Uint64(large[:])
		header.headerSize = 16
	}
	if header.size != 0 && header.size < header.headerSize {
		return boxHeader{}, errors.New("invalid MP4 box size")
	}
	return header, nil
}

func inspectMP4Metadata(r io.Reader) (int, int, int, bool) {
	width, height, durationMs := 0, 0, 0
	var seenMoov bool
	for {
		header, err := readBoxHeader(r)
		if err != nil {
			break
		}
		payload := header.size - header.headerSize
		if header.typ == "moov" {
			if header.size == 0 || payload > maxMoovBytes {
				break
			}
			data := make([]byte, payload)
			if _, err := io.ReadFull(r, data); err != nil {
				break
			}
			seenMoov = true
			mvhdDuration, mvhdScale, w, h := parseMoov(data)
			if mvhdScale > 0 {
				durationMs = int((mvhdDuration * 1000) / uint64(mvhdScale))
			}
			width, height = w, h
			break
		}
		if header.size == 0 {
			break
		}
		if _, err := io.CopyN(io.Discard, r, int64(payload)); err != nil {
			break
		}
	}
	if !seenMoov {
		return 0, 0, 0, false
	}
	return width, height, durationMs, true
}

func parseMoov(data []byte) (duration uint64, timescale uint32, width, height int) {
	offset := 0
	for offset+8 <= len(data) {
		size := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		typ := string(data[offset+4 : offset+8])
		headerLen := 8
		if size == 1 && offset+16 <= len(data) {
			large := binary.BigEndian.Uint64(data[offset+8 : offset+16])
			if large > uint64(len(data)) {
				break
			}
			size = int(large)
			headerLen = 16
		}
		if size < headerLen || offset+size > len(data) {
			break
		}
		payload := data[offset+headerLen : offset+size]
		switch typ {
		case "mvhd":
			duration, timescale = parseMvhd(payload)
		case "trak":
			if w, h := parseTrak(payload); w > width || h > height {
				if w > width {
					width = w
				}
				if h > height {
					height = h
				}
			}
		}
		offset += size
	}
	return duration, timescale, width, height
}

func parseMvhd(payload []byte) (uint64, uint32) {
	if len(payload) < 20 {
		return 0, 0
	}
	version := payload[0]
	if version == 1 {
		if len(payload) < 32 {
			return 0, 0
		}
		timescale := binary.BigEndian.Uint32(payload[20:24])
		duration := binary.BigEndian.Uint64(payload[24:32])
		return duration, timescale
	}
	timescale := binary.BigEndian.Uint32(payload[12:16])
	duration := uint64(binary.BigEndian.Uint32(payload[16:20]))
	return duration, timescale
}

func parseTrak(data []byte) (int, int) {
	offset := 0
	width, height := 0, 0
	for offset+8 <= len(data) {
		size := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		typ := string(data[offset+4 : offset+8])
		headerLen := 8
		if size == 1 && offset+16 <= len(data) {
			large := binary.BigEndian.Uint64(data[offset+8 : offset+16])
			if large > uint64(len(data)) {
				break
			}
			size = int(large)
			headerLen = 16
		}
		if size < headerLen || offset+size > len(data) {
			break
		}
		payload := data[offset+headerLen : offset+size]
		if typ == "tkhd" && len(payload) >= 8 {
			w := int(binary.BigEndian.Uint32(payload[len(payload)-8:len(payload)-4]) >> 16)
			h := int(binary.BigEndian.Uint32(payload[len(payload)-4:]) >> 16)
			if w > width {
				width = w
			}
			if h > height {
				height = h
			}
		}
		offset += size
	}
	return width, height
}
