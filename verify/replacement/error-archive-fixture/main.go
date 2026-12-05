// The replacement fixture builds this separately from the service image.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/jerolan/good-sentry/internal/errorarchive"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 || os.Args[1] != "--local-synthetic-fixture" {
		return errors.New("run only inside the local fixture with --local-synthetic-fixture")
	}
	const inputLimit = 2*errorarchive.MaxJSONBytes + 16<<10
	input, err := io.ReadAll(io.LimitReader(os.Stdin, inputLimit+1))
	if err != nil {
		return err
	}
	if len(input) > inputLimit {
		return errors.New("fixture input exceeds the archive envelope limit")
	}
	input = bytes.TrimSpace(input)
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.DisallowUnknownFields()
	var events []errorarchive.Event
	if len(input) != 0 && input[0] == '[' {
		if err := decoder.Decode(&events); err != nil {
			return fmt.Errorf("read the fixture batch: %w", err)
		}
	} else {
		var event errorarchive.Event
		if err := decoder.Decode(&event); err != nil {
			return fmt.Errorf("read the fixture occurrence: %w", err)
		}
		events = []errorarchive.Event{event}
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("expected one fixture object or array")
	}
	for _, event := range events {
		if event.EventID == nil || !strings.Contains(event.Title, "goodsentry reference: synthetic backend exception") {
			return errors.New("expected synthetic SDK errors from the replacement fixture")
		}
	}
	path, err := errorarchive.WriteEvents("/archive/goodsentry-archive", events)
	if err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}
