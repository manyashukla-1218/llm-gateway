package provider

import (
	"bufio"
	"io"
	"strings"
)

// readSSE reads a Server-Sent Events body and calls handle with the text of every "data:" line.
// Reading stops at the end of the body, when handle returns stop = true, or when it returns an error.
func readSSE(r io.Reader, handle func(data string) (stop bool, err error)) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for scanner.Scan() {
		data, ok := strings.CutPrefix(scanner.Text(), "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" {
			continue
		}

		stop, err := handle(data)
		if err != nil {
			return err
		}
		if stop {
			return nil
		}
	}
	return scanner.Err()
}
