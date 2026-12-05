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
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.DisallowUnknownFields()
	var event errorarchive.Event
	if err := decoder.Decode(&event); err != nil {
		return fmt.Errorf("read the single fixture occurrence: %w", err)
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) ||
		!strings.Contains(event.Title, "goodsentry reference: synthetic backend exception") ||
		event.EventID == nil {
		return errors.New("expected one synthetic SDK error from the replacement fixture")
	}
	path, err := errorarchive.WriteEvent("/archive/goodsentry-archive", event)
	if err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}
