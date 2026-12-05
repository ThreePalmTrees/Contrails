// This file reads Codex's user-given title index. The newest entry for a
// thread wins, and an empty name clears the title.

package codex

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

// readIndex reads session_index.jsonl into thread id to title. A missing file
// is an empty map and a malformed line is skipped.
func readIndex(path string) (map[string]string, error) {
	titles := make(map[string]string)

	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return titles, nil
	}
	if err != nil {
		return nil, fmt.Errorf("codex: read index %s: %w", path, err)
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var entry struct {
			ID         string `json:"id"`
			ThreadName string `json:"thread_name"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &entry); err != nil {
			continue
		}
		if entry.ID == "" {
			continue
		}
		titles[entry.ID] = entry.ThreadName
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("codex: read index %s: %w", path, err)
	}
	return titles, nil
}
