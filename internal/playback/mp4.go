package playback

import (
	"context"
	"io"
	"math"

	"github.com/abema/go-mp4"
)

func mp4Duration(ctx context.Context, reader io.ReaderAt, size int64) (int, error) {
	var (
		hasFileType, hasMedia, hasVideoTrack bool
		duration                             uint64
		boxes                                int
	)
	var walk func(*io.SectionReader, string) error
	walk = func(section *io.SectionReader, parent string) error {
		for offset := int64(0); offset < section.Size(); {
			if err := ctx.Err(); err != nil {
				return err
			}
			boxes++
			if boxes > 10000 {
				return ErrInvalidMP4
			}
			info, err := mp4.ReadBoxInfo(section)
			if err != nil || info.Size < info.HeaderSize || info.Size > uint64(section.Size()-offset) {
				return ErrInvalidMP4
			}
			payloadSize := int64(info.Size - info.HeaderSize)
			payload := io.NewSectionReader(section, offset+int64(info.HeaderSize), payloadSize)
			kind := string(info.Type[:])

			switch {
			case parent == "" && kind == "ftyp":
				hasFileType = payloadSize >= 8
			case parent == "" && kind == "mdat":
				hasMedia = hasMedia || payloadSize > 0
			case parent == "" && kind == "moov", parent == "moov" && kind == "trak", parent == "trak" && kind == "mdia":
				if err := walk(payload, kind); err != nil {
					return err
				}
			case parent == "moov" && kind == "mvhd":
				var header mp4.Mvhd
				if _, err := mp4.Unmarshal(payload, uint64(payloadSize), &header, mp4.Context{}); err != nil || header.Timescale == 0 {
					return ErrInvalidMP4
				}
				scale := uint64(header.Timescale)
				ticks := header.GetDuration()
				duration = ticks / scale
				if ticks%scale != 0 {
					duration++
				}
			case parent == "mdia" && kind == "hdlr":
				var handler [12]byte
				if _, err := io.ReadFull(payload, handler[:]); err != nil {
					return ErrInvalidMP4
				}
				hasVideoTrack = hasVideoTrack || string(handler[8:12]) == "vide"
			}
			offset += int64(info.Size)
			if _, err := section.Seek(offset, io.SeekStart); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(io.NewSectionReader(reader, 0, size), ""); err != nil {
		return 0, err
	}
	if !hasFileType || !hasMedia || !hasVideoTrack || duration == 0 || duration > math.MaxInt32 {
		return 0, ErrInvalidMP4
	}
	return int(duration), nil
}
