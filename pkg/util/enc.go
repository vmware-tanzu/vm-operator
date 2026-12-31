// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package util

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"io"
	"sync"
)

var (
	// gzipWriterPool and gzipReaderPool reuse compression state, since each new
	// writer allocates several hundred KiB and each new reader about 40 KiB.
	// Resetting a writer does not change its output, which matters because
	// callers compare encoded data to detect changes.
	gzipWriterPool = sync.Pool{
		New: func() any { return gzip.NewWriter(io.Discard) },
	}
	gzipReaderPool = sync.Pool{
		New: func() any { return new(gzip.Reader) },
	}
)

// isGzip returns true if the data starts with the gzip magic number.
func isGzip(data []byte) bool {
	return len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b
}

// Base64Decode returns a byte slice decoded from a base64 byte slice.
func Base64Decode(src []byte) ([]byte, error) {
	b64 := base64.StdEncoding
	dst := make([]byte, b64.DecodedLen(len(src)))
	n, err := b64.Decode(dst, src)
	if err != nil {
		return nil, err
	}
	return dst[:n], nil
}

// TryToDecodeBase64Gzip base64-decodes the provided data until the
// DecodeString function fails. If the result is gzipped, then it is
// decompressed and returned. Otherwise the decoded data is returned.
//
// This function will also return the original data as a string if it was
// neither base64 encoded or gzipped.
func TryToDecodeBase64Gzip(data []byte) (string, error) {
	if len(data) == 0 {
		return "", nil
	}

	gzipOrPlainText := data
	// The gzip magic number is not valid base64, so there is no need to try to
	// decode the data again once it has been found.
	// Stop at empty data too, since decoding it always succeeds.
	for len(gzipOrPlainText) > 0 && !isGzip(gzipOrPlainText) {
		decoded, err := Base64Decode(data)
		if err != nil {
			break
		}
		data = decoded
		gzipOrPlainText = data
	}

	r := gzipReaderPool.Get().(*gzip.Reader)
	defer gzipReaderPool.Put(r)

	if err := r.Reset(bytes.NewReader(gzipOrPlainText)); err != nil {
		return string(gzipOrPlainText), nil
	}

	plainText, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}

	return string(plainText), nil
}

// EncodeGzipBase64 compresses the input string using gzip and then encodes it
// using base64.
func EncodeGzipBase64(s string) (string, error) {
	var zbuf bytes.Buffer
	zw := gzipWriterPool.Get().(*gzip.Writer)
	defer func() {
		// Do not retain the output buffer while the writer is in the pool.
		zw.Reset(io.Discard)
		gzipWriterPool.Put(zw)
	}()
	zw.Reset(&zbuf)

	if _, err := zw.Write([]byte(s)); err != nil {
		return "", err
	}
	// Flush before closing to ensure all data is written.
	if err := zw.Flush(); err != nil {
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}

	b64 := base64.StdEncoding.EncodeToString(zbuf.Bytes())
	return b64, nil
}
