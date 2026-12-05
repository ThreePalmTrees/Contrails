// This file opens rollout files and reads their lines, forwards or backwards.
// It knows nothing about what the lines mean.

package codex

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// lastTimestampChunk is the first read size when walking back from the end of
// a file. It doubles when the preceding line has not been reached yet.
const lastTimestampChunk = 64 * 1024

// openRollout opens a plain rollout file. A compressed rollout returns an
// error wrapping ErrCompressedRollout; this is the one place zstd will plug
// in later.
func openRollout(path string) (*os.File, error) {
	if strings.HasSuffix(path, compressedSuffix) {
		return nil, fmt.Errorf("codex: open %s: %w", path, ErrCompressedRollout)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("codex: open %s: %w", path, err)
	}
	return f, nil
}

// readRolloutLines calls fn for every line in path, without its line ending.
// It uses bufio.Reader, so a line has no size limit.
func readRolloutLines(path string, fn func(line []byte) error) error {
	f, err := openRollout(path)
	if err != nil {
		return err
	}
	defer f.Close()

	reader := bufio.NewReader(f)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			if err := fn(trimLineEnding(line)); err != nil {
				return err
			}
		}
		if readErr == nil {
			continue
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		return fmt.Errorf("codex: read %s: %w", path, readErr)
	}
}

// firstLine returns the first line of path, without its line ending. An empty
// file returns nil.
func firstLine(path string) ([]byte, error) {
	f, err := openRollout(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	line, readErr := bufio.NewReader(f).ReadBytes('\n')
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, fmt.Errorf("codex: read %s: %w", path, readErr)
	}
	if len(line) == 0 {
		return nil, nil
	}
	return trimLineEnding(line), nil
}

// lastTimestamp returns the timestamp of the last line that carries one. It
// reads backwards from the end of the file in growing chunks, so it does not
// read the whole file. Empty and malformed trailing lines are skipped. When
// no line carries a timestamp it returns "".
func lastTimestamp(path string) (string, error) {
	f, err := openRollout(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("codex: stat %s: %w", path, err)
	}

	size := info.Size()
	var buf []byte
	pos := size
	chunkSize := int64(lastTimestampChunk)
	for {
		start := pos - chunkSize
		if start < 0 {
			start = 0
		}
		if start < pos {
			chunk := make([]byte, pos-start)
			if _, err := f.ReadAt(chunk, start); err != nil && !errors.Is(err, io.EOF) {
				return "", fmt.Errorf("codex: read %s: %w", path, err)
			}
			buf = append(chunk, buf...)
			pos = start
		}

		timestamp, found, needMore := timestampInTail(buf, pos == 0)
		if found {
			return timestamp, nil
		}
		if !needMore {
			return "", nil
		}
		chunkSize *= 2
	}
}

// timestampInTail scans buf from its end and returns the first timestamp it
// finds. It scans backwards over lines that are empty or do not parse as a
// JSON object with a timestamp. needMore reports that the oldest line in buf
// is incomplete because buf does not start at the file's beginning.
func timestampInTail(buf []byte, atFileStart bool) (timestamp string, found bool, needMore bool) {
	end := len(buf)
	for end > 0 {
		if buf[end-1] == '\n' {
			end--
			continue
		}
		start := bytes.LastIndexByte(buf[:end], '\n') + 1
		if start == 0 && !atFileStart {
			return "", false, true
		}
		if ts := lineTimestamp(buf[start:end]); ts != "" {
			return ts, true, false
		}
		end = start
	}
	return "", false, false
}

// lineTimestamp returns the top-level timestamp of one JSON line, or "" when
// the line is not a JSON object with a non-empty timestamp string.
func lineTimestamp(line []byte) string {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return ""
	}
	var envelope struct {
		Timestamp string `json:"timestamp"`
	}
	if err := json.Unmarshal(line, &envelope); err != nil {
		return ""
	}
	return envelope.Timestamp
}

// trimLineEnding removes one trailing "\n" and then one trailing "\r".
func trimLineEnding(line []byte) []byte {
	line = bytes.TrimSuffix(line, []byte("\n"))
	return bytes.TrimSuffix(line, []byte("\r"))
}
