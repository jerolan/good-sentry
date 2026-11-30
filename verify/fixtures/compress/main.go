// Command compress encodes a local request fixture from stdin to stdout.
package main

import (
	"fmt"
	"io"
	"log"
	"os"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 2 {
		log.Fatal("usage: compress br|zstd")
	}
	writer, err := compressor(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	if _, err := io.Copy(writer, os.Stdin); err != nil {
		log.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		log.Fatal(err)
	}
}

func compressor(codec string) (io.WriteCloser, error) {
	switch codec {
	case "br":
		return brotli.NewWriter(os.Stdout), nil
	case "zstd":
		return zstd.NewWriter(os.Stdout, zstd.WithEncoderConcurrency(1))
	default:
		return nil, fmt.Errorf("unsupported fixture encoding %q", codec)
	}
}
