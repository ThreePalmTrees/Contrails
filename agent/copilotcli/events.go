// This file reads event lines from events.jsonl. It knows nothing about what
// the events mean.

package copilotcli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// errStopEvents stops readEvents once its callback has what it needs.
var errStopEvents = errors.New("copilotcli: stop reading events")

// openEvents opens one events.jsonl file.
func openEvents(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("copilotcli: open %s: %w", path, err)
	}
	return f, nil
}

// readEventLines calls fn for every line in path, without its line ending. It
// uses bufio.Reader, so a line has no size limit.
func readEventLines(path string, fn func(line []byte) error) error {
	f, err := openEvents(path)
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
		return fmt.Errorf("copilotcli: read %s: %w", path, readErr)
	}
}

// firstLine returns the first line of path, without its line ending. An empty
// file returns nil.
func firstLine(path string) ([]byte, error) {
	f, err := openEvents(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	line, readErr := bufio.NewReader(f).ReadBytes('\n')
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, fmt.Errorf("copilotcli: read %s: %w", path, readErr)
	}
	if len(line) == 0 {
		return nil, nil
	}
	return trimLineEnding(line), nil
}

// readEvents calls fn for every event in path, in order, until fn returns
// false. A line that is not a JSON event is skipped and counted; a truncated
// last line counts the same way. It returns the number of skipped lines.
func readEvents(path string, fn func(event eventEnvelope) bool) (int, error) {
	skipped := 0
	err := readEventLines(path, func(line []byte) error {
		if len(bytes.TrimSpace(line)) == 0 {
			return nil
		}
		var event eventEnvelope
		if err := json.Unmarshal(line, &event); err != nil || event.Type == "" {
			skipped++
			return nil
		}
		if !fn(event) {
			return errStopEvents
		}
		return nil
	})
	if errors.Is(err, errStopEvents) {
		return skipped, nil
	}
	return skipped, err
}

// trimLineEnding drops a trailing newline and carriage return.
func trimLineEnding(line []byte) []byte {
	line = bytes.TrimSuffix(line, []byte("\n"))
	return bytes.TrimSuffix(line, []byte("\r"))
}
