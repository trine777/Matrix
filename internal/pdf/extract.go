// Package pdf wraps poppler's pdftotext for synchronous text extraction
// from briefing PDFs uploaded to Discussion Room sessions.
//
// Why pdftotext: it ships in poppler-utils, is already installed in the
// runtime image (Dockerfile), and handles standard text-bearing PDFs
// reliably without bringing in a Go-language PDF parser. Scanned PDFs and
// image-only PDFs return an empty string — the caller is responsible for
// surfacing that to the owner per D35 v1.1 spec ("warn, don't reject").
package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"
)

// DefaultTimeout caps a single extraction. 5s is plenty for a 10 MB PDF
// with embedded text; a slow extraction usually means a corrupted file
// and we'd rather 503 than block the request thread.
const DefaultTimeout = 5 * time.Second

// ErrTimeout fires when extraction exceeds the configured timeout.
var ErrTimeout = errors.New("pdftotext timed out")

// ErrPDFToTextNotFound fires if the binary isn't on PATH. The runtime
// image installs poppler-utils, so this should only happen during local
// dev without the package; the service-layer caller maps it to a clear
// error message rather than a generic 500.
var ErrPDFToTextNotFound = errors.New("pdftotext binary not found on PATH")

// ExtractText runs `pdftotext -layout - -` reading the PDF bytes from
// stdin and emitting plain text on stdout. Returns the text (may be
// empty for scanned/image-only PDFs) and a non-nil error only on system
// failures (timeout, binary missing, malformed PDF).
//
// -layout preserves column structure which markdown-rendered briefs
// usually have; downstream callers wrap the output in a markdown
// fenced block when they want to preserve whitespace exactly.
func ExtractText(ctx context.Context, pdfBytes []byte) (string, error) {
	if len(pdfBytes) == 0 {
		return "", errors.New("empty PDF buffer")
	}
	if _, err := exec.LookPath("pdftotext"); err != nil {
		return "", ErrPDFToTextNotFound
	}

	cctx, cancel := context.WithTimeout(ctx, DefaultTimeout)
	defer cancel()

	cmd := exec.CommandContext(cctx, "pdftotext", "-layout", "-", "-")
	cmd.Stdin = bytes.NewReader(pdfBytes)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if cctx.Err() == context.DeadlineExceeded {
		return "", ErrTimeout
	}
	if err != nil {
		return "", fmt.Errorf("pdftotext: %w (stderr: %s)", err, stderr.String())
	}
	return stdout.String(), nil
}
