package studio

import (
	"errors"
	"strconv"
	"strings"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
)

var errInvalidRange = errors.New("invalid byte range")

// Playback supports a single byte range. Unsupported units and multipart
// requests use the RFC 9110 full-response fallback.
func playbackRange(header string, size int64) (*application.ByteRange, error) {
	unit, value, ok := strings.Cut(header, "=")
	if !ok || !strings.EqualFold(unit, "bytes") || strings.Contains(value, ",") {
		return nil, nil
	}
	start, end, ok := strings.Cut(value, "-")
	if !ok || size <= 0 {
		return nil, errInvalidRange
	}
	parse := func(s string) (int64, error) {
		if s == "" || strings.Trim(s, "0123456789") != "" {
			return 0, errInvalidRange
		}
		n, err := strconv.ParseUint(s, 10, 63)
		// A legal very large suffix or last position includes the end of the file.
		if errors.Is(err, strconv.ErrRange) {
			return 1<<63 - 1, nil
		}
		return int64(n), err
	}
	if start == "" {
		n, err := parse(end)
		if err != nil || n == 0 {
			return nil, errInvalidRange
		}
		return &application.ByteRange{First: size - min(n, size), Last: size - 1}, nil
	}
	first, err := parse(start)
	if err != nil || first >= size {
		return nil, errInvalidRange
	}
	last := size - 1
	if end != "" {
		n, err := parse(end)
		if err != nil || n < first {
			return nil, errInvalidRange
		}
		last = min(n, last)
	}
	return &application.ByteRange{First: first, Last: last}, nil
}
