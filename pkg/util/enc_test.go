// © Broadcom. All Rights Reserved.
// The term “Broadcom” refers to Broadcom Inc. and/or its subsidiaries.
// SPDX-License-Identifier: Apache-2.0

package util_test

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"io"
	"strconv"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/vmware-tanzu/vm-operator/pkg/util"
)

var _ = Describe("Base64Decode", func() {

	b64 := func(src []byte) []byte {
		return []byte(base64.StdEncoding.EncodeToString(src))
	}

	Context("Valid input", func() {
		It("Should decode successfully", func() {
			src := []byte("Hello, world.")
			data, err := util.Base64Decode(b64(src))
			Expect(err).ToNot(HaveOccurred())
			Expect(data).To(Equal(src))
		})
	})

	Context("Invalid input", func() {
		It("Should return an error", func() {
			src := []byte("Hello, world.")
			data, err := util.Base64Decode(src)
			Expect(err).To(HaveOccurred())
			Expect(data).To(BeNil())
		})
	})
})

var _ = Describe("TryToDecodeBase64Gzip", func() {

	b64 := func(count int, data []byte) []byte {
		for i := 0; i <= count; i++ {
			data = []byte(base64.StdEncoding.EncodeToString(data))
		}
		return data
	}

	gz := func(data []byte) []byte {
		var w bytes.Buffer
		gzw := gzip.NewWriter(&w)
		//nolint:errcheck
		gzw.Write(data)
		//nolint:errcheck
		gzw.Close()
		return w.Bytes()
	}

	var (
		inData    []byte
		inString  string
		outString string
		err       error
	)

	BeforeEach(func() {
		inString = "Hello, world."
	})

	JustBeforeEach(func() {
		outString, err = util.TryToDecodeBase64Gzip(inData)
	})

	Context("truncated gzip data", func() {
		BeforeEach(func() {
			inData = gz([]byte(inString))
			inData = inData[:len(inData)-4]
		})
		It("should return an error and still decode valid data afterwards", func() {
			Expect(err).To(MatchError(io.ErrUnexpectedEOF))

			outString, err = util.TryToDecodeBase64Gzip(gz([]byte(inString)))
			Expect(err).ToNot(HaveOccurred())
			Expect(outString).To(Equal(inString))
		})
	})

	Context("data that decodes to nothing", func() {
		BeforeEach(func() {
			inData = []byte("\n")
		})
		It("should return an empty string", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(outString).To(BeEmpty())
		})
	})

	Context("plain-text", func() {
		BeforeEach(func() {
			inData = []byte(inString)
		})
		It("should return expected value", func() {
			Expect(err).ToNot(HaveOccurred())
			Expect(outString).To(Equal(inString))
		})

		Context("base64-encoded once", func() {
			BeforeEach(func() {
				inData = b64(1, inData)
			})
			It("should return expected value", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(outString).To(Equal(inString))
			})
		})

		Context("base64-encoded twice", func() {
			BeforeEach(func() {
				inData = b64(2, inData)
			})
			It("should return expected value", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(outString).To(Equal(inString))
			})
		})

		Context("base64-encoded thrice", func() {
			BeforeEach(func() {
				inData = b64(3, inData)
			})
			It("should return expected value", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(outString).To(Equal(inString))
			})
		})

		Context("gzipped", func() {
			BeforeEach(func() {
				inData = gz([]byte(inString))
			})

			It("should return expected value", func() {
				Expect(err).ToNot(HaveOccurred())
				Expect(outString).To(Equal(inString))
			})

			Context("base64-encoded once", func() {
				BeforeEach(func() {
					inData = b64(1, inData)
				})
				It("should return expected value", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(outString).To(Equal(inString))
				})
			})

			Context("base64-encoded twice", func() {
				BeforeEach(func() {
					inData = b64(2, inData)
				})
				It("should return expected value", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(outString).To(Equal(inString))
				})
			})

			Context("base64-encoded thrice", func() {
				BeforeEach(func() {
					inData = b64(3, inData)
				})
				It("should return expected value", func() {
					Expect(err).ToNot(HaveOccurred())
					Expect(outString).To(Equal(inString))
				})
			})
		})
	})
})

var _ = Describe("EncodeGzipBase64", func() {
	It("Encodes a string correctly", func() {
		input := "HelloWorld"
		output, err := util.EncodeGzipBase64(input)
		Expect(err).NotTo(HaveOccurred())
		// Decode the base64 output.
		decoded, err := base64.StdEncoding.DecodeString(output)
		Expect(err).NotTo(HaveOccurred())
		// Ungzip the decoded output.
		reader := bytes.NewReader(decoded)
		gzipReader, err := gzip.NewReader(reader)
		Expect(err).NotTo(HaveOccurred())
		defer Expect(gzipReader.Close()).To(Succeed())

		ungzipped, err := io.ReadAll(gzipReader)
		Expect(err).NotTo(HaveOccurred())
		Expect(input).Should(Equal(string(ungzipped)))
	})

	It("Encodes the same as a new gzip writer after encoding other data", func() {
		for _, input := range []string{"", "HelloWorld", strings.Repeat("abc123", 50000), "HelloWorld"} {
			var buf bytes.Buffer
			w := gzip.NewWriter(&buf)
			_, err := w.Write([]byte(input))
			Expect(err).NotTo(HaveOccurred())
			Expect(w.Flush()).To(Succeed())
			Expect(w.Close()).To(Succeed())

			output, err := util.EncodeGzipBase64(input)
			Expect(err).NotTo(HaveOccurred())
			Expect(output).To(Equal(base64.StdEncoding.EncodeToString(buf.Bytes())))
		}
	})

	It("Encodes and decodes concurrently", func() {
		var wg sync.WaitGroup
		for i := range 20 {
			wg.Go(func() {
				defer GinkgoRecover()
				input := strings.Repeat(strconv.Itoa(i), 1000*i)
				for range 20 {
					output, err := util.EncodeGzipBase64(input)
					Expect(err).NotTo(HaveOccurred())
					decoded, err := util.TryToDecodeBase64Gzip([]byte(output))
					Expect(err).NotTo(HaveOccurred())
					Expect(decoded).To(Equal(input))
				}
			})
		}
		wg.Wait()
	})
})
