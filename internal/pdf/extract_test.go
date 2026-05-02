package pdf

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

// TestExtractText_NoBinarySkips runs against the real pdftotext binary if
// it's installed (as it is in the runtime image and CI base). When the
// binary isn't on PATH the test skips rather than fails — local devs
// without poppler can still run the rest of the test suite.
func TestExtractText_RoundTripsTextPDF(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext not installed; integration test skipped")
	}

	// Minimal PDF byte stream containing the text "hello matrix" — generated
	// once and pasted here so the test has zero runtime build dependencies.
	pdf := []byte(`%PDF-1.4
1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj
2 0 obj<</Type/Pages/Count 1/Kids[3 0 R]>>endobj
3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 612 792]/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>endobj
4 0 obj<</Length 44>>stream
BT /F1 24 Tf 100 700 Td (hello matrix) Tj ET
endstream endobj
5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj
xref
0 6
0000000000 65535 f
0000000009 00000 n
0000000052 00000 n
0000000094 00000 n
0000000178 00000 n
0000000270 00000 n
trailer<</Size 6/Root 1 0 R>>
startxref
331
%%EOF`)

	got, err := ExtractText(context.Background(), pdf)
	if err != nil {
		t.Fatalf("ExtractText: %v", err)
	}
	if !strings.Contains(got, "hello matrix") {
		t.Fatalf("expected extracted text to contain 'hello matrix', got %q", got)
	}
}

func TestExtractText_EmptyBufferRejected(t *testing.T) {
	_, err := ExtractText(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error on empty buffer")
	}
}
